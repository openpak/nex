package mk8wiiu

// Read-only JSON API over what players of Mario Kart 8 have put on the server: Mario Kart TV
// highlights, time-trial ghosts, the per-course ranking and tournaments. It is what the public
// Mario Kart TV site (github.com/openpak/mktv) reads; nothing here writes.
//
// Shapes the game defines (and so are facts, not choices):
//   - rankings are the standard Ranking protocol, category = course, score ascending, time
//     trial scores in milliseconds (ranking_mk8d.py, NintendoClients, MIT);
//   - tournaments are SimpleSearchObject rows (matchmaking_mk8.proto, NintendoClients, MIT) and
//     their leaderboards are the competition methods, higher score first.
//
// Shapes this server infers (no real upload has been seen yet, see the title README):
//   - a ghost is a DataStore object with a persistence slot (ghosts/<pid>/<slot>) whose
//     data_type is the course;
//   - a Mario Kart TV highlight is a public, completed object with no persistence slot that does
//     not refer to another object; MK8_MKTV_DATA_TYPE narrows that to one data_type once known;
//   - a thumbnail is an object whose refer_data_id is the highlight.
// The raw data_type, tags and meta size are in every object so the site can be corrected
// without a server change.

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/PretendoNetwork/nex-go/v2/types"
	"github.com/lib/pq"
	"github.com/minio/minio-go/v7"

	nexhost "github.com/openpak/nex"
	"github.com/openpak/nex/internal/coredatastore"
	"github.com/openpak/nex/internal/coreid"
)

const (
	apiDefaultLimit = 20
	apiMaxLimit     = 100
	// apiMaxBody caps a proxied object body. A ghost or a thumbnail is far below this.
	apiMaxBody = 8 << 20
)

// apiObject is a DataStore object as the API shows it. IDs that can exceed 2^53 are strings.
type apiObject struct {
	ID        uint64    `json:"id"`
	Owner     string    `json:"owner"`
	OwnerName string    `json:"owner_name,omitempty"`
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	DataType  int       `json:"data_type"`
	Slot      *int      `json:"slot,omitempty"`
	Tags      []string  `json:"tags"`
	MetaSize  int       `json:"meta_size"`
	MetaHex   string    `json:"meta_hex,omitempty"`
	ReferID   uint64    `json:"refer_data_id,omitempty"`
	Thumbnail *uint64   `json:"thumbnail,omitempty"`
	Rating    *apiRated `json:"rating,omitempty"`
	// YouTubeID is the video a highlight was uploaded to; filled in by the upload feature,
	// empty (and omitted) until then. The site embeds it only when present.
	YouTubeID string `json:"youtube_id,omitempty"`
	// Course is set for ghosts (objects with a persistence slot) from data_type.
	Course  *int      `json:"course,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

type apiRated struct {
	Total int64 `json:"total"`
	Count int64 `json:"count"`
}

type apiRank struct {
	Rank    int       `json:"rank"`
	Player  string    `json:"player"`
	Score   int64     `json:"score"`
	TimeMS  int64     `json:"time_ms"`
	Time    string    `json:"time"`
	Updated time.Time `json:"updated"`
}

// apiPlayerRank is one player's standing on one course.
type apiPlayerRank struct {
	Course int    `json:"course"`
	Rank   int    `json:"rank"`
	Of     int    `json:"of"`
	TimeMS int64  `json:"time_ms"`
	Time   string `json:"time"`
}

type apiCourse struct {
	Course int `json:"course"`
	Ranked int `json:"ranked"`
	Ghosts int `json:"ghosts"`
}

type apiTournament struct {
	ID            uint32     `json:"id"`
	Owner         string     `json:"owner"`
	OwnerName     string     `json:"owner_name,omitempty"`
	Name          string     `json:"name"`
	Description   string     `json:"description"`
	Code          string     `json:"community_code"`
	Official      bool       `json:"official,omitempty"`
	RepeatType    uint32     `json:"repeat_type,omitempty"`
	GamesetNum    uint32     `json:"gameset_num,omitempty"`
	IconType      uint8      `json:"icon_type,omitempty"`
	BattleTime    uint32     `json:"battle_time,omitempty"`
	RedTeam       string     `json:"red_team,omitempty"`
	BlueTeam      string     `json:"blue_team,omitempty"`
	StartDaytime  uint32     `json:"start_daytime,omitempty"`
	StartTime     uint32     `json:"start_time,omitempty"`
	EndDaytime    uint32     `json:"end_daytime,omitempty"`
	EndTime       uint32     `json:"end_time,omitempty"`
	Attributes    []int64    `json:"attributes"`
	TeamScores    []int64    `json:"team_scores,omitempty"`
	Start         *time.Time `json:"start,omitempty"`
	End           *time.Time `json:"end,omitempty"`
	Participants  int64      `json:"participants"`
	Season        int64      `json:"season"`
	CurrentSeason int64      `json:"current_season,omitempty"`
	TotalScores   int        `json:"total_scores,omitempty"`
	Created       time.Time  `json:"created"`
	Scores        []apiScore `json:"scores,omitempty"`
	MyScore       *apiScore  `json:"my_score,omitempty"`
}

type officialTournamentsStore interface {
	OfficialTournaments(ctx context.Context, limit, offset int) ([]apiTournament, int, error)
}

type tournamentAdminStore interface {
	UpsertOfficialCup(ctx context.Context, req OfficialCupRequest) (apiTournament, error)
	DeleteOfficialCup(ctx context.Context, id uint32) (bool, error)
	OfficialCupParticipants(ctx context.Context, id uint32, season int64) (CupParticipantsResponse, error)
}

type apiScore struct {
	Rank    int       `json:"rank"`
	Player  string    `json:"player"`
	Name    string    `json:"name,omitempty"`
	Score   int64     `json:"score"`
	Team    int       `json:"team"`
	Updated time.Time `json:"updated"`
}

type apiPlayerTournament struct {
	ID       uint32    `json:"id"`
	Name     string    `json:"name"`
	Official bool      `json:"official,omitempty"`
	Season   int64     `json:"season"`
	Rank     int       `json:"rank"`
	Score    int64     `json:"score"`
	Team     int       `json:"team,omitempty"`
	Updated  time.Time `json:"updated"`
}

type apiPage[T any] struct {
	Total  int `json:"total"`
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
	Items  []T `json:"items"`
}

var errAPINotFound = errors.New("not found")

// apiStore is the data the handlers need. The Postgres implementation is pgAPI.
type apiStore interface {
	Highlights(ctx context.Context, owner string, limit, offset int) ([]apiObject, int, error)
	Object(ctx context.Context, id uint64) (apiObject, error)
	Ghosts(ctx context.Context, course int, owner string, limit, offset int) ([]apiObject, int, error)
	Rankings(ctx context.Context, course, limit, offset int) ([]apiRank, int, error)
	Courses(ctx context.Context) ([]apiCourse, error)
	PlayerRankings(ctx context.Context, pid string) ([]apiPlayerRank, error)
	PlayerTournaments(ctx context.Context, pid string, limit, offset int) ([]apiPlayerTournament, int, error)
	Tournaments(ctx context.Context, limit, offset int) ([]apiTournament, int, error)
	Tournament(ctx context.Context, id uint32, season int64, limit, offset int, player string) (apiTournament, error)
}

// apiBodies opens an object body; nil when the title has no S3 store configured.
type apiBodies func(ctx context.Context, id uint64) (io.ReadCloser, error)

type apiServer struct {
	store       apiStore
	bodies      apiBodies
	names       NameResolver
	nameTimeout time.Duration // optional override for display-name batch timeout (defaults to 1.5s)
	mux         *http.ServeMux
}

func newAPI(store apiStore, bodies apiBodies) http.Handler {
	return newAPIWithNames(store, bodies, nil)
}

func newAPIWithNames(store apiStore, bodies apiBodies, names NameResolver) *apiServer {
	a := &apiServer{store: store, bodies: bodies, names: names, mux: http.NewServeMux()}
	a.mux.HandleFunc("GET /api/v1/mktv", a.highlights)
	a.mux.HandleFunc("GET /api/v1/objects/{id}", a.object)
	a.mux.HandleFunc("GET /api/v1/objects/{id}/body", a.body)
	a.mux.HandleFunc("GET /api/v1/courses", a.courses)
	a.mux.HandleFunc("GET /api/v1/courses/{course}/ghosts", a.ghosts)
	a.mux.HandleFunc("GET /api/v1/courses/{course}/rankings", a.rankings)
	a.mux.HandleFunc("GET /api/v1/players/{pid}/rankings", a.playerRankings)
	a.mux.HandleFunc("GET /api/v1/players/{pid}/tournaments", a.playerTournaments)
	a.mux.HandleFunc("GET /api/v1/tournaments", a.tournaments)
	a.mux.HandleFunc("GET /api/v1/tournaments/{id}", a.tournament)
	a.mux.HandleFunc("POST /internal/v1/tournaments/validate", mk8TournamentAdminAuth(a.adminValidateTournament))
	a.mux.HandleFunc("PUT /internal/v1/tournaments", mk8TournamentAdminAuth(a.adminUpsertTournament))
	a.mux.HandleFunc("DELETE /internal/v1/tournaments/{id}", mk8TournamentAdminAuth(a.adminDeleteTournament))
	a.mux.HandleFunc("GET /internal/v1/tournaments/{id}/participants", mk8TournamentAdminAuth(a.adminTournamentParticipants))
	return a
}

// ServeHTTP writes one log line per request: method, route pattern (never the path or query,
// which carry PIDs), status and duration.
func (a *apiServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	start := time.Now()
	rec := &statusWriter{ResponseWriter: w, status: http.StatusOK}
	a.mux.ServeHTTP(rec, r)
	route := r.Pattern
	if route == "" {
		route = "(no route)"
	}
	log.Printf("[mario-kart-8] api %s %q %d %dms", r.Method, route, rec.status, time.Since(start).Milliseconds())
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=15")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errAPINotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	default:
		log.Printf("[mario-kart-8] api: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "store unavailable"})
	}
}

func badRequest(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
}

// paging reads limit and offset; ok is false after it has already answered 400.
func paging(w http.ResponseWriter, r *http.Request) (limit, offset int, ok bool) {
	return pagingWithDefault(w, r, apiDefaultLimit)
}

func pagingWithDefault(w http.ResponseWriter, r *http.Request, defaultLimit int) (limit, offset int, ok bool) {
	limit, offset = defaultLimit, 0
	for name, dst := range map[string]*int{"limit": &limit, "offset": &offset} {
		if v := r.URL.Query().Get(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				badRequest(w, name+" must be a non-negative integer")
				return 0, 0, false
			}
			*dst = n
		}
	}
	if limit == 0 {
		limit = defaultLimit
	}
	if limit > apiMaxLimit {
		limit = apiMaxLimit
	}
	return limit, offset, true
}

func pathUint(w http.ResponseWriter, r *http.Request, name string, bits int) (uint64, bool) {
	n, err := strconv.ParseUint(r.PathValue(name), 10, bits)
	if err != nil {
		badRequest(w, name+" must be a number")
		return 0, false
	}
	return n, true
}

// ownerParam reads ?owner= (a PID, digits only); empty means everyone. ok is false after a 400.
func ownerParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	o := r.URL.Query().Get("owner")
	if o == "" {
		return "", true
	}
	if len(o) > 20 || strings.Trim(o, "0123456789") != "" {
		badRequest(w, "owner must be a PID")
		return "", false
	}
	return o, true
}

func (a *apiServer) playerRankings(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("pid")
	if pid == "" || len(pid) > 20 || strings.Trim(pid, "0123456789") != "" {
		badRequest(w, "pid must be a number")
		return
	}
	items, err := a.store.PlayerRankings(r.Context(), pid)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if items == nil {
		items = []apiPlayerRank{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *apiServer) playerTournaments(w http.ResponseWriter, r *http.Request) {
	pidNum, ok := pathUint(w, r, "pid", 64)
	if !ok {
		return
	}
	limit, offset, ok := pagingWithDefault(w, r, 50)
	if !ok {
		return
	}
	items, total, err := a.store.PlayerTournaments(r.Context(), strconv.FormatUint(pidNum, 10), limit, offset)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page(items, total, offset, limit))
}

func page[T any](items []T, total, offset, limit int) apiPage[T] {
	if items == nil {
		items = []T{}
	}
	return apiPage[T]{Total: total, Offset: offset, Limit: limit, Items: items}
}

func (a *apiServer) highlights(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := paging(w, r)
	if !ok {
		return
	}
	owner, ok := ownerParam(w, r)
	if !ok {
		return
	}
	items, total, err := a.store.Highlights(r.Context(), owner, limit, offset)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	a.fillObjectOwnerNames(r.Context(), items)
	writeJSON(w, http.StatusOK, page(items, total, offset, limit))
}

func (a *apiServer) object(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUint(w, r, "id", 64)
	if !ok {
		return
	}
	o, err := a.store.Object(r.Context(), id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	objs := []apiObject{o}
	a.fillObjectOwnerNames(r.Context(), objs)
	writeJSON(w, http.StatusOK, objs[0])
}

// body streams an object's bytes from S3. Only objects the store lists (completed, not deleted,
// public) are served, and the type is sniffed so a thumbnail is an image and nothing else is
// ever rendered by a browser.
func (a *apiServer) body(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUint(w, r, "id", 64)
	if !ok {
		return
	}
	if a.bodies == nil {
		writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "this server stores no object bodies"})
		return
	}
	if _, err := a.store.Object(r.Context(), id); err != nil {
		writeAPIError(w, err)
		return
	}
	rc, err := a.bodies(r.Context(), id)
	if err != nil {
		if minio.ToErrorResponse(err).Code == "NoSuchKey" || errors.Is(err, coredatastore.ErrNoBody) {
			writeAPIError(w, errAPINotFound)
			return
		}
		writeAPIError(w, err)
		return
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, apiMaxBody))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	ct := http.DetectContentType(data)
	if !strings.HasPrefix(ct, "image/png") && !strings.HasPrefix(ct, "image/jpeg") {
		ct = "application/octet-stream"
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func (a *apiServer) courses(w http.ResponseWriter, r *http.Request) {
	items, err := a.store.Courses(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if items == nil {
		items = []apiCourse{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *apiServer) ghosts(w http.ResponseWriter, r *http.Request) {
	course, ok := pathUint(w, r, "course", 31)
	if !ok {
		return
	}
	limit, offset, ok := paging(w, r)
	if !ok {
		return
	}
	owner, ok := ownerParam(w, r)
	if !ok {
		return
	}
	items, total, err := a.store.Ghosts(r.Context(), int(course), owner, limit, offset)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	a.fillObjectOwnerNames(r.Context(), items)
	writeJSON(w, http.StatusOK, page(items, total, offset, limit))
}

func (a *apiServer) rankings(w http.ResponseWriter, r *http.Request) {
	course, ok := pathUint(w, r, "course", 31)
	if !ok {
		return
	}
	limit, offset, ok := paging(w, r)
	if !ok {
		return
	}
	items, total, err := a.store.Rankings(r.Context(), int(course), limit, offset)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page(items, total, offset, limit))
}

func (a *apiServer) tournaments(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := paging(w, r)
	if !ok {
		return
	}
	officialOnly := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("official")), "true")
	var (
		items []apiTournament
		total int
		err   error
	)
	if officialOnly {
		if os, ok := a.store.(officialTournamentsStore); ok {
			items, total, err = os.OfficialTournaments(r.Context(), limit, offset)
		} else {
			items, total, err = a.store.Tournaments(r.Context(), limit, offset)
			var filtered []apiTournament
			for _, it := range items {
				if it.Official {
					filtered = append(filtered, it)
				}
			}
			items, total = filtered, len(filtered)
		}
	} else {
		items, total, err = a.store.Tournaments(r.Context(), limit, offset)
	}
	if err != nil {
		writeAPIError(w, err)
		return
	}
	a.fillTournamentOwnerNames(r.Context(), items)
	writeJSON(w, http.StatusOK, page(items, total, offset, limit))
}

// tournament is one tournament with a page of one season's leaderboard (the current season
// unless ?season= says otherwise) and an optional ?player= standing.
func (a *apiServer) tournament(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUint(w, r, "id", 32)
	if !ok {
		return
	}
	var season int64
	if v := r.URL.Query().Get("season"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			badRequest(w, "season must be a positive integer")
			return
		}
		season = n
	}
	limit, offset, ok := pagingWithDefault(w, r, apiMaxLimit)
	if !ok {
		return
	}
	var player string
	if v := r.URL.Query().Get("player"); v != "" {
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			badRequest(w, "player must be a PID")
			return
		}
		player = strconv.FormatUint(n, 10)
	}
	t, err := a.store.Tournament(r.Context(), uint32(id), season, limit, offset, player)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	a.fillTournamentNames(r.Context(), &t)
	writeJSON(w, http.StatusOK, t)
}

// formatTime renders a time-trial score (milliseconds) the way the game shows it: m'ss"mmm.
func formatTime(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	return fmt.Sprintf("%d:%02d.%03d", ms/60000, ms/1000%60, ms%1000)
}

// --- Postgres ---

type pgAPI struct {
	db *sql.DB
	// mktvType, when >= 0, restricts highlights to one data_type.
	mktvType int
	names    NameResolver
}

const apiObjectColumnsBase = `o.data_id, o.owner_pid, o.name, o.size, o.data_type, o.persistence_slot, o.tags,
	octet_length(o.meta_binary), o.meta_binary, o.refer_data_id, o.created, o.updated,
	(SELECT t.data_id FROM mk8.datastore_objects t WHERE t.refer_data_id = o.data_id AND t.uploaded AND NOT t.deleted
		ORDER BY t.data_id LIMIT 1),
	r.total, r.count, `

// columns is the select list; the YouTube id comes from mk8.mktv_videos (written by the upload
// worker, youtube.go) when that table exists, and is NULL on a server that never enabled it.
func (p *pgAPI) columns(ctx context.Context) string {
	var have bool
	if err := p.db.QueryRowContext(ctx, `SELECT to_regclass('mk8.mktv_videos') IS NOT NULL`).Scan(&have); err == nil && have {
		return apiObjectColumnsBase + `(SELECT v.youtube_id FROM mk8.mktv_videos v WHERE v.data_id = o.data_id AND v.status = 'uploaded')`
	}
	return apiObjectColumnsBase + `NULL::text`
}

const apiObjectFrom = ` FROM mk8.datastore_objects o LEFT JOIN mk8.datastore_ratings r ON r.data_id = o.data_id AND r.slot = 0 `

// visible is the filter every object read shares: finished, not deleted, public.
const apiVisible = `o.uploaded AND NOT o.deleted AND o.permission = 0`

func scanAPIObject(row interface{ Scan(...any) error }) (apiObject, error) {
	var o apiObject
	var slot sql.NullInt64
	var tags pq.StringArray
	var meta []byte
	var thumb sql.NullInt64
	var rtotal, rcount sql.NullInt64
	var id, refer int64
	var owner string
	var yt sql.NullString
	if err := row.Scan(&id, &owner, &o.Name, &o.Size, &o.DataType, &slot, &tags, &o.MetaSize, &meta,
		&refer, &o.Created, &o.Updated, &thumb, &rtotal, &rcount, &yt); err != nil {
		return o, err
	}
	o.ID, o.Owner, o.ReferID = uint64(id), owner, uint64(refer)
	o.YouTubeID = yt.String
	o.Tags = []string(tags)
	if o.Tags == nil {
		o.Tags = []string{}
	}
	if slot.Valid && slot.Int64 != noPersistenceSlot {
		s := int(slot.Int64)
		o.Slot = &s
		c := o.DataType
		o.Course = &c
	}
	if thumb.Valid {
		t := uint64(thumb.Int64)
		o.Thumbnail = &t
	}
	if rcount.Valid {
		o.Rating = &apiRated{Total: rtotal.Int64, Count: rcount.Int64}
	}
	if len(meta) > 0 && len(meta) <= 256 {
		o.MetaHex = hex.EncodeToString(meta)
	}
	return o, nil
}

func (p *pgAPI) objects(ctx context.Context, where string, args []any, order string, limit, offset int) ([]apiObject, int, error) {
	var total int
	if err := p.db.QueryRowContext(ctx, `SELECT count(*)`+apiObjectFrom+`WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := p.db.QueryContext(ctx, `SELECT `+p.columns(ctx)+apiObjectFrom+`WHERE `+where+
		` ORDER BY `+order+fmt.Sprintf(` LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []apiObject
	for rows.Next() {
		o, err := scanAPIObject(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, o)
	}
	return out, total, rows.Err()
}

func (p *pgAPI) Highlights(ctx context.Context, owner string, limit, offset int) ([]apiObject, int, error) {
	where := apiVisible + ` AND (o.persistence_slot IS NULL OR o.persistence_slot = ` + strconv.Itoa(noPersistenceSlot) + `) AND o.refer_data_id = 0`
	var args []any
	if p.mktvType >= 0 {
		args = append(args, p.mktvType)
		where += fmt.Sprintf(` AND o.data_type = $%d`, len(args))
	}
	if owner != "" {
		args = append(args, owner)
		where += fmt.Sprintf(` AND o.owner_pid = $%d::numeric`, len(args))
	}
	return p.objects(ctx, where, args, `o.created DESC, o.data_id DESC`, limit, offset)
}

func (p *pgAPI) Object(ctx context.Context, id uint64) (apiObject, error) {
	o, err := scanAPIObject(p.db.QueryRowContext(ctx, `SELECT `+p.columns(ctx)+apiObjectFrom+
		`WHERE `+apiVisible+` AND o.data_id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return o, errAPINotFound
	}
	return o, err
}

func (p *pgAPI) Ghosts(ctx context.Context, course int, owner string, limit, offset int) ([]apiObject, int, error) {
	where := apiVisible + ` AND o.persistence_slot IS NOT NULL AND o.persistence_slot <> ` + strconv.Itoa(noPersistenceSlot) + ` AND o.data_type = $1`
	args := []any{course}
	if owner != "" {
		args = append(args, owner)
		where += ` AND o.owner_pid = $2::numeric`
	}
	return p.objects(ctx, where, args, `o.updated DESC, o.data_id DESC`, limit, offset)
}

func (p *pgAPI) PlayerRankings(ctx context.Context, pid string) ([]apiPlayerRank, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT s.category, s.score,
			(SELECT count(*) FROM mk8.ranking_scores x WHERE x.category = s.category AND x.score < s.score) + 1,
			(SELECT count(*) FROM mk8.ranking_scores x WHERE x.category = s.category)
		FROM mk8.ranking_scores s WHERE s.pid = $1::numeric ORDER BY s.category`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []apiPlayerRank
	for rows.Next() {
		var r apiPlayerRank
		if err := rows.Scan(&r.Course, &r.TimeMS, &r.Rank, &r.Of); err != nil {
			return nil, err
		}
		r.Time = formatTime(r.TimeMS)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (p *pgAPI) Rankings(ctx context.Context, course, limit, offset int) ([]apiRank, int, error) {
	var total int
	if err := p.db.QueryRowContext(ctx, `SELECT count(*) FROM mk8.ranking_scores WHERE category = $1`, course).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := p.db.QueryContext(ctx, `SELECT pid, score, updated_at FROM mk8.ranking_scores WHERE category = $1
		ORDER BY score ASC, updated_at ASC LIMIT $2 OFFSET $3`, course, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []apiRank
	for rows.Next() {
		var r apiRank
		if err := rows.Scan(&r.Player, &r.Score, &r.Updated); err != nil {
			return nil, 0, err
		}
		r.Rank = offset + len(out) + 1
		r.TimeMS, r.Time = r.Score, formatTime(r.Score)
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func (p *pgAPI) Courses(ctx context.Context) ([]apiCourse, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT c, sum(ranked)::int, sum(ghosts)::int FROM (
		SELECT category AS c, count(*) AS ranked, 0 AS ghosts FROM mk8.ranking_scores GROUP BY category
		UNION ALL
		SELECT o.data_type::bigint, 0, count(*) FROM mk8.datastore_objects o
			WHERE `+apiVisible+` AND o.persistence_slot IS NOT NULL AND o.persistence_slot <> `+strconv.Itoa(noPersistenceSlot)+`
			GROUP BY o.data_type
	) x GROUP BY c ORDER BY c`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []apiCourse
	for rows.Next() {
		var c apiCourse
		if err := rows.Scan(&c.Course, &c.Ranked, &c.Ghosts); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// nexTime turns a NEX packed DateTime column into a time; zero means "not set".
func nexTime(packed string) *time.Time {
	var v uint64
	if _, err := fmt.Sscan(packed, &v); err != nil || v == 0 {
		return nil
	}
	t := types.DateTime(v).Standard()
	if t.Year() < 2000 || t.Year() > 2100 {
		return nil
	}
	return &t
}

const apiTournamentColumns = `id, owner_pid, name, description, community_code, attributes, metadata,
	start_daytime, end_daytime, start_time, end_time, start_datetime, end_datetime,
	official, total_participants, season_id, created`

func scanAPITournament(row interface{ Scan(...any) error }) (apiTournament, error) {
	var t apiTournament
	var id, sd, ed, st, et int64
	var attrs pq.Int64Array
	var meta []byte
	var start, end string
	if err := row.Scan(&id, &t.Owner, &t.Name, &t.Description, &t.Code, &attrs, &meta,
		&sd, &ed, &st, &et, &start, &end,
		&t.Official, &t.Participants, &t.Season, &t.Created); err != nil {
		return t, err
	}
	t.ID = uint32(id)
	t.StartDaytime, t.EndDaytime = uint32(sd), uint32(ed)
	t.StartTime, t.EndTime = uint32(st), uint32(et)
	t.Attributes = []int64(attrs)
	if t.Attributes == nil {
		t.Attributes = []int64{}
	}
	if len(meta) >= 3 {
		if m, err := parseTournamentMetadata(meta); err == nil {
			t.RepeatType = m.RepeatType
			t.GamesetNum = m.GamesetNum
			t.IconType = m.IconType
			t.BattleTime = m.BattleTime
			t.RedTeam = m.RedTeam
			t.BlueTeam = m.BlueTeam
			if t.Name == "" {
				t.Name = m.Name
			}
			if t.Description == "" {
				t.Description = m.Description
			}
		}
	}
	t.Start, t.End = nexTime(start), nexTime(end)
	return t, nil
}

func (p *pgAPI) loadTeamScores(ctx context.Context, t *apiTournament, season int64) {
	hasTeamAttr := len(t.Attributes) > 4 && t.Attributes[4] == 2
	if !hasTeamAttr && t.RedTeam == "" && t.BlueTeam == "" {
		return
	}
	rows, err := p.db.QueryContext(ctx, `SELECT team_id, coalesce(sum(score),0), count(*)
		FROM mk8.tournament_scores WHERE tournament_id = $1 AND season_id = $2 GROUP BY team_id`, int64(t.ID), season)
	if err != nil {
		return
	}
	defer rows.Close()
	ts := []int64{0, 0, 0, 0}
	for rows.Next() {
		var team int
		var sum, n int64
		if rows.Scan(&team, &sum, &n) == nil && (team == 0 || team == 1) {
			ts[team] = adjustedTeamScore(sum, n)
			ts[2+team] = n
		}
	}
	t.TeamScores = ts
}

func (p *pgAPI) tournamentsFiltered(ctx context.Context, officialOnly bool, limit, offset int) ([]apiTournament, int, error) {
	where := ""
	if officialOnly {
		where = " WHERE official"
	}
	var total int
	if err := p.db.QueryRowContext(ctx, `SELECT count(*) FROM mk8.tournaments`+where).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := p.db.QueryContext(ctx, `SELECT `+apiTournamentColumns+` FROM mk8.tournaments`+where+`
		ORDER BY official DESC, created DESC, id DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []apiTournament
	for rows.Next() {
		t, err := scanAPITournament(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	rows.Close()
	for i := range out {
		p.loadTeamScores(ctx, &out[i], out[i].Season)
	}
	return out, total, nil
}

func (p *pgAPI) Tournaments(ctx context.Context, limit, offset int) ([]apiTournament, int, error) {
	return p.tournamentsFiltered(ctx, false, limit, offset)
}

func (p *pgAPI) OfficialTournaments(ctx context.Context, limit, offset int) ([]apiTournament, int, error) {
	return p.tournamentsFiltered(ctx, true, limit, offset)
}

func (p *pgAPI) PlayerTournaments(ctx context.Context, pid string, limit, offset int) ([]apiPlayerTournament, int, error) {
	var total int
	if err := p.db.QueryRowContext(ctx, `SELECT count(*) FROM mk8.tournament_scores WHERE pid = $1::numeric`, pid).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := p.db.QueryContext(ctx, `SELECT t.id, t.name, t.official, s.season_id,
			1 + (SELECT count(*) FROM mk8.tournament_scores x
				WHERE x.tournament_id = s.tournament_id AND x.season_id = s.season_id
				AND (x.score > s.score OR (x.score = s.score AND x.last_update < s.last_update))),
			s.score, s.team_id, s.last_update
		FROM mk8.tournament_scores s
		JOIN mk8.tournaments t ON t.id = s.tournament_id
		WHERE s.pid = $1::numeric
		ORDER BY s.last_update DESC, t.id DESC
		LIMIT $2 OFFSET $3`, pid, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []apiPlayerTournament
	for rows.Next() {
		var it apiPlayerTournament
		var id int64
		if err := rows.Scan(&id, &it.Name, &it.Official, &it.Season, &it.Rank, &it.Score, &it.Team, &it.Updated); err != nil {
			return nil, 0, err
		}
		it.ID = uint32(id)
		it.Score = adjustedTeamScore(it.Score, 1)
		out = append(out, it)
	}
	return out, total, rows.Err()
}

func (p *pgAPI) Tournament(ctx context.Context, id uint32, season int64, limit, offset int, player string) (apiTournament, error) {
	t, err := scanAPITournament(p.db.QueryRowContext(ctx, `SELECT `+apiTournamentColumns+` FROM mk8.tournaments WHERE id = $1`, int64(id)))
	if errors.Is(err, sql.ErrNoRows) {
		return t, errAPINotFound
	}
	if err != nil {
		return t, err
	}
	t.CurrentSeason = t.Season
	explicitSeason := season != 0
	if !explicitSeason {
		season = t.Season
	}
	var totalScores int
	if err := p.db.QueryRowContext(ctx, `SELECT count(*) FROM mk8.tournament_scores WHERE tournament_id = $1 AND season_id = $2`, int64(id), season).Scan(&totalScores); err != nil {
		return t, err
	}
	t.TotalScores = totalScores
	if explicitSeason {
		t.Participants = int64(totalScores)
	}
	p.loadTeamScores(ctx, &t, season)
	rows, err := p.db.QueryContext(ctx, `SELECT pid, score, team_id, last_update FROM mk8.tournament_scores
		WHERE tournament_id = $1 AND season_id = $2 ORDER BY score DESC, last_update ASC LIMIT $3 OFFSET $4`, int64(id), season, limit, offset)
	if err != nil {
		return t, err
	}
	defer rows.Close()
	for rows.Next() {
		var s apiScore
		if err := rows.Scan(&s.Player, &s.Score, &s.Team, &s.Updated); err != nil {
			return t, err
		}
		s.Score = adjustedTeamScore(s.Score, 1)
		s.Rank = offset + len(t.Scores) + 1
		t.Scores = append(t.Scores, s)
		if player != "" && s.Player == player {
			cp := s
			t.MyScore = &cp
		}
	}
	if err := rows.Err(); err != nil {
		return t, err
	}
	rows.Close()
	if player != "" && t.MyScore == nil {
		var ms apiScore
		err := p.db.QueryRowContext(ctx, `SELECT s.pid, s.score, s.team_id, s.last_update,
			1 + (SELECT count(*) FROM mk8.tournament_scores x
				WHERE x.tournament_id = s.tournament_id AND x.season_id = s.season_id
				AND (x.score > s.score OR (x.score = s.score AND x.last_update < s.last_update)))
			FROM mk8.tournament_scores s
			WHERE s.tournament_id = $1 AND s.season_id = $2 AND s.pid = $3::numeric`, int64(id), season, player).
			Scan(&ms.Player, &ms.Score, &ms.Team, &ms.Updated, &ms.Rank)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return t, err
		}
		if err == nil {
			ms.Score = adjustedTeamScore(ms.Score, 1)
			t.MyScore = &ms
		}
	}
	t.Season = season
	return t, nil
}

// startAPI serves the read API on MK8_API_ADDR (unset = off). Object bodies come from the same
// S3 bucket as the DataStore when it is configured.
func (s *Server) startAPI() {
	addr := os.Getenv("MK8_API_ADDR")
	if addr == "" {
		return
	}
	mktv := -1
	if v := os.Getenv("MK8_MKTV_DATA_TYPE"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			log.Printf("[mario-kart-8] MK8_MKTV_DATA_TYPE %q ignored: want a non-negative integer", v)
		} else {
			mktv = n
		}
	}
	var bodies apiBodies
	if s.ds != nil {
		bodies = s.ds.PublicBody
	} else if client, bucket, err := s3Client(); err == nil && client != nil {
		bodies = func(ctx context.Context, id uint64) (io.ReadCloser, error) {
			return client.GetObject(ctx, bucket, fmt.Sprintf("mk8/objects/%d.bin", id), minio.GetObjectOptions{})
		}
	}
	var ids coreid.Resolver
	if s.core != nil && s.core.IDs != nil {
		ids = s.core.IDs
	} else if s.ds != nil && s.ds.IDs != nil {
		ids = s.ds.IDs
	}
	var names NameResolver
	if nc := nexhost.NewCoreNames(s.cfg, coreTitle.Network, ids); nc != nil {
		names = nc
	}
	pg := &pgAPI{db: s.db, mktvType: mktv, names: names}
	var store apiStore = pg
	if s.core != nil || s.ds != nil {
		store = coreAPI{pgAPI: pg, core: s.core, ds: s.ds, names: names}
	}
	srv := &http.Server{Addr: addr, Handler: newAPIWithNames(store, bodies, names), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		log.Printf("[mario-kart-8] read API on %s", addr)
		if err := srv.ListenAndServe(); err != nil {
			log.Printf("[mario-kart-8] read API stopped: %v", err)
		}
	}()
}
