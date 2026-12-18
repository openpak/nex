package mk8wiiu

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"
	"time"

	nex "github.com/PretendoNetwork/nex-go/v2"
)

func streams() (*nex.ByteStreamOut, func([]byte) *nex.ByteStreamIn) {
	lib := nex.NewLibraryVersions()
	lib.SetDefault(nex.NewLibraryVersion(3, 5, 4))
	settings := nex.NewByteStreamSettings()
	settings.UseStructureHeader = true
	return nex.NewByteStreamOut(lib, settings), func(b []byte) *nex.ByteStreamIn { return nex.NewByteStreamIn(b, lib, settings) }
}

// The wire shapes are hand-written from NintendoClients' layouts, so a write must read back
// identically, structure headers included.
func TestSimpleSearchObjectRoundTrip(t *testing.T) {
	out, in := streams()
	want := simpleSearchObject{ID: 20001, Owner: 1800000005, Attributes: make([]uint32, 20), Metadata: []byte{0x5a, 0x5a, 0xff},
		CommunityID: 7, CommunityCode: "123456789012", DateTime: dateTimeAttribute{1, 2, 3, 4, 5, 6}}
	want.Attributes[0] = 1
	want.write(out)
	raw := out.Bytes()
	// Verify v0 header and that encoding ends right after DateTimeAttribute (no liveliness fields).
	if len(raw) < 5 || raw[0] != 0 || int(binary.LittleEndian.Uint32(raw[1:5])) != len(raw)-5 {
		t.Fatalf("unexpected structure header/len: len=%d hdr=%x", len(raw), raw[:min(5, len(raw))])
	}
	if gotEnd := binary.LittleEndian.Uint64(raw[len(raw)-8:]); gotEnd != want.DateTime.EndDateTime {
		t.Fatalf("trailing 8 bytes = %d, want EndDateTime %d", gotEnd, want.DateTime.EndDateTime)
	}
	// Append a sentinel byte and confirm readSimpleSearchObject stops immediately after DateTime.
	s := in(append(append([]byte(nil), raw...), 0xee))
	got, err := readSimpleSearchObject(s)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != want.ID || got.Owner != want.Owner || got.CommunityCode != want.CommunityCode || got.DateTime != want.DateTime ||
		len(got.Attributes) != 20 || got.Attributes[0] != 1 {
		t.Fatalf("round trip changed the object: %+v", got)
	}
	if b, err := s.ReadUInt8(); err != nil || b != 0xee {
		t.Fatalf("sentinel byte after SimpleSearchObject: got %#x, err=%v", b, err)
	}
}

func TestAdjustedTeamScore(t *testing.T) {
	cases := [][3]int64{
		{0, 0, 0},
		{0, 1, 0},
		{3, 5, 0},
		{5, 5, 0},
		{42, 4, 38},
	}
	for _, tc := range cases {
		if got := adjustedTeamScore(tc[0], tc[1]); got != tc[2] {
			t.Errorf("adjustedTeamScore(%d, %d) = %d, want %d", tc[0], tc[1], got, tc[2])
		}
	}
}

func TestTournamentMetadata(t *testing.T) {
	name := []byte{0, 'O', 0, 'K', 0, 0}
	blob := []byte{0x5a, 0x5a, 2}
	blob = binary.BigEndian.AppendUint16(blob, uint16(len(name)))
	blob = append(blob, name...)
	blob = append(blob, 5, 0, 4, 0, 0, 0, 3, 255)
	m, err := parseTournamentMetadata(blob)
	if err != nil || m.Name != "OK" || m.RepeatType != 3 {
		t.Fatalf("got %+v, %v", m, err)
	}
	if _, err := parseTournamentMetadata([]byte{1, 2, 3}); err == nil {
		t.Fatal("bad magic accepted")
	}
	if verifyTournament(simpleSearchObject{Attributes: make([]uint32, 19)}) == nil {
		t.Fatal("19 attributes accepted")
	}
	want := tournamentMetadata{
		Name: "Weekend Cup", Description: "150cc teams", RedTeam: "Fire", BlueTeam: "Ice",
		Revision: 1, IconType: 3, RepeatType: 1, GamesetNum: 12, BattleTime: 180, UpdateDate: 42, Version: 2,
	}
	enc := encodeTournamentMetadata(want)
	dec, err := parseTournamentMetadata(enc)
	if err != nil || dec != want {
		t.Fatalf("metadata round-trip mismatch: got %+v err=%v", dec, err)
	}

	// Verify exact TMP WIIU A chunk order and always-present empty UTF-16BE chunks 7, 8, 10.
	tmp := tournamentMetadata{
		Revision:   0x6a,
		Name:       "TMP WIIU A",
		RepeatType: 3,
		GamesetNum: 5,
		BattleTime: 2,
		Version:    0,
	}
	raw := encodeTournamentMetadata(tmp)
	if len(raw) < 3 || raw[0] != 0x5a || raw[1] != 0x5a || raw[len(raw)-1] != 0xff {
		t.Fatalf("bad framing: %x", raw)
	}
	var order []byte
	chunks := map[byte][]byte{}
	for p := 2; p < len(raw); {
		id := raw[p]
		p++
		if id == 0xff {
			if p != len(raw) {
				t.Fatalf("trailing bytes after terminator: %d", len(raw)-p)
			}
			break
		}
		sz := int(binary.BigEndian.Uint16(raw[p:]))
		p += 2
		order = append(order, id)
		chunks[id] = raw[p : p+sz]
		p += sz
	}
	wantOrder := []byte{0, 2, 4, 5, 6, 7, 8, 3, 9, 10, 11, 1}
	if !bytes.Equal(order, wantOrder) {
		t.Fatalf("chunk order = %v, want %v", order, wantOrder)
	}
	for _, id := range []byte{7, 8, 10} {
		if !bytes.Equal(chunks[id], []byte{0x00, 0x00}) {
			t.Errorf("chunk %d = %x, want 0000", id, chunks[id])
		}
	}
	if !bytes.Equal(chunks[0], []byte{0x6a}) {
		t.Errorf("chunk 0 (revision) = %x, want 6a", chunks[0])
	}
	if !bytes.Equal(chunks[1], []byte{0, 0, 0, 0}) {
		t.Errorf("chunk 1 (version) = %x, want 00000000", chunks[1])
	}
	if decTmp, err := parseTournamentMetadata(raw); err != nil || decTmp != tmp {
		t.Fatalf("TMP WIIU A round-trip mismatch: got %+v err=%v", decTmp, err)
	}
}

func TestOfficialCupDefaults(t *testing.T) {
	start := time.Date(2030, 5, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(48 * time.Hour)
	req := OfficialCupRequest{
		Name:  "TMP WIIU A",
		Start: &start,
		End:   &end,
	}
	obj, err := req.normalizeAndValidate()
	if err != nil {
		t.Fatalf("normalizeAndValidate: %v", err)
	}
	wantAttrs := []uint32{1, 3, 3, 1, 1, 1, 1, 1, 1, 3, 1, 3, 1, 1, 0, 0, 0, 0, 0, 0}
	if !slices.Equal(obj.Attributes, wantAttrs) {
		t.Fatalf("attributes = %v, want %v", obj.Attributes, wantAttrs)
	}
	if req.RepeatType != 3 || req.GamesetNum != 5 || req.BattleTime != 2 {
		t.Fatalf("defaults repeat=%d gameset=%d battle=%d, want 3/5/2", req.RepeatType, req.GamesetNum, req.BattleTime)
	}
	if obj.DateTime.StartDaytime != 0 || obj.DateTime.EndDaytime != 395616 || obj.DateTime.StartTime != 0 || obj.DateTime.EndTime != 4800 {
		t.Fatalf("datetime = %+v, want 0/395616/0/4800", obj.DateTime)
	}
	meta, err := parseTournamentMetadata(obj.Metadata)
	if err != nil {
		t.Fatalf("parse metadata: %v", err)
	}
	if meta.Revision != 0x6a || meta.Version != 0 || meta.RepeatType != 3 || meta.GamesetNum != 5 || meta.BattleTime != 2 || meta.UpdateDate != 0 {
		t.Fatalf("unexpected meta: %+v", meta)
	}

	// Team cup flips attribute 4 from 1 to 2; non-fixed repeat keeps zero end daytime/time.
	teamReq := OfficialCupRequest{
		Name:       "Team Cup",
		RedTeam:    "Fire",
		BlueTeam:   "Ice",
		RepeatType: 1,
		Start:      &start,
		End:        &end,
	}
	teamObj, err := teamReq.normalizeAndValidate()
	if err != nil {
		t.Fatalf("team normalizeAndValidate: %v", err)
	}
	if teamObj.Attributes[4] != 2 {
		t.Fatalf("team attr[4] = %d, want 2", teamObj.Attributes[4])
	}
	if teamObj.DateTime.EndDaytime != 0 || teamObj.DateTime.EndTime != 0 {
		t.Fatalf("non-fixed repeat should not set default end daytime/time: %+v", teamObj.DateTime)
	}
}

func TestSearchLogHelpers(t *testing.T) {
	if got := formatLogCode("144544935770"); got != "code=144544935770" {
		t.Errorf("12-digit code = %q", got)
	}
	if got := formatLogCode("12345"); got != "code_len=5" {
		t.Errorf("short code = %q", got)
	}
	if got := formatLogCode("1234567890ab"); got != "code_len=12" {
		t.Errorf("non-digit code = %q", got)
	}
	if got := formatLogConds([]searchCondition{{0, 0}, {3, 1}, {0, 0}, {5, 0}}); got != "1:1=3,3:0=5" {
		t.Errorf("conds = %q", got)
	}
}

func TestCompetitionInfoWrites(t *testing.T) {
	out, in := streams()
	competitionScoreInfo{SeasonID: 3, Scores: []competitionScore{{Rank: 1, PID: 5, Score: 100, TeamID: 1, Metadata: []byte{1}}}, NumParticipants: 1, TeamScores: []uint32{1, 2, 3, 4}}.write(out)
	s := in(out.Bytes())
	var hdr [5]byte
	if b, err := s.Read(5); err != nil || copy(hdr[:], b) != 5 || hdr[0] != 0 {
		t.Fatalf("structure header: %v %v", b, err)
	}
	if v, _ := s.ReadUInt32LE(); v != 3 {
		t.Fatalf("season = %d", v)
	}
	if n, _ := s.ReadUInt32LE(); n != 1 {
		t.Fatalf("scores = %d", n)
	}
}
