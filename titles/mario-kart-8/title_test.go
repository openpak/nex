package mk8wiiu

import (
	"encoding/binary"
	"testing"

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
