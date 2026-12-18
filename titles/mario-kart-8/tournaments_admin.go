package mk8wiiu

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
)

// ErrBadCup marks invalid operator-supplied MK8 official Weekend Cup definitions.
var ErrBadCup = errors.New("invalid mk8 official cup definition")

// Official cup rune limits matching MK8D (switch-nex) and in-game display bounds.
const (
	maxOfficialCupNameRunes = 20
	maxOfficialCupTeamRunes = 12
)

// OfficialCupRequest describes an operator-managed official MK8 Weekend Cup.
type OfficialCupRequest struct {
	ID            *uint32    `json:"id,omitempty"`
	Name          string     `json:"name"`
	Description   string     `json:"description,omitempty"`
	CommunityCode string     `json:"community_code,omitempty"`
	CommunityID   uint32     `json:"community_id,omitempty"`
	Attributes    []uint32   `json:"attributes,omitempty"`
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
	Start         *time.Time `json:"start"`
	End           *time.Time `json:"end"`
}

// CupParticipant describes one player's score entry for Rewards grants.
type CupParticipant struct {
	Subject string    `json:"subject"`
	PID     string    `json:"pid"`
	Score   int64     `json:"score"`
	Team    int       `json:"team"`
	Updated time.Time `json:"updated"`
}

// CupParticipantsResponse is returned by GET /internal/v1/tournaments/{id}/participants.
type CupParticipantsResponse struct {
	Game         string           `json:"game"`
	Namespace    string           `json:"namespace"`
	EventID      uint32           `json:"event_id"`
	Season       int64            `json:"season"`
	Participants []CupParticipant `json:"participants"`
	Unlinked     int              `json:"unlinked"`
}

func defaultMK8Attributes() []uint32 {
	return []uint32{1, 3, 3, 1, 1, 1, 1, 1, 1, 3, 1, 3, 1, 1, 0, 0, 0, 0, 0, 0}
}

func deterministicCode12(id *uint32, name string) string {
	h := fnv.New32a()
	if id != nil && *id > 0 {
		_, _ = h.Write([]byte(fmt.Sprintf("mk8:%d", *id)))
	} else {
		_, _ = h.Write([]byte("mk8:" + name))
	}
	val := uint64(h.Sum32()) % 1_000_000_000
	return fmt.Sprintf("900%09d", val)
}

func (r *OfficialCupRequest) normalizeAndValidate() (simpleSearchObject, error) {
	r.Name = strings.TrimSpace(r.Name)
	r.Description = strings.TrimSpace(r.Description)
	r.CommunityCode = strings.TrimSpace(r.CommunityCode)
	r.RedTeam = strings.TrimSpace(r.RedTeam)
	r.BlueTeam = strings.TrimSpace(r.BlueTeam)

	if err := checkText("name", r.Name, 1, maxOfficialCupNameRunes); err != nil {
		return simpleSearchObject{}, fmt.Errorf("%w: %v", ErrBadCup, err)
	}
	if err := checkText("description", r.Description, 0, maxTournamentDescRunes); err != nil {
		return simpleSearchObject{}, fmt.Errorf("%w: %v", ErrBadCup, err)
	}
	if err := checkText("red_team", r.RedTeam, 0, maxOfficialCupTeamRunes); err != nil {
		return simpleSearchObject{}, fmt.Errorf("%w: %v", ErrBadCup, err)
	}
	if err := checkText("blue_team", r.BlueTeam, 0, maxOfficialCupTeamRunes); err != nil {
		return simpleSearchObject{}, fmt.Errorf("%w: %v", ErrBadCup, err)
	}
	if len(r.Attributes) == 0 {
		r.Attributes = defaultMK8Attributes()
	}
	if (r.RedTeam != "" || r.BlueTeam != "") && len(r.Attributes) > 4 && r.Attributes[4] == 1 {
		r.Attributes = append([]uint32(nil), r.Attributes...)
		r.Attributes[4] = 2
	}
	if r.CommunityCode == "" {
		r.CommunityCode = deterministicCode12(r.ID, r.Name)
	}
	if r.CommunityID == 0 {
		h := fnv.New32a()
		_, _ = h.Write([]byte(r.CommunityCode))
		r.CommunityID = h.Sum32() | 1
	}
	if r.Start == nil || r.End == nil || !r.End.After(*r.Start) {
		return simpleSearchObject{}, fmt.Errorf("%w: start and end are required with end after start", ErrBadCup)
	}

	if r.RepeatType == 0 {
		r.RepeatType = 3
	}
	if r.GamesetNum == 0 {
		r.GamesetNum = 5
	}
	if r.BattleTime == 0 {
		r.BattleTime = 2
	}
	if r.RepeatType == 3 {
		if r.EndDaytime == 0 {
			r.EndDaytime = 395616
		}
		if r.EndTime == 0 {
			r.EndTime = 4800
		}
	}

	metaBytes := encodeTournamentMetadata(tournamentMetadata{
		Revision:    0x6a,
		Name:        r.Name,
		Description: r.Description,
		RedTeam:     r.RedTeam,
		BlueTeam:    r.BlueTeam,
		IconType:    r.IconType,
		RepeatType:  r.RepeatType,
		GamesetNum:  r.GamesetNum,
		BattleTime:  r.BattleTime,
		Version:     0,
	})
	obj := simpleSearchObject{
		Owner:         1,
		Attributes:    append([]uint32(nil), r.Attributes...),
		Metadata:      metaBytes,
		CommunityID:   r.CommunityID,
		CommunityCode: r.CommunityCode,
		DateTime: dateTimeAttribute{
			StartDaytime:  r.StartDaytime,
			EndDaytime:    r.EndDaytime,
			StartTime:     r.StartTime,
			EndTime:       r.EndTime,
			StartDateTime: uint64(fromTime(r.Start.UTC())),
			EndDateTime:   uint64(fromTime(r.End.UTC())),
		},
	}
	if r.ID != nil {
		if *r.ID == 0 {
			return simpleSearchObject{}, fmt.Errorf("%w: id must be positive", ErrBadCup)
		}
		obj.ID = *r.ID
	}
	if nexErr := verifyTournament(obj); nexErr != nil {
		return simpleSearchObject{}, fmt.Errorf("%w: %v", ErrBadCup, nexErr)
	}
	if nexErr := verifyCommunity(obj); nexErr != nil {
		return simpleSearchObject{}, fmt.Errorf("%w: %v", ErrBadCup, nexErr)
	}
	parsed, err := parseTournamentMetadata(obj.Metadata)
	if err != nil || parsed.Name != r.Name {
		return simpleSearchObject{}, fmt.Errorf("%w: metadata round-trip failed", ErrBadCup)
	}
	return obj, nil
}

func (p *pgAPI) UpsertOfficialCup(ctx context.Context, req OfficialCupRequest) (apiTournament, error) {
	obj, err := req.normalizeAndValidate()
	if err != nil {
		return apiTournament{}, err
	}
	var outID int64
	if obj.ID != 0 {
		err = p.db.QueryRowContext(ctx, `
			INSERT INTO mk8.tournaments (
				id, owner_pid, attributes, metadata, community_id, community_code,
				start_daytime, end_daytime, start_time, end_time, start_datetime, end_datetime,
				name, description, official
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, true)
			ON CONFLICT (id) DO UPDATE SET
				attributes = EXCLUDED.attributes,
				metadata = EXCLUDED.metadata,
				start_daytime = EXCLUDED.start_daytime,
				end_daytime = EXCLUDED.end_daytime,
				start_time = EXCLUDED.start_time,
				end_time = EXCLUDED.end_time,
				start_datetime = EXCLUDED.start_datetime,
				end_datetime = EXCLUDED.end_datetime,
				name = EXCLUDED.name,
				description = EXCLUDED.description,
				official = true,
				updated = now()
			RETURNING id`,
			int64(obj.ID), fmt.Sprint(obj.Owner), int64s(obj.Attributes), obj.Metadata,
			int64(obj.CommunityID), obj.CommunityCode,
			int64(obj.DateTime.StartDaytime), int64(obj.DateTime.EndDaytime),
			int64(obj.DateTime.StartTime), int64(obj.DateTime.EndTime),
			fmt.Sprint(obj.DateTime.StartDateTime), fmt.Sprint(obj.DateTime.EndDateTime),
			req.Name, req.Description,
		).Scan(&outID)
	} else {
		err = p.db.QueryRowContext(ctx, `
			INSERT INTO mk8.tournaments (
				owner_pid, attributes, metadata, community_id, community_code,
				start_daytime, end_daytime, start_time, end_time, start_datetime, end_datetime,
				name, description, official
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, true)
			ON CONFLICT (community_code) DO UPDATE SET
				attributes = EXCLUDED.attributes,
				metadata = EXCLUDED.metadata,
				start_daytime = EXCLUDED.start_daytime,
				end_daytime = EXCLUDED.end_daytime,
				start_time = EXCLUDED.start_time,
				end_time = EXCLUDED.end_time,
				start_datetime = EXCLUDED.start_datetime,
				end_datetime = EXCLUDED.end_datetime,
				name = EXCLUDED.name,
				description = EXCLUDED.description,
				official = true,
				updated = now()
			RETURNING id`,
			fmt.Sprint(obj.Owner), int64s(obj.Attributes), obj.Metadata,
			int64(obj.CommunityID), obj.CommunityCode,
			int64(obj.DateTime.StartDaytime), int64(obj.DateTime.EndDaytime),
			int64(obj.DateTime.StartTime), int64(obj.DateTime.EndTime),
			fmt.Sprint(obj.DateTime.StartDateTime), fmt.Sprint(obj.DateTime.EndDateTime),
			req.Name, req.Description,
		).Scan(&outID)
	}
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok && pqErr.Code == "23505" {
			return apiTournament{}, fmt.Errorf("%w: duplicate community_code", ErrBadCup)
		}
		return apiTournament{}, err
	}
	return p.Tournament(ctx, uint32(outID), 0, apiMaxLimit, 0, "")
}

func (p *pgAPI) DeleteOfficialCup(ctx context.Context, id uint32) (bool, error) {
	res, err := p.db.ExecContext(ctx, `DELETE FROM mk8.tournaments WHERE id = $1 AND official`, int64(id))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (p *pgAPI) OfficialCupParticipants(ctx context.Context, id uint32, season int64) (CupParticipantsResponse, error) {
	var curSeason int64
	err := p.db.QueryRowContext(ctx, `SELECT season_id FROM mk8.tournaments WHERE id = $1`, int64(id)).Scan(&curSeason)
	if errors.Is(err, sql.ErrNoRows) {
		return CupParticipantsResponse{}, errAPINotFound
	}
	if err != nil {
		return CupParticipantsResponse{}, err
	}
	if season == 0 {
		season = curSeason
	}
	rows, err := p.db.QueryContext(ctx, `
		SELECT pid, score, team_id, last_update
		FROM mk8.tournament_scores
		WHERE tournament_id = $1 AND season_id = $2
		ORDER BY score DESC, last_update ASC`, int64(id), season)
	if err != nil {
		return CupParticipantsResponse{}, err
	}
	defer rows.Close()
	parts := []CupParticipant{}
	for rows.Next() {
		var cp CupParticipant
		if err := rows.Scan(&cp.PID, &cp.Score, &cp.Team, &cp.Updated); err != nil {
			return CupParticipantsResponse{}, err
		}
		cp.Subject = cp.PID
		parts = append(parts, cp)
	}
	return CupParticipantsResponse{
		Game:         "mk8",
		Namespace:    "wiiu",
		EventID:      id,
		Season:       season,
		Participants: parts,
	}, rows.Err()
}

func mk8TournamentAdminAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		want := strings.TrimSpace(os.Getenv("MK8_TOURNAMENT_ADMIN_KEY"))
		if want == "" {
			http.NotFound(w, r)
			return
		}
		got := strings.TrimSpace(r.Header.Get("X-Internal-Key"))
		wh := sha256.Sum256([]byte(want))
		gh := sha256.Sum256([]byte(got))
		if subtle.ConstantTimeCompare(wh[:], gh[:]) != 1 {
			writeNoStoreJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		h(w, r)
	}
}

func writeNoStoreJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (a *apiServer) adminValidateTournament(w http.ResponseWriter, r *http.Request) {
	var req OfficialCupRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeNoStoreJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json: " + err.Error()})
		return
	}
	if _, err := req.normalizeAndValidate(); err != nil {
		writeNoStoreJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeNoStoreJSON(w, http.StatusOK, map[string]any{"ok": true, "cup": req})
}

func (a *apiServer) adminUpsertTournament(w http.ResponseWriter, r *http.Request) {
	var req OfficialCupRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeNoStoreJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json: " + err.Error()})
		return
	}
	adm, ok := a.store.(tournamentAdminStore)
	if !ok {
		writeNoStoreJSON(w, http.StatusNotImplemented, map[string]string{"error": "admin write unsupported"})
		return
	}
	out, err := adm.UpsertOfficialCup(r.Context(), req)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrBadCup) {
			status = http.StatusBadRequest
		}
		writeNoStoreJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeNoStoreJSON(w, http.StatusOK, map[string]any{"ok": true, "tournament": out})
}

func (a *apiServer) adminDeleteTournament(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUint(w, r, "id", 32)
	if !ok {
		return
	}
	adm, ok := a.store.(tournamentAdminStore)
	if !ok {
		writeNoStoreJSON(w, http.StatusNotImplemented, map[string]string{"error": "admin delete unsupported"})
		return
	}
	deleted, err := adm.DeleteOfficialCup(r.Context(), uint32(id))
	if err != nil {
		writeNoStoreJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if !deleted {
		writeNoStoreJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	writeNoStoreJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (a *apiServer) adminTournamentParticipants(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUint(w, r, "id", 32)
	if !ok {
		return
	}
	var season int64
	if v := r.URL.Query().Get("season"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			writeNoStoreJSON(w, http.StatusBadRequest, map[string]string{"error": "season must be a positive integer"})
			return
		}
		season = n
	}
	adm, ok := a.store.(tournamentAdminStore)
	if !ok {
		writeNoStoreJSON(w, http.StatusNotImplemented, map[string]string{"error": "admin participants unsupported"})
		return
	}
	res, err := adm.OfficialCupParticipants(r.Context(), uint32(id), season)
	if err != nil {
		if errors.Is(err, errAPINotFound) {
			writeNoStoreJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
			return
		}
		writeNoStoreJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeNoStoreJSON(w, http.StatusOK, res)
}
