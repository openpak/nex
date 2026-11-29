package nexhost

import (
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PretendoNetwork/nex-go/v2/types"
	commonranking "github.com/PretendoNetwork/nex-protocols-common-go/v2/ranking"
	ranking "github.com/PretendoNetwork/nex-protocols-go/v2/ranking"
	rankingtypes "github.com/PretendoNetwork/nex-protocols-go/v2/ranking/types"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	lbpb "github.com/openpak/nex/internal/leaderboardspb"
	"github.com/openpak/nex/internal/rankingsapi"
	respb "github.com/openpak/nex/internal/resolutionpb"
	"github.com/openpak/nex/internal/scoreboard"
	tspb "github.com/openpak/nex/internal/titlestoragepb"
)

func TestCoreStorageFlag(t *testing.T) {
	t.Setenv("NEX_CORE_STORAGE", "")
	if CoreStorage(CoreRankingsStore) {
		t.Fatal("off by default")
	}
	t.Setenv("NEX_CORE_STORAGE", " DataStore , rankings")
	if !CoreStorage(CoreRankingsStore) || !CoreStorage(CoreDataStoreStore) || CoreStorage(CoreMessagingStore) {
		t.Fatal("list parsing")
	}
}

func TestCoreRankingsRefusesMissingSettings(t *testing.T) {
	for _, v := range []string{"NEX_LEADERBOARDS_ADDR", "NEX_LEADERBOARDS_KEY", "LEADERBOARDS_INTERNAL_KEY"} {
		t.Setenv(v, "")
	}
	_, err := NewCoreRankings(Config{}, CoreTitle{Key: "t", Network: "wiiu"}, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_LEADERBOARDS_ADDR") {
		t.Fatalf("want a loud error, got %v", err)
	}
	t.Setenv("NEX_LEADERBOARDS_ADDR", "127.0.0.1:1")
	t.Setenv("LEADERBOARDS_INTERNAL_KEY", "k")
	t.Setenv("NEX_TITLE_STORAGE_ADDR", "127.0.0.1:1")
	t.Setenv("TITLE_STORAGE_INTERNAL_KEY", "k")
	_, err = NewCoreRankings(Config{}, CoreTitle{Key: "t", Network: "wiiu"}, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_ACCOUNT_GRPC_ADDR") {
		t.Fatalf("want the nn-account error, got %v", err)
	}
}

func TestCoreDataStoreRefusesMissingSettings(t *testing.T) {
	for _, v := range []string{"NEX_TITLE_STORAGE_ADDR", "NEX_TITLE_STORAGE_KEY", "TITLE_STORAGE_INTERNAL_KEY"} {
		t.Setenv(v, "")
	}
	_, err := NewCoreDataStore(Config{}, CoreTitle{Key: "t", Network: "wiiu"}, 0, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_TITLE_STORAGE_ADDR") {
		t.Fatalf("want a loud error, got %v", err)
	}
	t.Setenv("NEX_TITLE_STORAGE_ADDR", "127.0.0.1:1")
	t.Setenv("TITLE_STORAGE_INTERNAL_KEY", "k")
	_, err = NewCoreDataStore(Config{}, CoreTitle{Key: "t", Network: "wiiu"}, 0, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_ACCOUNT_GRPC_ADDR") {
		t.Fatalf("want the nn-account error, got %v", err)
	}
}

func TestCoreMessagingRefusesMissingSettings(t *testing.T) {
	for _, v := range []string{"NEX_CHAT_ADDR", "NEX_CHAT_KEY", "CHAT_INTERNAL_KEY"} {
		t.Setenv(v, "")
	}
	t.Setenv("NEX_CORE_STORAGE", "rankings, Messaging")
	if !CoreStorage(CoreMessagingStore) {
		t.Fatal("messaging flag not parsed")
	}
	_, err := NewCoreMessaging(Config{}, CoreTitle{Key: "t", Network: "3ds"})
	if err == nil || !strings.Contains(err.Error(), "NEX_CHAT_ADDR") {
		t.Fatalf("want a loud error, got %v", err)
	}
	t.Setenv("NEX_CHAT_ADDR", "127.0.0.1:1")
	t.Setenv("CHAT_INTERNAL_KEY", "k")
	_, err = NewCoreMessaging(Config{}, CoreTitle{Key: "t", Network: "3ds"})
	if err == nil || !strings.Contains(err.Error(), "NEX_ACCOUNT_GRPC_ADDR") {
		t.Fatalf("want the nn-account error, got %v", err)
	}
}

func TestScoreboardRankingsDefaultLocal(t *testing.T) {
	for _, v := range []string{
		"NEX_CORE_STORAGE", "NEX_LEADERBOARDS_ADDR", "NEX_LEADERBOARDS_KEY", "LEADERBOARDS_INTERNAL_KEY",
		"NEX_TITLE_STORAGE_ADDR", "NEX_TITLE_STORAGE_KEY", "TITLE_STORAGE_INTERNAL_KEY",
	} {
		t.Setenv(v, "")
	}
	core, src, err := ScoreboardRankings(Config{}, CoreTitle{Key: "tetris-axis", Name: "Tetris: Axis", Network: "3ds", Kind: "score"}, nil)
	if err != nil {
		t.Fatalf("default mode should succeed without core config: %v", err)
	}
	if core != nil {
		t.Fatalf("expected nil core store when NEX_CORE_STORAGE is empty, got %v", core)
	}
	if _, ok := src.(SQLRankings); !ok {
		t.Fatalf("expected SQLRankings source in default mode, got %T", src)
	}
}

func TestScoreboardRankingsRefusesMissingSettings(t *testing.T) {
	t.Setenv("NEX_CORE_STORAGE", "rankings")
	for _, v := range []string{
		"NEX_LEADERBOARDS_ADDR", "NEX_LEADERBOARDS_KEY", "LEADERBOARDS_INTERNAL_KEY",
		"NEX_TITLE_STORAGE_ADDR", "NEX_TITLE_STORAGE_KEY", "TITLE_STORAGE_INTERNAL_KEY",
	} {
		t.Setenv(v, "")
	}
	_, _, err := ScoreboardRankings(Config{}, CoreTitle{Key: "super-smash-bros-wiiu", Name: "Super Smash Bros. for Wii U", Network: "wiiu", Kind: "score"}, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=rankings:") || !strings.Contains(err.Error(), "NEX_LEADERBOARDS_ADDR") {
		t.Fatalf("want loud NEX_CORE_STORAGE=rankings leaderboards error, got %v", err)
	}
	t.Setenv("NEX_LEADERBOARDS_ADDR", "127.0.0.1:1")
	t.Setenv("LEADERBOARDS_INTERNAL_KEY", "k")
	_, _, err = ScoreboardRankings(Config{}, CoreTitle{Key: "super-smash-bros-wiiu", Name: "Super Smash Bros. for Wii U", Network: "wiiu", Kind: "score"}, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=rankings:") || !strings.Contains(err.Error(), "NEX_TITLE_STORAGE_ADDR") {
		t.Fatalf("want loud NEX_CORE_STORAGE=rankings title-storage error, got %v", err)
	}
	t.Setenv("NEX_TITLE_STORAGE_ADDR", "127.0.0.1:1")
	t.Setenv("TITLE_STORAGE_INTERNAL_KEY", "k")
	_, _, err = ScoreboardRankings(Config{}, CoreTitle{Key: "super-smash-bros-wiiu", Name: "Super Smash Bros. for Wii U", Network: "wiiu", Kind: "score"}, nil)
	if err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=rankings:") || !strings.Contains(err.Error(), "NEX_ACCOUNT_GRPC_ADDR") {
		t.Fatalf("want loud NEX_CORE_STORAGE=rankings nn-account error, got %v", err)
	}
}

type fakeCoreLBServer struct {
	lbpb.UnimplementedLeaderboardsServer
	mapped  *lbpb.MapTitleRequest
	entries []*lbpb.Entry
	lastKey string
}

func (f *fakeCoreLBServer) MapTitle(ctx context.Context, r *lbpb.MapTitleRequest) (*lbpb.MapTitleResponse, error) {
	if md, ok := metadata.FromIncomingContext(ctx); ok && len(md.Get("x-internal-key")) > 0 {
		f.lastKey = md.Get("x-internal-key")[0]
	}
	f.mapped = r
	return &lbpb.MapTitleResponse{Title: r.GetTitle()}, nil
}

func (f *fakeCoreLBServer) Submit(_ context.Context, r *lbpb.SubmitRequest) (*lbpb.SubmitResponse, error) {
	f.entries = append(f.entries, &lbpb.Entry{
		Account: r.GetAccount(), Score: r.GetScore(), Rank: 1, Position: 1,
		Info: r.GetInfo(), Groups: r.GetGroups(), Network: r.GetRef().GetNetwork(),
	})
	return &lbpb.SubmitResponse{Changed: true}, nil
}

func (f *fakeCoreLBServer) ListBoards(_ context.Context, _ *lbpb.ListBoardsRequest) (*lbpb.ListBoardsResponse, error) {
	return &lbpb.ListBoardsResponse{
		Boards: []*lbpb.Board{{Id: "1", Policy: &lbpb.Policy{Name: "Board 1", Kind: "score", Order: "desc"}}},
	}, nil
}

func (f *fakeCoreLBServer) Range(_ context.Context, _ *lbpb.RangeRequest) (*lbpb.RangeResponse, error) {
	return &lbpb.RangeResponse{Entries: f.entries, Total: int64(len(f.entries))}, nil
}

type fakeCoreTSServer struct {
	tspb.UnimplementedTitleStorageServer
	mapped   *tspb.MapTitleRequest
	upserted *tspb.UpsertTitleRequest
}

func (f *fakeCoreTSServer) MapTitle(_ context.Context, r *tspb.MapTitleRequest) (*tspb.MapTitleResponse, error) {
	f.mapped = r
	return &tspb.MapTitleResponse{}, nil
}

func (f *fakeCoreTSServer) UpsertTitle(_ context.Context, r *tspb.UpsertTitleRequest) (*tspb.TitleInfo, error) {
	f.upserted = r
	return &tspb.TitleInfo{Title: r.GetTitle()}, nil
}

type fakeResServer struct {
	respb.UnimplementedResolutionServer
}

func (fakeResServer) ResolvePid(_ context.Context, r *respb.ResolvePidRequest) (*respb.ResolvePidResponse, error) {
	return &respb.ResolvePidResponse{Found: true, AccountId: "acct-" + r.GetNamespace()}, nil
}

func TestScoreboardRankingsCoreModeEndToEnd(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := grpc.NewServer()
	lb := &fakeCoreLBServer{}
	ts := &fakeCoreTSServer{}
	lbpb.RegisterLeaderboardsServer(srv, lb)
	tspb.RegisterTitleStorageServer(srv, ts)
	respb.RegisterResolutionServer(srv, fakeResServer{})
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)

	addr := lis.Addr().String()
	t.Setenv("NEX_CORE_STORAGE", "rankings")
	t.Setenv("NEX_LEADERBOARDS_ADDR", addr)
	t.Setenv("NEX_LEADERBOARDS_KEY", "lb-secret")
	t.Setenv("NEX_TITLE_STORAGE_ADDR", addr)
	t.Setenv("NEX_TITLE_STORAGE_KEY", "ts-secret")

	title := CoreTitle{Key: "pokken-tournament", Name: "Pokken Tournament", Network: "wiiu", Kind: "score"}
	core, src, err := ScoreboardRankings(Config{AccountGRPCAddr: addr, AccountGRPCKey: "acct-key"}, title, nil)
	if err != nil {
		t.Fatalf("ScoreboardRankings core mode: %v", err)
	}
	if core == nil || src != core {
		t.Fatalf("expected core store to also be the rankingsapi.Source: core=%v src=%T", core, src)
	}
	if lb.mapped.GetTitle() != "pokken-tournament" || lb.mapped.GetNetwork() != "wiiu" || lb.lastKey != "lb-secret" {
		t.Fatalf("leaderboards registration mismatch: mapped=%+v key=%q", lb.mapped, lb.lastKey)
	}
	if ts.mapped.GetTitle() != "pokken-tournament" || ts.upserted.GetCrossNetwork() != tspb.Tristate_TRISTATE_FALSE {
		t.Fatalf("title-storage registration mismatch: mapped=%+v upserted=%+v", ts.mapped, ts.upserted)
	}

	// Wire through scoreboard.Install with nil DB and submit a score via the NEX protocol hook.
	proto := commonranking.NewCommonProtocol(ranking.NewProtocol())
	if err := scoreboard.Install(proto, nil, nil, core); err != nil {
		t.Fatalf("scoreboard.Install core: %v", err)
	}
	d := rankingtypes.NewRankingScoreData()
	d.Category, d.Score, d.OrderBy = 1, 9001, 1
	if err := proto.InsertRankingByPIDAndRankingScoreData(types.NewPID(12345), d, types.NewUInt64(42)); err != nil {
		t.Fatalf("Insert via protocol: %v", err)
	}

	// Serve the rankingsapi contract over the returned Source and read back the submitted row.
	rec := httptest.NewRecorder()
	rankingsapi.Handler(RankingsNetwork, src).ServeHTTP(rec, httptest.NewRequest("GET", "/internal/rankings/boards/1", nil))
	if rec.Code != 200 {
		t.Fatalf("rankingsapi GET board 1: status %d body %s", rec.Code, rec.Body.String())
	}
	var page rankingsapi.Page
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Rows) != 1 || page.Rows[0].Score != 9001 || page.Rows[0].AccountID != "acct-wiiu" || page.Rows[0].PID != "12345" {
		t.Fatalf("unexpected rankingsapi page: %+v", page)
	}
}
