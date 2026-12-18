package mk8wiiu

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/openpak/nex/internal/coredatastore"
	"github.com/openpak/nex/internal/coreranking"
	lbpb "github.com/openpak/nex/internal/leaderboardspb"
	tspb "github.com/openpak/nex/internal/titlestoragepb"
)

type fakeStore struct {
	err          error
	course       int
	limit        int
	offset       int
	player       string
	officialOnly bool
}

func (f *fakeStore) Highlights(_ context.Context, _ string, limit, offset int) ([]apiObject, int, error) {
	f.limit, f.offset = limit, offset
	return []apiObject{{ID: 7, Owner: "1800000005", Tags: []string{}}}, 31, f.err
}
func (f *fakeStore) Object(_ context.Context, id uint64) (apiObject, error) {
	if id != 7 {
		return apiObject{}, errAPINotFound
	}
	return apiObject{ID: 7}, f.err
}
func (f *fakeStore) Ghosts(_ context.Context, course int, _ string, limit, offset int) ([]apiObject, int, error) {
	f.course, f.limit, f.offset = course, limit, offset
	return nil, 0, f.err
}
func (f *fakeStore) Rankings(_ context.Context, course, limit, offset int) ([]apiRank, int, error) {
	f.course, f.limit, f.offset = course, limit, offset
	return []apiRank{{Rank: 1, Player: "5", Score: 83456, Time: formatTime(83456)}}, 1, f.err
}
func (f *fakeStore) Courses(context.Context) ([]apiCourse, error) { return nil, f.err }
func (f *fakeStore) PlayerRankings(context.Context, string) ([]apiPlayerRank, error) {
	return nil, f.err
}
func (f *fakeStore) PlayerTournaments(_ context.Context, pid string, limit, offset int) ([]apiPlayerTournament, int, error) {
	f.player, f.limit, f.offset = pid, limit, offset
	return nil, 0, f.err
}
func (f *fakeStore) Tournaments(_ context.Context, limit, offset int) ([]apiTournament, int, error) {
	f.officialOnly = false
	return []apiTournament{
		{ID: 20001, Name: "Official Cup", Official: true, RepeatType: 1, GamesetNum: 12, RedTeam: "Fire", BlueTeam: "Ice", TeamScores: []int64{10, 20, 1, 1}},
		{ID: 20002, Name: "Player Cup", Official: false},
	}, 2, f.err
}
func (f *fakeStore) OfficialTournaments(_ context.Context, limit, offset int) ([]apiTournament, int, error) {
	f.officialOnly = true
	return []apiTournament{
		{ID: 20001, Name: "Official Cup", Official: true, RepeatType: 1, GamesetNum: 12, RedTeam: "Fire", BlueTeam: "Ice", TeamScores: []int64{10, 20, 1, 1}},
	}, 1, f.err
}
func (f *fakeStore) Tournament(_ context.Context, id uint32, season int64, limit, offset int, player string) (apiTournament, error) {
	f.limit, f.offset, f.player = limit, offset, player
	if id != 20001 {
		return apiTournament{}, errAPINotFound
	}
	return apiTournament{ID: id, Season: season}, f.err
}
func (f *fakeStore) UpsertOfficialCup(_ context.Context, req OfficialCupRequest) (apiTournament, error) {
	if _, err := req.normalizeAndValidate(); err != nil {
		return apiTournament{}, err
	}
	return apiTournament{ID: 20099, Name: req.Name, Official: true}, nil
}
func (f *fakeStore) DeleteOfficialCup(_ context.Context, id uint32) (bool, error) {
	return id == 20099, nil
}
func (f *fakeStore) OfficialCupParticipants(_ context.Context, id uint32, season int64) (CupParticipantsResponse, error) {
	if id != 20001 {
		return CupParticipantsResponse{}, errAPINotFound
	}
	if season == 0 {
		season = 1
	}
	return CupParticipantsResponse{
		Game: "mk8", Namespace: "wiiu", EventID: id, Season: season,
		Participants: []CupParticipant{{Subject: "1800000005", PID: "1800000005", Score: 42}},
	}, nil
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

func TestAPIPaging(t *testing.T) {
	f := &fakeStore{}
	h := newAPI(f, nil)
	w := get(t, h, "/api/v1/mktv?limit=500&offset=40")
	if w.Code != 200 || f.limit != apiMaxLimit || f.offset != 40 {
		t.Fatalf("code %d limit %d offset %d", w.Code, f.limit, f.offset)
	}
	var p apiPage[apiObject]
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || p.Total != 31 || len(p.Items) != 1 || p.Items[0].Owner != "1800000005" {
		t.Fatalf("page %+v err %v", p, err)
	}
	get(t, h, "/api/v1/mktv")
	if f.limit != apiDefaultLimit {
		t.Fatalf("default limit %d", f.limit)
	}
	for _, bad := range []string{"limit=x", "offset=-1", "limit=-3"} {
		if c := get(t, h, "/api/v1/mktv?"+bad).Code; c != 400 {
			t.Errorf("%s: code %d", bad, c)
		}
	}
}

func TestAPIEmptyListIsArray(t *testing.T) {
	w := get(t, newAPI(&fakeStore{}, nil), "/api/v1/courses/3/ghosts")
	if !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Fatalf("empty ghosts should be [], got %s", w.Body)
	}
}

func TestAPIRankingsAndCourse(t *testing.T) {
	f := &fakeStore{}
	w := get(t, newAPI(f, nil), "/api/v1/courses/12/rankings?limit=5")
	if w.Code != 200 || f.course != 12 || f.limit != 5 || !strings.Contains(w.Body.String(), `"time":"1:23.456"`) {
		t.Fatalf("code %d course %d body %s", w.Code, f.course, w.Body)
	}
	if c := get(t, newAPI(f, nil), "/api/v1/courses/abc/rankings").Code; c != 400 {
		t.Fatalf("bad course: %d", c)
	}
}

func TestAPINotFoundAndStoreDown(t *testing.T) {
	h := newAPI(&fakeStore{}, nil)
	if c := get(t, h, "/api/v1/objects/9").Code; c != 404 {
		t.Errorf("missing object: %d", c)
	}
	if c := get(t, h, "/api/v1/tournaments/5").Code; c != 404 {
		t.Errorf("missing tournament: %d", c)
	}
	if c := get(t, h, "/api/v1/tournaments/20001?season=0").Code; c != 400 {
		t.Errorf("season 0: %d", c)
	}
	down := newAPI(&fakeStore{err: errors.New("pq: boom")}, nil)
	w := get(t, down, "/api/v1/mktv")
	if w.Code != 503 || strings.Contains(w.Body.String(), "boom") {
		t.Errorf("a store error must be 503 without leaking detail: %d %s", w.Code, w.Body)
	}
}

func TestAPIOwnerAndPlayer(t *testing.T) {
	h := newAPI(&fakeStore{}, nil)
	for _, bad := range []string{"/api/v1/mktv?owner=x", "/api/v1/courses/1/ghosts?owner=1%3Bdrop", "/api/v1/players/abc/rankings"} {
		if c := get(t, h, bad).Code; c != 400 {
			t.Errorf("%s: %d", bad, c)
		}
	}
	if w := get(t, h, "/api/v1/players/1800000005/rankings"); w.Code != 200 || !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Errorf("player rankings: %d %s", w.Code, w.Body)
	}
	if c := get(t, h, "/api/v1/mktv?owner=1800000005").Code; c != 200 {
		t.Errorf("owner filter: %d", c)
	}
}

func TestAPIReadOnly(t *testing.T) {
	w := httptest.NewRecorder()
	newAPI(&fakeStore{}, nil).ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/mktv", nil))
	if w.Code != 405 {
		t.Fatalf("POST: %d", w.Code)
	}
}

func TestAPIBody(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 16))
	body := func(content []byte) apiBodies {
		return func(context.Context, uint64) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(string(content))), nil
		}
	}
	if c := get(t, newAPI(&fakeStore{}, nil), "/api/v1/objects/7/body").Code; c != 501 {
		t.Errorf("no S3: %d", c)
	}
	w := get(t, newAPI(&fakeStore{}, body(png)), "/api/v1/objects/7/body")
	if w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("png served as %q", w.Header().Get("Content-Type"))
	}
	w = get(t, newAPI(&fakeStore{}, body([]byte("<html><script>x</script>"))), "/api/v1/objects/7/body")
	if w.Header().Get("Content-Type") != "application/octet-stream" || w.Header().Get("Content-Disposition") != "attachment" {
		t.Errorf("html must never be served as html: %v", w.Header())
	}
	if c := get(t, newAPI(&fakeStore{}, body(png)), "/api/v1/objects/8/body").Code; c != 404 {
		t.Errorf("unlisted object body: %d", c)
	}
}

func TestFormatTime(t *testing.T) {
	for in, want := range map[int64]string{0: "0:00.000", 59999: "0:59.999", 83456: "1:23.456", 600001: "10:00.001", -5: "0:00.000"} {
		if got := formatTime(in); got != want {
			t.Errorf("%d: %q want %q", in, got, want)
		}
	}
}

func TestNexTime(t *testing.T) {
	if nexTime("0") != nil || nexTime("junk") != nil {
		t.Fatal("zero and junk are unset")
	}
	// 2026-10-30 12:34:56 packed: second | minute<<6 | hour<<12 | day<<17 | month<<22 | year<<26
	packed := uint64(56) | 34<<6 | 12<<12 | 30<<17 | 10<<22 | 2026<<26
	got := nexTime(strconv.FormatUint(packed, 10))
	if got == nil || got.Year() != 2026 || got.Month() != 10 || got.Day() != 30 || got.Hour() != 12 {
		t.Fatalf("got %v", got)
	}
}

// TestPostgresAPI runs the real queries against a throwaway database; set MK8_TEST_DATABASE_URL.
func TestPostgresAPI(t *testing.T) {
	url := os.Getenv("MK8_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("MK8_TEST_DATABASE_URL not set")
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DROP SCHEMA IF EXISTS mk8 CASCADE`); err != nil {
		t.Fatal(err)
	}
	if _, err := newRankingStore(db); err != nil {
		t.Fatal(err)
	}
	if _, err := newTournamentStore(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(datastoreSchema); err != nil {
		t.Fatal(err)
	}
	mustExec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// 1 highlight, 2 its thumbnail, 3 ghost on course 4, 4 unfinished ghost, 5 private, 6 deleted.
	// Columns: owner, size, name, data_type, refer_data_id, permission, slot, uploaded, deleted.
	ins := `INSERT INTO mk8.datastore_objects (owner_pid, size, name, data_type, permission, refer_data_id, persistence_slot, uploaded, deleted, tags) VALUES ($1,$2,$3,$4,$6,$5,$7,$8,$9,'{a}')`
	mustExec(ins, 1800000005, 100, "hl", 1, 0, 0, 0xFFFF, true, false)
	mustExec(ins, 1800000005, 10, "th", 1, 1, 0, nil, true, false)
	mustExec(ins, 1800000006, 10, "gh", 4, 0, 0, 2, true, false)
	mustExec(ins, 1800000006, 10, "gh2", 4, 0, 0, 3, false, false)
	mustExec(ins, 1800000007, 10, "pv", 1, 0, 3, nil, true, false)
	mustExec(ins, 1800000007, 10, "dl", 1, 0, 0, nil, true, true)
	mustExec(`INSERT INTO mk8.ranking_scores (category, pid, unique_id, score, order_by, param) VALUES (4, 1800000006, 1, 90000, 0, 0), (4, 1800000005, 2, 80000, 0, 0), (5, 1800000005, 3, 70000, 0, 0)`)
	mustExec(`INSERT INTO mk8.tournaments (owner_pid, attributes, community_id, community_code, name, start_datetime, end_datetime) VALUES (1800000005, '{1,2}', 9, '111122223333', 'Cup', 0, 0)`)
	mustExec(`INSERT INTO mk8.tournament_scores (tournament_id, season_id, pid, score, team_id) VALUES (20000, 1, 1800000005, 10, 0), (20000, 1, 1800000006, 30, 0)`)

	p := &pgAPI{db: db, mktvType: -1}
	ctx := context.Background()
	hl, total, err := p.Highlights(ctx, "", 10, 0)
	if err != nil || total != 1 || hl[0].Name != "hl" {
		t.Fatalf("highlights should be the one public finished unreferring non-slot object: %d %+v %v", total, hl, err)
	}
	if hl[0].Thumbnail == nil || hl[0].Slot != nil || hl[0].Course != nil {
		t.Fatalf("highlight lost its thumbnail, grew a slot, or got a course: %+v", hl[0])
	}
	if hl[0].YouTubeID != "" {
		t.Fatalf("no video table yet, got %q", hl[0].YouTubeID)
	}
	mustExec(youtubeSchema)
	mustExec(`INSERT INTO mk8.mktv_videos (data_id, owner_pid, status, youtube_id) VALUES (1, 1800000005, 'uploaded', 'dQw4w9WgXcQ'), (2, 1800000005, 'failed', 'zzzzzzzzzzz')`)
	if hl, _, _ = p.Highlights(ctx, "", 10, 0); hl[0].YouTubeID != "dQw4w9WgXcQ" {
		t.Fatalf("uploaded video id missing: %+v", hl[0])
	}
	if o, _ := p.Object(ctx, 2); o.YouTubeID != "" {
		t.Fatalf("a failed upload must not expose an id: %+v", o)
	}
	if _, err := p.Object(ctx, 5); !errors.Is(err, errAPINotFound) {
		t.Fatalf("private object must be hidden: %v", err)
	}
	gh, total, err := p.Ghosts(ctx, 4, "", 10, 0)
	if err != nil || total != 1 || gh[0].Name != "gh" || gh[0].Slot == nil || *gh[0].Slot != 2 || gh[0].Course == nil || *gh[0].Course != 4 {
		t.Fatalf("ghosts: %+v %d %v", gh, total, err)
	}
	rk, total, err := p.Rankings(ctx, 4, 10, 0)
	if err != nil || total != 2 || rk[0].Player != "1800000005" || rk[0].Rank != 1 || rk[1].Time != "1:30.000" {
		t.Fatalf("rankings: %+v %d %v", rk, total, err)
	}
	courses, err := p.Courses(ctx)
	if err != nil || len(courses) != 2 || courses[0] != (apiCourse{Course: 4, Ranked: 2, Ghosts: 1}) || courses[1].Course != 5 {
		t.Fatalf("courses: %+v %v", courses, err)
	}
	if _, total, _ := p.Highlights(ctx, "1800000006", 10, 0); total != 0 {
		t.Fatalf("owner filter: %d", total)
	}
	if _, total, _ := p.Ghosts(ctx, 4, "1800000006", 10, 0); total != 1 {
		t.Fatalf("ghost owner filter: %d", total)
	}
	pr, err := p.PlayerRankings(ctx, "1800000006")
	if err != nil || len(pr) != 1 || pr[0].Rank != 2 || pr[0].Of != 2 || pr[0].Time != "1:30.000" {
		t.Fatalf("player rankings: %+v %v", pr, err)
	}
	tl, total, err := p.Tournaments(ctx, 10, 0)
	if err != nil || total != 1 || tl[0].Name != "Cup" || tl[0].Start != nil {
		t.Fatalf("tournaments: %+v %v", tl, err)
	}
	tt, err := p.Tournament(ctx, tl[0].ID, 0, 10, 0, "")
	if err != nil || len(tt.Scores) != 2 || tt.TotalScores != 2 || tt.Scores[0].Score != 30 || tt.Scores[0].Rank != 1 || tt.CurrentSeason != 1 {
		t.Fatalf("tournament: %+v %v", tt, err)
	}
	if _, err := p.Tournament(ctx, 1, 0, 10, 0, ""); !errors.Is(err, errAPINotFound) {
		t.Fatalf("missing tournament: %v", err)
	}
}

func TestTournamentOfficialAPIAndAdminEndpoints(t *testing.T) {
	f := &fakeStore{}
	h := newAPI(f, nil)

	w := get(t, h, "/api/v1/tournaments?official=true")
	if w.Code != 200 || !f.officialOnly || !strings.Contains(w.Body.String(), `"official":true`) || strings.Contains(w.Body.String(), "Player Cup") {
		t.Fatalf("official filter failed: %d %s", w.Code, w.Body.String())
	}

	reqJSON := func(method, path, key string, body any) *httptest.ResponseRecorder {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, r)
		if key != "" {
			req.Header.Set("X-Internal-Key", key)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	start := time.Date(2030, 5, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(48 * time.Hour)
	cupReq := OfficialCupRequest{
		Name: "Weekend Cup", Description: "Official", RepeatType: 1, GamesetNum: 12,
		RedTeam: "Fire", BlueTeam: "Ice", Start: &start, End: &end,
	}

	// Unset MK8_TOURNAMENT_ADMIN_KEY -> 404.
	t.Setenv("MK8_TOURNAMENT_ADMIN_KEY", "")
	if c := reqJSON(http.MethodPost, "/internal/v1/tournaments/validate", "", cupReq).Code; c != http.StatusNotFound {
		t.Fatalf("unset key validate: want 404, got %d", c)
	}

	t.Setenv("MK8_TOURNAMENT_ADMIN_KEY", "mk8-secret")
	if c := reqJSON(http.MethodPost, "/internal/v1/tournaments/validate", "wrong", cupReq).Code; c != http.StatusUnauthorized {
		t.Fatalf("wrong key: want 401, got %d", c)
	}
	if rec := reqJSON(http.MethodPost, "/internal/v1/tournaments/validate", "mk8-secret", cupReq); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("validate: %d %s", rec.Code, rec.Body.String())
	}
	if rec := reqJSON(http.MethodPut, "/internal/v1/tournaments", "mk8-secret", cupReq); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":20099`) {
		t.Fatalf("upsert: %d %s", rec.Code, rec.Body.String())
	}
	if rec := reqJSON(http.MethodGet, "/internal/v1/tournaments/20001/participants", "mk8-secret", nil); rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Body.String(), `"namespace":"wiiu"`) {
		t.Fatalf("participants: %d %q %s", rec.Code, rec.Header().Get("Cache-Control"), rec.Body.String())
	}
	if rec := reqJSON(http.MethodDelete, "/internal/v1/tournaments/20099", "mk8-secret", nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"deleted":true`) {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
	}
}

// --- Fake SQL driver & gRPC stubs for pgAPI / coreAPI unit tests ---

type stubQueryResult struct {
	cols    []string
	rows    [][]driver.Value
	errAt   int // if >= 0, Next returns iterErr when idx == errAt
	iterErr error
	onClose func()
}

type stubRows struct {
	cols    []string
	rows    [][]driver.Value
	idx     int
	errAt   int
	iterErr error
	onClose func()
	closed  bool
}

func (r *stubRows) Columns() []string { return r.cols }
func (r *stubRows) Close() error {
	if !r.closed {
		r.closed = true
		if r.onClose != nil {
			r.onClose()
		}
	}
	return nil
}
func (r *stubRows) Next(dest []driver.Value) error {
	if r.iterErr != nil && r.idx == r.errAt {
		return r.iterErr
	}
	if r.idx >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.idx])
	r.idx++
	return nil
}

type stubSQLHandler func(query string, args []driver.NamedValue) (stubQueryResult, error)

type stubConnector struct{ fn stubSQLHandler }

func (c stubConnector) Connect(context.Context) (driver.Conn, error) { return stubConn{fn: c.fn}, nil }
func (c stubConnector) Driver() driver.Driver                        { return nil }

type stubConn struct{ fn stubSQLHandler }

func (c stubConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unused") }
func (c stubConn) Close() error                        { return nil }
func (c stubConn) Begin() (driver.Tx, error)           { return nil, errors.New("unused") }
func (c stubConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	res, err := c.fn(query, args)
	if err != nil {
		return nil, err
	}
	if res.iterErr == nil {
		res.errAt = -1
	}
	return &stubRows{
		cols:    res.cols,
		rows:    res.rows,
		errAt:   res.errAt,
		iterErr: res.iterErr,
		onClose: res.onClose,
	}, nil
}

func openStubDB(t *testing.T, fn stubSQLHandler) *sql.DB {
	t.Helper()
	db := sql.OpenDB(stubConnector{fn: fn})
	t.Cleanup(func() { _ = db.Close() })
	return db
}

var tournamentRowCols = []string{
	"id", "owner_pid", "name", "description", "community_code", "attributes", "metadata",
	"start_daytime", "end_daytime", "start_time", "end_time", "start_datetime", "end_datetime",
	"official", "total_participants", "season_id", "created",
}

func TestTournamentsFilteredClosesRowsBeforeTeamScores(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	outerOpen := false
	teamQueriesWhileOpen := 0

	db := openStubDB(t, func(q string, args []driver.NamedValue) (stubQueryResult, error) {
		switch {
		case strings.HasPrefix(q, "SELECT count(*) FROM mk8.tournaments"):
			return stubQueryResult{cols: []string{"count"}, rows: [][]driver.Value{{int64(2)}}}, nil
		case strings.Contains(q, "FROM mk8.tournaments"):
			mu.Lock()
			outerOpen = true
			mu.Unlock()
			return stubQueryResult{
				cols: tournamentRowCols,
				rows: [][]driver.Value{
					{int64(20001), "1", "Cup A", "", "111122223333", []byte("{0,0,0,0,2}"), []byte{}, int64(0), int64(0), int64(0), int64(0), "0", "0", true, int64(10), int64(2), now},
					{int64(20002), "1", "Cup B", "", "444455556666", []byte("{0,0,0,0,2}"), []byte{}, int64(0), int64(0), int64(0), int64(0), "0", "0", false, int64(5), int64(1), now},
				},
				onClose: func() {
					mu.Lock()
					outerOpen = false
					mu.Unlock()
				},
			}, nil
		case strings.Contains(q, "GROUP BY team_id"):
			mu.Lock()
			if outerOpen {
				teamQueriesWhileOpen++
			}
			mu.Unlock()
			return stubQueryResult{
				cols: []string{"team_id", "sum", "count"},
				rows: [][]driver.Value{{int64(0), int64(15), int64(2)}, {int64(1), int64(20), int64(1)}},
			}, nil
		default:
			t.Fatalf("unexpected query: %s", q)
			return stubQueryResult{}, nil
		}
	})
	// Single-connection pool would deadlock if loadTeamScores ran inside rows.Next().
	db.SetMaxOpenConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	p := &pgAPI{db: db}
	got, total, err := p.Tournaments(ctx, 20, 0)
	if err != nil {
		t.Fatalf("Tournaments error: %v", err)
	}
	if total != 2 || len(got) != 2 {
		t.Fatalf("got %d (total %d), want 2", len(got), total)
	}
	if teamQueriesWhileOpen != 0 {
		t.Fatalf("loadTeamScores ran %d times while outer rows were open", teamQueriesWhileOpen)
	}
	for _, item := range got {
		if len(item.TeamScores) != 4 || item.TeamScores[0] != 13 || item.TeamScores[1] != 19 || item.TeamScores[2] != 2 || item.TeamScores[3] != 1 {
			t.Fatalf("unexpected team scores on %d: %v", item.ID, item.TeamScores)
		}
	}

	// Iteration error must abort before calling loadTeamScores.
	boom := errors.New("stream broken")
	teamCalled := false
	errDB := openStubDB(t, func(q string, _ []driver.NamedValue) (stubQueryResult, error) {
		switch {
		case strings.HasPrefix(q, "SELECT count(*) FROM mk8.tournaments"):
			return stubQueryResult{cols: []string{"count"}, rows: [][]driver.Value{{int64(1)}}}, nil
		case strings.Contains(q, "FROM mk8.tournaments"):
			return stubQueryResult{cols: tournamentRowCols, errAt: 0, iterErr: boom}, nil
		case strings.Contains(q, "GROUP BY team_id"):
			teamCalled = true
			return stubQueryResult{}, nil
		default:
			return stubQueryResult{}, nil
		}
	})
	if _, _, err := (&pgAPI{db: errDB}).Tournaments(ctx, 20, 0); !errors.Is(err, boom) {
		t.Fatalf("want boom, got %v", err)
	}
	if teamCalled {
		t.Fatal("loadTeamScores should not run after rows iteration error")
	}
}

func TestTournamentSeasonAndCurrentSeason(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	var seasonCountCalls int
	var lastSeasonArg int64

	db := openStubDB(t, func(q string, args []driver.NamedValue) (stubQueryResult, error) {
		switch {
		case strings.Contains(q, "FROM mk8.tournaments WHERE id = $1"):
			return stubQueryResult{
				cols: tournamentRowCols,
				rows: [][]driver.Value{
					{int64(20001), "1", "Cup", "", "111122223333", []byte("{0,0,0,0,1}"), []byte{}, int64(0), int64(0), int64(0), int64(0), "0", "0", true, int64(42), int64(3), now},
				},
			}, nil
		case strings.HasPrefix(q, "SELECT count(*) FROM mk8.tournament_scores"):
			seasonCountCalls++
			lastSeasonArg = args[1].Value.(int64)
			return stubQueryResult{cols: []string{"count"}, rows: [][]driver.Value{{int64(7)}}}, nil
		case strings.Contains(q, "FROM mk8.tournament_scores"):
			return stubQueryResult{cols: []string{"pid", "score", "team_id", "last_update"}}, nil
		default:
			t.Fatalf("unexpected query: %s", q)
			return stubQueryResult{}, nil
		}
	})
	p := &pgAPI{db: db}
	ctx := context.Background()

	// Omitted season: keeps lifetime total_participants, preserves CurrentSeason, populates TotalScores.
	cur, err := p.Tournament(ctx, 20001, 0, 10, 0, "")
	if err != nil {
		t.Fatalf("default season: %v", err)
	}
	if cur.Season != 3 || cur.CurrentSeason != 3 || cur.Participants != 42 || cur.TotalScores != 7 || seasonCountCalls != 1 || lastSeasonArg != 3 {
		t.Fatalf("default season got season=%d current=%d participants=%d total_scores=%d countCalls=%d arg=%d", cur.Season, cur.CurrentSeason, cur.Participants, cur.TotalScores, seasonCountCalls, lastSeasonArg)
	}

	// Explicit season: preserves CurrentSeason=3, overwrites Season=1, scopes Participants=7.
	past, err := p.Tournament(ctx, 20001, 1, 10, 0, "")
	if err != nil {
		t.Fatalf("explicit season: %v", err)
	}
	if past.Season != 1 || past.CurrentSeason != 3 || past.Participants != 7 || past.TotalScores != 7 || seasonCountCalls != 2 || lastSeasonArg != 1 {
		t.Fatalf("explicit season got season=%d current=%d participants=%d total_scores=%d countCalls=%d arg=%d", past.Season, past.CurrentSeason, past.Participants, past.TotalScores, seasonCountCalls, lastSeasonArg)
	}
	b, _ := json.Marshal(past)
	if !strings.Contains(string(b), `"current_season":3`) || !strings.Contains(string(b), `"season":1`) || !strings.Contains(string(b), `"total_scores":7`) {
		t.Fatalf("unexpected json: %s", b)
	}
}

func TestTournamentDetailPaginationAndMyScore(t *testing.T) {
	f := &fakeStore{}
	h := newAPI(f, nil)
	if c := get(t, h, "/api/v1/tournaments/20001").Code; c != 200 || f.limit != 100 || f.offset != 0 || f.player != "" {
		t.Fatalf("defaults: code=%d limit=%d offset=%d player=%q", c, f.limit, f.offset, f.player)
	}
	if c := get(t, h, "/api/v1/tournaments/20001?limit=500&offset=50&player=001800000005").Code; c != 200 || f.limit != 100 || f.offset != 50 || f.player != "1800000005" {
		t.Fatalf("params: code=%d limit=%d offset=%d player=%q", c, f.limit, f.offset, f.player)
	}
	for _, bad := range []string{"player=abc", "player=-1", "player=999999999999999999999", "limit=-1", "offset=-1"} {
		if c := get(t, h, "/api/v1/tournaments/20001?"+bad).Code; c != 400 {
			t.Errorf("%s: got %d, want 400", bad, c)
		}
	}

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var myScoreQueries int
	var myScoreFound bool
	var lastLimit, lastOffset int64
	db := openStubDB(t, func(q string, args []driver.NamedValue) (stubQueryResult, error) {
		switch {
		case strings.Contains(q, "FROM mk8.tournaments WHERE id = $1"):
			return stubQueryResult{
				cols: tournamentRowCols,
				rows: [][]driver.Value{
					{int64(20001), "1", "Cup", "", "111122223333", []byte("{1,3,3,1,1}"), []byte{}, int64(0), int64(0), int64(0), int64(0), "0", "0", true, int64(25), int64(2), now},
				},
			}, nil
		case strings.HasPrefix(q, "SELECT count(*) FROM mk8.tournament_scores"):
			return stubQueryResult{cols: []string{"count"}, rows: [][]driver.Value{{int64(25)}}}, nil
		case strings.Contains(q, "AND s.pid = $3::numeric"):
			mu.Lock()
			myScoreQueries++
			found := myScoreFound
			mu.Unlock()
			if !found {
				return stubQueryResult{cols: []string{"pid", "score", "team_id", "last_update", "rank"}}, nil
			}
			return stubQueryResult{
				cols: []string{"pid", "score", "team_id", "last_update", "rank"},
				rows: [][]driver.Value{{"1800000099", int64(12), int64(1), now, int64(19)}},
			}, nil
		case strings.Contains(q, "LIMIT $3 OFFSET $4"):
			mu.Lock()
			lastLimit = args[2].Value.(int64)
			lastOffset = args[3].Value.(int64)
			mu.Unlock()
			return stubQueryResult{
				cols: []string{"pid", "score", "team_id", "last_update"},
				rows: [][]driver.Value{
					{"1800000001", int64(50), int64(0), now},
					{"1800000002", int64(40), int64(1), now},
				},
			}, nil
		default:
			t.Fatalf("unexpected query: %s", q)
			return stubQueryResult{}, nil
		}
	})
	db.SetMaxOpenConns(1)
	p := &pgAPI{db: db}
	ctx := context.Background()

	// Player on current page: copied from Scores, no extra query.
	got, err := p.Tournament(ctx, 20001, 0, 2, 10, "1800000002")
	if err != nil {
		t.Fatalf("in-page player: %v", err)
	}
	if lastLimit != 2 || lastOffset != 10 || got.TotalScores != 25 || len(got.Scores) != 2 || got.Scores[0].Rank != 11 || got.Scores[1].Rank != 12 {
		t.Fatalf("pagination mismatch: %+v", got)
	}
	if got.MyScore == nil || got.MyScore.Player != "1800000002" || got.MyScore.Rank != 12 || got.MyScore.Score != 40 || myScoreQueries != 0 {
		t.Fatalf("in-page my_score mismatch: %+v queries=%d", got.MyScore, myScoreQueries)
	}

	// Player outside current page (present in DB).
	myScoreFound = true
	got, err = p.Tournament(ctx, 20001, 0, 2, 10, "1800000099")
	if err != nil {
		t.Fatalf("off-page player: %v", err)
	}
	if got.MyScore == nil || got.MyScore.Player != "1800000099" || got.MyScore.Rank != 19 || got.MyScore.Score != 12 || myScoreQueries != 1 {
		t.Fatalf("off-page my_score mismatch: %+v queries=%d", got.MyScore, myScoreQueries)
	}

	// Player with no score.
	myScoreFound = false
	got, err = p.Tournament(ctx, 20001, 0, 2, 10, "1800000123")
	if err != nil {
		t.Fatalf("missing player: %v", err)
	}
	if got.MyScore != nil || myScoreQueries != 2 {
		t.Fatalf("missing player should leave my_score nil: %+v queries=%d", got.MyScore, myScoreQueries)
	}
}

func TestPlayerTournaments(t *testing.T) {
	f := &fakeStore{}
	h := newAPI(f, nil)
	for _, bad := range []string{"/api/v1/players/abc/tournaments", "/api/v1/players/999999999999999999999/tournaments", "/api/v1/players/5/tournaments?limit=-1"} {
		if c := get(t, h, bad).Code; c != 400 {
			t.Errorf("%s: got %d, want 400", bad, c)
		}
	}
	w := get(t, h, "/api/v1/players/1800000005/tournaments")
	if w.Code != 200 || f.player != "1800000005" || f.limit != 50 || f.offset != 0 || !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Fatalf("defaults: code=%d limit=%d offset=%d body=%s", w.Code, f.limit, f.offset, w.Body)
	}
	if c := get(t, h, "/api/v1/players/1800000005/tournaments?limit=250&offset=15").Code; c != 200 || f.limit != 100 || f.offset != 15 {
		t.Fatalf("cap: code=%d limit=%d offset=%d", c, f.limit, f.offset)
	}

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	db := openStubDB(t, func(q string, args []driver.NamedValue) (stubQueryResult, error) {
		switch {
		case strings.HasPrefix(q, "SELECT count(*) FROM mk8.tournament_scores WHERE pid = $1::numeric"):
			return stubQueryResult{cols: []string{"count"}, rows: [][]driver.Value{{int64(2)}}}, nil
		case strings.Contains(q, "JOIN mk8.tournaments t ON t.id = s.tournament_id"):
			return stubQueryResult{
				cols: []string{"id", "name", "official", "season_id", "rank", "score", "team_id", "last_update"},
				rows: [][]driver.Value{
					{int64(900001), "Weekend Cup", true, int64(3), int64(4), int64(88), int64(1), now},
				},
			}, nil
		default:
			t.Fatalf("unexpected query: %s", q)
			return stubQueryResult{}, nil
		}
	})
	items, total, err := (&pgAPI{db: db}).PlayerTournaments(context.Background(), "1800000005", 50, 0)
	if err != nil || total != 2 || len(items) != 1 {
		t.Fatalf("PlayerTournaments: items=%+v total=%d err=%v", items, total, err)
	}
	want := apiPlayerTournament{ID: 900001, Name: "Weekend Cup", Official: true, Season: 3, Rank: 4, Score: 88, Team: 1, Updated: now}
	if items[0] != want {
		t.Fatalf("got %+v, want %+v", items[0], want)
	}
	b, _ := json.Marshal(items[0])
	for _, key := range []string{`"id":900001`, `"name":"Weekend Cup"`, `"official":true`, `"season":3`, `"rank":4`, `"score":88`, `"team":1`, `"updated":`} {
		if !strings.Contains(string(b), key) {
			t.Errorf("missing %s in %s", key, b)
		}
	}
}

type stubLBClient struct {
	lbpb.LeaderboardsClient
	boards []*lbpb.Board
	totals map[string]int64
}

func (s stubLBClient) ListBoards(context.Context, *lbpb.ListBoardsRequest, ...grpc.CallOption) (*lbpb.ListBoardsResponse, error) {
	return &lbpb.ListBoardsResponse{Boards: s.boards}, nil
}
func (s stubLBClient) Total(_ context.Context, r *lbpb.TotalRequest, _ ...grpc.CallOption) (*lbpb.TotalResponse, error) {
	return &lbpb.TotalResponse{Total: s.totals[r.GetRef().GetBoard()]}, nil
}

type stubTSClient struct {
	tspb.TitleStorageClient
}

func (stubTSClient) ListObjects(context.Context, *tspb.ListObjectsRequest, ...grpc.CallOption) (*tspb.ListObjectsResponse, error) {
	return &tspb.ListObjectsResponse{}, nil
}

func TestCoreAPICoursesSkipsZeroedLocalRows(t *testing.T) {
	db := openStubDB(t, func(q string, _ []driver.NamedValue) (stubQueryResult, error) {
		return stubQueryResult{
			cols: []string{"c", "ranked", "ghosts"},
			rows: [][]driver.Value{
				{int64(1), int64(5), int64(0)},
				{int64(2), int64(3), int64(2)},
			},
		}, nil
	})
	core := &coreranking.Store{
		Cfg: coreranking.Config{Title: "mario-kart-8", Network: "wiiu"},
		LB: stubLBClient{
			boards: []*lbpb.Board{{Id: "3"}},
			totals: map[string]int64{"3": 4},
		},
	}
	c := coreAPI{pgAPI: &pgAPI{db: db}, core: core}
	got, err := c.Courses(context.Background())
	if err != nil {
		t.Fatalf("Courses: %v", err)
	}
	want := []apiCourse{{Course: 2, Ranked: 0, Ghosts: 2}, {Course: 3, Ranked: 4, Ghosts: 0}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	// With both core and ds set and empty, zeroed local rows must not leak.
	cBoth := coreAPI{
		pgAPI: &pgAPI{db: db},
		core:  &coreranking.Store{Cfg: coreranking.Config{Title: "mario-kart-8", Network: "wiiu"}, LB: stubLBClient{}},
		ds:    &coredatastore.Store{Cfg: coredatastore.Config{Title: "mario-kart-8", Network: "wiiu"}, TS: stubTSClient{}},
	}
	gotBoth, err := cBoth.Courses(context.Background())
	if err != nil || len(gotBoth) != 0 {
		t.Fatalf("expected empty courses, got %+v err=%v", gotBoth, err)
	}
}

func TestCoreAPIObjectCourse(t *testing.T) {
	db := openStubDB(t, func(string, []driver.NamedValue) (stubQueryResult, error) {
		return stubQueryResult{cols: []string{"have"}, rows: [][]driver.Value{{false}}}, nil
	})
	c := coreAPI{
		pgAPI: &pgAPI{db: db},
		ds:    &coredatastore.Store{Cfg: coredatastore.Config{Title: "mario-kart-8", Network: "wiiu"}, TS: stubTSClient{}},
	}
	slot := uint16(2)
	items, err := c.apiObjects(context.Background(), []coredatastore.Item{
		{ID: 1, OwnerPID: 7, DataType: 12, Slot: &slot},
		{ID: 2, OwnerPID: 7, DataType: 12, Slot: nil},
	})
	if err != nil || len(items) != 2 {
		t.Fatalf("apiObjects: %+v err=%v", items, err)
	}
	if items[0].Course == nil || *items[0].Course != 12 {
		t.Fatalf("ghost missing course: %+v", items[0])
	}
	if items[1].Course != nil {
		t.Fatalf("highlight should not have course: %+v", items[1])
	}
}

func TestPGAPIObjectCourse(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	db := openStubDB(t, func(q string, _ []driver.NamedValue) (stubQueryResult, error) {
		switch {
		case strings.HasPrefix(q, "SELECT count(*)"):
			return stubQueryResult{cols: []string{"count"}, rows: [][]driver.Value{{int64(2)}}}, nil
		case strings.Contains(q, "to_regclass"):
			return stubQueryResult{cols: []string{"have"}, rows: [][]driver.Value{{false}}}, nil
		default:
			cols := []string{"data_id", "owner_pid", "name", "size", "data_type", "slot", "tags", "meta_len", "meta", "refer", "created", "updated", "thumb", "rtotal", "rcount", "yt"}
			return stubQueryResult{
				cols: cols,
				rows: [][]driver.Value{
					{int64(1), "7", "gh", int64(10), int64(8), int64(1), []byte("{}"), int64(0), []byte{}, int64(0), now, now, nil, nil, nil, nil},
					{int64(2), "7", "hl", int64(10), int64(8), nil, []byte("{}"), int64(0), []byte{}, int64(0), now, now, nil, nil, nil, nil},
					{int64(3), "7", "hl2", int64(10), int64(8), int64(noPersistenceSlot), []byte("{}"), int64(0), []byte{}, int64(0), now, now, nil, nil, nil, nil},
				},
			}, nil
		}
	})
	items, _, err := (&pgAPI{db: db}).Ghosts(context.Background(), 8, "", 10, 0)
	if err != nil || len(items) != 3 {
		t.Fatalf("Ghosts: %+v err=%v", items, err)
	}
	if items[0].Course == nil || *items[0].Course != 8 {
		t.Fatalf("ghost missing course: %+v", items[0])
	}
	if items[1].Course != nil || items[2].Course != nil {
		t.Fatalf("non-ghost should not have course: %+v %+v", items[1], items[2])
	}
}
