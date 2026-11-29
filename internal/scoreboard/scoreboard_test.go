package scoreboard

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/PretendoNetwork/nex-go/v2/types"
	commonranking "github.com/PretendoNetwork/nex-protocols-common-go/v2/ranking"
	ranking "github.com/PretendoNetwork/nex-protocols-go/v2/ranking"
	rankingtypes "github.com/PretendoNetwork/nex-protocols-go/v2/ranking/types"
	_ "github.com/lib/pq"
	"google.golang.org/grpc"

	"github.com/openpak/nex/internal/coreranking"
	lbpb "github.com/openpak/nex/internal/leaderboardspb"
	tspb "github.com/openpak/nex/internal/titlestoragepb"
)

// Set NEX_TEST_DSN to a scratch Postgres; the test drops and recreates schema ranking.
func testStore(t *testing.T) *Store {
	dsn := os.Getenv("NEX_TEST_DSN")
	if dsn == "" {
		t.Skip("NEX_TEST_DSN not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`DROP SCHEMA IF EXISTS ranking CASCADE`); err != nil {
		t.Fatal(err)
	}
	s := &Store{DB: db, Friends: func(pid uint32) []uint32 {
		if pid == 100 {
			return []uint32{101}
		}
		return nil
	}}
	if err := s.InitTables(); err != nil {
		t.Fatal(err)
	}
	return s
}

func put(t *testing.T, s *Store, pid uint64, cat uint32, score uint32, orderBy uint8, uid uint64) {
	t.Helper()
	d := rankingtypes.NewRankingScoreData()
	d.Category, d.Score, d.OrderBy = types.UInt32(cat), types.UInt32(score), 0
	if orderBy == 1 {
		d.OrderBy = 1
	}
	if err := s.Insert(types.NewPID(pid), d, types.UInt64(uid)); err != nil {
		t.Fatal(err)
	}
}

func order(length uint32) rankingtypes.RankingOrderParam {
	o := rankingtypes.NewRankingOrderParam()
	o.Length = types.UInt8(length)
	return o
}

func TestStoreRoundTrip(t *testing.T) {
	s := testStore(t)
	// Category 1 ranks higher first (OrderBy 1), category 2 lower first.
	for i, sc := range []uint32{30, 10, 20} {
		put(t, s, uint64(100+i), 1, sc, 1, uint64(i))
		put(t, s, uint64(100+i), 2, sc, 0, uint64(i))
	}
	g, total, err := s.Global(1, order(10))
	if err != nil || total != 3 || len(g) != 3 || g[0].Score != 30 || g[0].Order != 1 || g[2].Score != 10 {
		t.Fatalf("category 1: %v %d %v", g, total, err)
	}
	g, _, _ = s.Global(2, order(10))
	if len(g) != 3 || g[0].Score != 10 || g[2].Score != 30 {
		t.Fatalf("category 2 lower first: %v", g)
	}
	own, total, err := s.Own(101, 1, order(10))
	if err != nil || total != 1 || len(own) != 1 || own[0].Score != 10 || own[0].Order != 3 {
		t.Fatalf("own: %v %d %v", own, total, err)
	}
	near, _, err := s.Nearby(101, 1, order(2))
	if err != nil || len(near) == 0 {
		t.Fatalf("nearby: %v %v", near, err)
	}
	fr, total, err := s.FriendsRange(100, 1, order(10))
	if err != nil || total != 2 || len(fr) != 2 {
		t.Fatalf("friends of 100 (101 and self): %v %d %v", fr, total, err)
	}
	// An upload for the same unique id replaces the score instead of adding a row.
	put(t, s, 100, 1, 99, 1, 0)
	g, _, _ = s.Global(1, order(10))
	if len(g) != 3 || g[0].Score != 99 {
		t.Fatalf("replace: %v", g)
	}
}

func TestCommonData(t *testing.T) {
	s := testStore(t)
	put(t, s, 100, 1, 5, 1, 7)
	if err := s.UploadCommonData(types.NewPID(100), 7, types.Buffer("blob")); err != nil {
		t.Fatal(err)
	}
	if b, err := s.GetCommonData(7); err != nil || string(b) != "blob" {
		t.Fatalf("common data: %q %v", b, err)
	}
	if b, err := s.GetCommonData(8); err != nil || len(b) != 0 {
		t.Fatalf("unknown id: %q %v", b, err)
	}
	g, _, _ := s.Global(1, order(1))
	if len(g) != 1 || string(g[0].CommonData) != "blob" {
		t.Fatalf("common data joins the board: %v", g)
	}
}

func TestQueriesBuild(t *testing.T) {
	for m := modeGlobal; m <= modeOwn; m++ {
		if queries[m] == "" {
			t.Fatalf("mode %d has no query", m)
		}
	}
}

// recordingDriver records SQL Exec queries without needing a Postgres server, so Install's
// local-mode wiring is exercised on every `go test` run.
type recordingDriver struct {
	execs *[]string
}

func (d *recordingDriver) Open(string) (driver.Conn, error) {
	return &recordingConn{execs: d.execs}, nil
}

type recordingConn struct{ execs *[]string }

func (c *recordingConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c *recordingConn) Close() error                        { return nil }
func (c *recordingConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }
func (c *recordingConn) ExecContext(_ context.Context, q string, _ []driver.NamedValue) (driver.Result, error) {
	*c.execs = append(*c.execs, q)
	return driver.RowsAffected(0), nil
}

func TestInstallLocalMode(t *testing.T) {
	var execs []string
	db := sql.OpenDB(&recordingConnector{execs: &execs})
	t.Cleanup(func() { db.Close() })

	p := commonranking.NewCommonProtocol(ranking.NewProtocol())
	if err := Install(p, db, nil, nil); err != nil {
		t.Fatalf("Install local: %v", err)
	}
	if len(execs) == 0 || !strings.Contains(execs[0], "CREATE SCHEMA IF NOT EXISTS ranking") {
		t.Fatalf("expected InitTables DDL in local mode, got %v", execs)
	}
	assertAllHooksSet(t, p)
}

type recordingConnector struct{ execs *[]string }

func (c *recordingConnector) Connect(context.Context) (driver.Conn, error) {
	return &recordingConn{execs: c.execs}, nil
}
func (c *recordingConnector) Driver() driver.Driver { return &recordingDriver{execs: c.execs} }

type stubResolver struct{ acct string }

func (r stubResolver) Account(context.Context, uint64) (string, error) { return r.acct, nil }
func (r stubResolver) PID(context.Context, string) (uint64, error)     { return 100, nil }

type stubLB struct {
	lbpb.LeaderboardsClient
	submitted []*lbpb.SubmitRequest
}

func (s *stubLB) Submit(_ context.Context, r *lbpb.SubmitRequest, _ ...grpc.CallOption) (*lbpb.SubmitResponse, error) {
	s.submitted = append(s.submitted, r)
	return &lbpb.SubmitResponse{Changed: true}, nil
}

type stubTS struct {
	tspb.TitleStorageClient
	puts []*tspb.PutObjectRequest
}

func (s *stubTS) PutObject(_ context.Context, r *tspb.PutObjectRequest, _ ...grpc.CallOption) (*tspb.ObjectResponse, error) {
	s.puts = append(s.puts, r)
	return &tspb.ObjectResponse{}, nil
}

func TestInstallCoreMode(t *testing.T) {
	lb := &stubLB{}
	ts := &stubTS{}
	core := &coreranking.Store{
		Cfg: coreranking.Config{Title: "tetris-axis", Name: "Tetris: Axis", Network: "3ds", Kind: "score"},
		LB:  lb,
		TS:  ts,
		IDs: stubResolver{acct: "acct-1"},
	}

	// Local DB must not be touched when core is non-nil (nil DB proves InitTables is skipped).
	p := commonranking.NewCommonProtocol(ranking.NewProtocol())
	if err := Install(p, nil, nil, core); err != nil {
		t.Fatalf("Install core: %v", err)
	}
	assertAllHooksSet(t, p)

	d := rankingtypes.NewRankingScoreData()
	d.Category, d.Score, d.OrderBy = 3, 4200, 1
	if err := p.InsertRankingByPIDAndRankingScoreData(types.NewPID(100), d, types.NewUInt64(7)); err != nil {
		t.Fatalf("core Insert via protocol hook: %v", err)
	}
	if len(lb.submitted) != 1 || lb.submitted[0].GetRef().GetTitle() != "tetris-axis" || lb.submitted[0].GetRef().GetNetwork() != "3ds" || lb.submitted[0].GetScore() != 4200 {
		t.Fatalf("unexpected Submit calls: %+v", lb.submitted)
	}
	if err := p.UploadCommonData(types.NewPID(100), types.NewUInt64(7), types.NewBuffer([]byte("hi"))); err != nil {
		t.Fatalf("core UploadCommonData via protocol hook: %v", err)
	}
	if len(ts.puts) != 1 || string(ts.puts[0].GetBody()) != "hi" || ts.puts[0].GetRef().GetTitle() != "tetris-axis" {
		t.Fatalf("unexpected PutObject calls: %+v", ts.puts)
	}
}

func assertAllHooksSet(t *testing.T, p *commonranking.CommonProtocol) {
	t.Helper()
	if p.InsertRankingByPIDAndRankingScoreData == nil ||
		p.UploadCommonData == nil ||
		p.GetCommonData == nil ||
		p.GetRankingsAndCountByCategoryAndRankingOrderParam == nil ||
		p.GetNearbyRankingsAndCountByCategoryAndRankingOrderParam == nil ||
		p.GetFriendsRankingsAndCountByCategoryAndRankingOrderParam == nil ||
		p.GetNearbyFriendsRankingsAndCountByCategoryAndRankingOrderParam == nil ||
		p.GetOwnRankingByCategoryAndRankingOrderParam == nil {
		t.Fatal("Install left one or more CommonProtocol ranking hooks unset")
	}
}

var _ io.Closer = (*recordingConn)(nil)
