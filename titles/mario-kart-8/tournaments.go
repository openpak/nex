package mk8wiiu

import (
	"database/sql"
	"fmt"
	"log"
	"strings"
	"unicode"
	"unicode/utf8"

	nex "github.com/PretendoNetwork/nex-go/v2"
	common_globals "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
	mm_database "github.com/PretendoNetwork/nex-protocols-common-go/v2/matchmake-extension/database"
	mk8ext "github.com/PretendoNetwork/nex-protocols-go/v2/matchmake-extension/mario-kart-8"
	"github.com/lib/pq"
)

// mk8Extension answers Mario Kart 8's own MatchmakeExtension methods (tournaments) and leaves
// every standard method to the common implementation attached to the embedded protocol.
type mk8Extension struct {
	*mk8ext.Protocol
	s *Server
}

func (p *mk8Extension) HandlePacket(packet nex.PacketInterface) {
	m := packet.RMCMessage()
	if m.IsRequest && m.ProtocolID == mk8ext.ProtocolID {
		switch m.MethodID {
		case mk8ext.MethodCreateSimpleSearchObject:
			dispatch(packet, mk8ext.ProtocolID, p.s.createTournament)
			return
		case mk8ext.MethodUpdateSimpleSearchObject:
			dispatch(packet, mk8ext.ProtocolID, p.s.updateTournament)
			return
		case mk8ext.MethodDeleteSimpleSearchObject:
			dispatch(packet, mk8ext.ProtocolID, p.s.deleteTournament)
			return
		case mk8ext.MethodSearchSimpleSearchObject:
			dispatch(packet, mk8ext.ProtocolID, p.s.searchTournaments)
			return
		case mk8ext.MethodJoinMatchmakeSessionWithExtraParticipants:
			dispatch(packet, mk8ext.ProtocolID, p.s.joinWithExtraParticipants)
			return
		case mk8ext.MethodSearchSimpleSearchObjectByObjectIDs:
			dispatch(packet, mk8ext.ProtocolID, p.s.tournamentsByID)
			return
		}
	}
	p.Protocol.HandlePacket(packet)
}

// tournamentStore keeps tournaments (the game's "communities") and their scores in Postgres.
// Pretendo's server kept running totals in Redis; here they are sums over the scores table.
type tournamentStore struct{ db *sql.DB }

const tournamentSchema = `
CREATE SCHEMA IF NOT EXISTS mk8;
CREATE SEQUENCE IF NOT EXISTS mk8.tournament_id START 20000;
CREATE TABLE IF NOT EXISTS mk8.tournaments (
	id bigint PRIMARY KEY DEFAULT nextval('mk8.tournament_id'),
	owner_pid numeric(20) NOT NULL,
	attributes bigint[] NOT NULL,
	metadata bytea NOT NULL DEFAULT '',
	community_id bigint NOT NULL,
	community_code text NOT NULL UNIQUE,
	start_daytime bigint NOT NULL DEFAULT 0, end_daytime bigint NOT NULL DEFAULT 0,
	start_time bigint NOT NULL DEFAULT 0, end_time bigint NOT NULL DEFAULT 0,
	start_datetime numeric(20) NOT NULL DEFAULT 0, end_datetime numeric(20) NOT NULL DEFAULT 0,
	total_participants bigint NOT NULL DEFAULT 0,
	season_id bigint NOT NULL DEFAULT 1,
	name text NOT NULL DEFAULT '', description text NOT NULL DEFAULT '',
	official boolean NOT NULL DEFAULT false,
	created timestamptz NOT NULL DEFAULT now(), updated timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE mk8.tournaments ADD COLUMN IF NOT EXISTS official boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS mk8.tournament_scores (
	tournament_id bigint NOT NULL REFERENCES mk8.tournaments(id) ON DELETE CASCADE,
	season_id bigint NOT NULL,
	pid numeric(20) NOT NULL,
	score bigint NOT NULL,
	team_id int NOT NULL,
	team_score bigint NOT NULL DEFAULT 0,
	metadata bytea NOT NULL DEFAULT '',
	last_update timestamptz NOT NULL DEFAULT now(),
	PRIMARY KEY (tournament_id, season_id, pid)
);
`

func newTournamentStore(db *sql.DB) (*tournamentStore, error) {
	if _, err := db.Exec(tournamentSchema); err != nil {
		return nil, fmt.Errorf("tournament schema: %w", err)
	}
	return &tournamentStore{db: db}, nil
}

// Limits on what a client may store. The game's own editor stays well inside them.
const (
	maxTournamentMetadata   = 4096
	maxTournamentNameRunes  = 64
	maxTournamentDescRunes  = 512
	maxTournamentsPerOwner  = 50
	tournamentAttributeSize = 20
)

// verifyTournament is the game's own validity envelope for a tournament: 20 attributes, the
// enumerated ones within their sets, parseable bounded metadata with a non-empty name, a
// 12-digit community code and a start that is not after the end.
func verifyTournament(o simpleSearchObject) *nex.Error {
	a := o.Attributes
	if len(a) != tournamentAttributeSize {
		return invalid("tournament needs 20 attributes, got %d", len(a))
	}
	in := func(v uint32, allowed ...uint32) bool {
		for _, x := range allowed {
			if v == x {
				return true
			}
		}
		return false
	}
	switch {
	case !in(a[0], 1, 2), a[2] > 5, a[3] == 0 || a[3] > 8, !in(a[4], 1, 2), !in(a[5], 1, 2, 3),
		!in(a[6], 1, 2), !in(a[7], 1, 2), a[8] == 0 || a[8] > 9, a[9] > 4, !in(a[10], 1, 2),
		!in(a[11], 1, 2, 3, 4), !in(a[12], 1, 2), !in(a[13], 1, 2):
		return invalid("tournament attribute out of range")
	}
	if len(o.Metadata) > maxTournamentMetadata {
		return invalid("tournament metadata too large")
	}
	meta, err := parseTournamentMetadata(o.Metadata)
	if err != nil {
		return invalid("%v", err)
	}
	if err := checkText("name", meta.Name, 1, maxTournamentNameRunes); err != nil {
		return invalid("%v", err)
	}
	if err := checkText("description", meta.Description, 0, maxTournamentDescRunes); err != nil {
		return invalid("%v", err)
	}
	d := o.DateTime
	if d.EndDateTime != 0 && d.StartDateTime > d.EndDateTime {
		return invalid("tournament starts after it ends")
	}
	return nil
}

// checkText bounds a user-visible string by length and refuses control characters, which
// would otherwise reach the website and other players' consoles.
func checkText(what, s string, min, max int) error {
	n := utf8.RuneCountInString(s)
	if n < min || n > max {
		return fmt.Errorf("tournament %s must be %d-%d characters", what, min, max)
	}
	for _, r := range s {
		if r == utf8.RuneError || (unicode.IsControl(r) && r != '\n') {
			return fmt.Errorf("tournament %s has an invalid character", what)
		}
	}
	return nil
}

func verifyCommunity(o simpleSearchObject) *nex.Error {
	if len(o.CommunityCode) != 12 || o.CommunityID == 0 || strings.Trim(o.CommunityCode, "0123456789") != "" {
		return invalid("community code must be 12 digits")
	}
	return nil
}

const tournamentColumns = `id, owner_pid, attributes, metadata, community_id, community_code,
	start_daytime, end_daytime, start_time, end_time, start_datetime, end_datetime`

func scanTournament(row interface{ Scan(...any) error }) (simpleSearchObject, error) {
	var o simpleSearchObject
	var attrs pq.Int64Array
	var id, cid int64
	var owner, sdt, edt string
	var sd, ed, st, et int64
	if err := row.Scan(&id, &owner, &attrs, &o.Metadata, &cid, &o.CommunityCode, &sd, &ed, &st, &et, &sdt, &edt); err != nil {
		return o, err
	}
	o.ID, o.CommunityID = uint32(id), uint32(cid)
	fmt.Sscan(owner, &o.Owner)
	fmt.Sscan(sdt, &o.DateTime.StartDateTime)
	fmt.Sscan(edt, &o.DateTime.EndDateTime)
	o.DateTime.StartDaytime, o.DateTime.EndDaytime = uint32(sd), uint32(ed)
	o.DateTime.StartTime, o.DateTime.EndTime = uint32(st), uint32(et)
	o.Attributes = make([]uint32, len(attrs))
	for i, v := range attrs {
		o.Attributes[i] = uint32(v)
	}
	return o, nil
}

func int64s(v []uint32) pq.Int64Array {
	out := make(pq.Int64Array, len(v))
	for i, x := range v {
		out[i] = int64(x)
	}
	return out
}

func (s *Server) createTournament(in *nex.ByteStreamIn, conn *nex.PRUDPConnection, out *nex.ByteStreamOut) *nex.Error {
	o, err := readSimpleSearchObject(in)
	if err != nil {
		return invalid("%v", err)
	}
	id, nexErr := s.tournaments.create(uint64(conn.PID()), o)
	if nexErr != nil {
		return nexErr
	}
	out.WriteUInt32LE(id)
	return nil
}

func (s *Server) updateTournament(in *nex.ByteStreamIn, conn *nex.PRUDPConnection, out *nex.ByteStreamOut) *nex.Error {
	id, err := readU32(in)
	if err != nil {
		return invalid("%v", err)
	}
	o, err := readSimpleSearchObject(in)
	if err != nil {
		return invalid("%v", err)
	}
	return s.tournaments.update(id, uint64(conn.PID()), o)
}

func (s *Server) deleteTournament(in *nex.ByteStreamIn, conn *nex.PRUDPConnection, out *nex.ByteStreamOut) *nex.Error {
	id, err := readU32(in)
	if err != nil {
		return invalid("%v", err)
	}
	return s.tournaments.delete(id, uint64(conn.PID()))
}

// create stores a tournament owned by owner. The owner and id the client put in the
// object are ignored: the owner is the authenticated connection.
func (t *tournamentStore) create(owner uint64, o simpleSearchObject) (uint32, *nex.Error) {
	if nexErr := verifyTournament(o); nexErr != nil {
		return 0, nexErr
	}
	if nexErr := verifyCommunity(o); nexErr != nil {
		return 0, nexErr
	}
	var count int
	if err := t.db.QueryRow(`SELECT count(*) FROM mk8.tournaments WHERE owner_pid=$1`, fmt.Sprint(owner)).Scan(&count); err != nil {
		return 0, storeError(err)
	}
	if count >= maxTournamentsPerOwner {
		return 0, nex.NewError(nex.ResultCodes.Core.AccessDenied, "too many tournaments")
	}
	meta, _ := parseTournamentMetadata(o.Metadata)
	var id int64
	err := t.db.QueryRow(`INSERT INTO mk8.tournaments (owner_pid, attributes, metadata, community_id, community_code,
			start_daytime, end_daytime, start_time, end_time, start_datetime, end_datetime, name, description)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id`,
		fmt.Sprint(owner), int64s(o.Attributes), o.Metadata, int64(o.CommunityID), o.CommunityCode,
		int64(o.DateTime.StartDaytime), int64(o.DateTime.EndDaytime), int64(o.DateTime.StartTime), int64(o.DateTime.EndTime),
		fmt.Sprint(o.DateTime.StartDateTime), fmt.Sprint(o.DateTime.EndDateTime), meta.Name, meta.Description).Scan(&id)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok && pqErr.Code == "23505" {
			return 0, invalid("community code already used")
		}
		return 0, storeError(err)
	}
	return uint32(id), nil
}

// update replaces a tournament's attributes, metadata and schedule. Only its owner may; the
// community id and code are fixed at creation (a changed code would orphan players' links).
// Official Weekend Cups cannot be altered via the player NEX path.
func (t *tournamentStore) update(id uint32, owner uint64, o simpleSearchObject) *nex.Error {
	if nexErr := verifyTournament(o); nexErr != nil {
		return nexErr
	}
	meta, _ := parseTournamentMetadata(o.Metadata)
	res, err := t.db.Exec(`UPDATE mk8.tournaments SET attributes=$3, metadata=$4, start_daytime=$5, end_daytime=$6,
			start_time=$7, end_time=$8, start_datetime=$9, end_datetime=$10, name=$11, description=$12, updated=now()
		WHERE id=$1 AND owner_pid=$2 AND NOT official`,
		int64(id), fmt.Sprint(owner), int64s(o.Attributes), o.Metadata, int64(o.DateTime.StartDaytime), int64(o.DateTime.EndDaytime),
		int64(o.DateTime.StartTime), int64(o.DateTime.EndTime), fmt.Sprint(o.DateTime.StartDateTime), fmt.Sprint(o.DateTime.EndDateTime),
		meta.Name, meta.Description)
	if err != nil {
		return storeError(err)
	}
	return t.ownerResult(res, id)
}

// delete removes a tournament and (by cascade) its scores. Only its owner may;
// official Weekend Cups are protected against player deletion.
func (t *tournamentStore) delete(id uint32, owner uint64) *nex.Error {
	res, err := t.db.Exec(`DELETE FROM mk8.tournaments WHERE id=$1 AND owner_pid=$2 AND NOT official`, int64(id), fmt.Sprint(owner))
	if err != nil {
		return storeError(err)
	}
	return t.ownerResult(res, id)
}

// ownerResult turns a zero-row owner-guarded write into "no such tournament" or "not yours".
func (t *tournamentStore) ownerResult(res sql.Result, id uint32) *nex.Error {
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	var official bool
	err := t.db.QueryRow(`SELECT official FROM mk8.tournaments WHERE id=$1`, int64(id)).Scan(&official)
	if err == sql.ErrNoRows {
		return nex.NewError(nex.ResultCodes.Core.InvalidIndex, "no such tournament")
	}
	if err != nil {
		return storeError(err)
	}
	if official {
		return nex.NewError(nex.ResultCodes.Core.AccessDenied, "official tournament cannot be modified")
	}
	return nex.NewError(nex.ResultCodes.Core.AccessDenied, "not the tournament's owner")
}

func normalizeCommunityCode(code string) string {
	return strings.ReplaceAll(strings.TrimSpace(code), "-", "")
}

func buildSearchWhere(p simpleSearchParam) (string, []any, *nex.Error) {
	where, args := []string{"true"}, []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if p.ID != 0 {
		add("id = $%d", int64(p.ID))
	}
	if p.Owner != 0 {
		add("owner_pid = $%d", fmt.Sprint(p.Owner))
	}
	code := normalizeCommunityCode(p.CommunityCode)
	if code != "" {
		add("community_code = $%d", code)
	}
	// Treat 0 and NEX DateTime::Future (year >= 9999) as unset/unbounded, and skip
	// the active-window filter on exact ID or code lookups so players can find and
	// bookmark upcoming tournaments before kickoff.
	if p.DateTime != 0 && p.DateTime>>26 < 9999 && p.ID == 0 && code == "" {
		dt := fmt.Sprint(p.DateTime)
		add("(start_datetime = 0 OR start_datetime <= $%d::numeric)", dt)
		add("(end_datetime = 0 OR end_datetime >= $%d::numeric)", dt)
	}
	ops := map[uint32]string{1: "=", 2: ">", 3: "<", 4: ">=", 5: "<="}
	for i, c := range p.Conditions {
		if c.Operator == 0 {
			continue
		}
		op, ok := ops[c.Operator]
		if !ok {
			return "", nil, invalid("unknown search operator %d", c.Operator)
		}
		args = append(args, int64(c.Value))
		where = append(where, fmt.Sprintf("attributes[%d] %s $%d", i+1, op, len(args)))
	}
	return strings.Join(where, " AND "), args, nil
}

func formatLogCode(code string) string {
	if len(code) == 12 && strings.Trim(code, "0123456789") == "" {
		return "code=" + code
	}
	return fmt.Sprintf("code_len=%d", len(code))
}

func formatLogConds(conds []searchCondition) string {
	var parts []string
	for i, c := range conds {
		if c.Operator != 0 || c.Value != 0 {
			parts = append(parts, fmt.Sprintf("%d:%d=%d", i, c.Operator, c.Value))
		}
	}
	return strings.Join(parts, ",")
}

func (s *Server) searchTournaments(in *nex.ByteStreamIn, conn *nex.PRUDPConnection, out *nex.ByteStreamOut) *nex.Error {
	p, err := readSimpleSearchParam(in)
	if err != nil {
		return invalid("%v", err)
	}
	p.CommunityCode = normalizeCommunityCode(p.CommunityCode)
	if len(p.CommunityCode) > 12 || p.Range.Length > 100 {
		return invalid("search param out of range")
	}
	whereSQL, args, nexErr := buildSearchWhere(p)
	if nexErr != nil {
		return nexErr
	}
	limit := p.Range.Length
	if limit == 0 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT `+tournamentColumns+` FROM mk8.tournaments WHERE `+whereSQL+
		fmt.Sprintf(` ORDER BY official DESC, id OFFSET %d LIMIT %d`, p.Range.Offset, limit), args...)
	if err != nil {
		return storeError(err)
	}
	defer rows.Close()
	var result []simpleSearchObject
	for rows.Next() {
		o, err := scanTournament(rows)
		if err != nil {
			return storeError(err)
		}
		result = append(result, o)
	}
	log.Printf("[mario-kart-8] searchTournaments id=%d owner_set=%t %s dt=%#x conds=[%s] n=%d",
		p.ID, p.Owner != 0, formatLogCode(p.CommunityCode), p.DateTime, formatLogConds(p.Conditions), len(result))
	writeSimpleSearchObjects(out, result)
	return nil
}

func (s *Server) tournamentsByID(in *nex.ByteStreamIn, conn *nex.PRUDPConnection, out *nex.ByteStreamOut) *nex.Error {
	ids, err := readU32List(in)
	if err != nil {
		return invalid("%v", err)
	}
	if len(ids) > 100 {
		return invalid("too many ids")
	}
	rows, err := s.db.Query(`SELECT `+tournamentColumns+` FROM mk8.tournaments WHERE id = ANY($1) ORDER BY id`, int64s(ids))
	if err != nil {
		return storeError(err)
	}
	defer rows.Close()
	var result []simpleSearchObject
	for rows.Next() {
		o, err := scanTournament(rows)
		if err != nil {
			return storeError(err)
		}
		result = append(result, o)
	}
	shown := ids
	suffix := ""
	if len(shown) > 20 {
		shown = shown[:20]
		suffix = "..."
	}
	log.Printf("[mario-kart-8] tournamentsByID id_count=%d ids=%v%s n=%d", len(ids), shown, suffix, len(result))
	writeSimpleSearchObjects(out, result)
	return nil
}

// joinWithExtraParticipants is JoinMatchmakeSession with a participant count: the same join
// the common protocol does, with vacantParticipants set from the request.
func (s *Server) joinWithExtraParticipants(in *nex.ByteStreamIn, conn *nex.PRUDPConnection, out *nex.ByteStreamOut) *nex.Error {
	gid, err := readU32(in)
	if err != nil {
		return invalid("%v", err)
	}
	joinMessage, err := readString(in)
	if err != nil {
		return invalid("%v", err)
	}
	if _, err := readBool(in); err != nil { // ignoreBlacklist
		return invalid("%v", err)
	}
	participationCount, err := in.ReadUInt16LE()
	if err != nil {
		return invalid("%v", err)
	}
	if _, err := readU32(in); err != nil { // extraParticipants
		return invalid("%v", err)
	}
	if len(joinMessage) > 256 {
		return invalid("join message too long")
	}
	endpoint := conn.Endpoint().(*nex.PRUDPEndPoint)
	s.matchmaking.Mutex.Lock()
	defer s.matchmaking.Mutex.Unlock()
	session, _, nexErr := mm_database.GetMatchmakeSessionByID(s.matchmaking, endpoint, gid)
	if nexErr != nil {
		return nexErr
	}
	if bool(session.UserPasswordEnabled) {
		return nex.NewError(nex.ResultCodes.RendezVous.MatchmakeSessionUserPasswordUnmatch, "session requires user password")
	}
	if bool(session.SystemPasswordEnabled) {
		return nex.NewError(nex.ResultCodes.RendezVous.MatchmakeSessionSystemPasswordUnmatch, "session requires system password")
	}
	if nexErr := common_globals.CanJoinMatchmakeSession(s.matchmaking, conn.PID(), session); nexErr != nil {
		return nexErr
	}
	if participationCount == 0 {
		participationCount = 1
	}
	if _, nexErr := mm_database.JoinMatchmakeSession(s.matchmaking, session, conn, participationCount, joinMessage); nexErr != nil {
		return nexErr
	}
	session.SessionKey.WriteTo(out)
	return nil
}
