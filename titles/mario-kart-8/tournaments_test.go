package mk8wiiu

import (
	"database/sql"
	"encoding/binary"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"

	nex "github.com/PretendoNetwork/nex-go/v2"
)

// metaBlob builds the game's chunked metadata blob with a name and description.
func metaBlob(name, desc string) []byte {
	enc := func(s string) []byte {
		var b []byte
		for _, u := range utf16.Encode([]rune(s)) {
			b = binary.BigEndian.AppendUint16(b, u)
		}
		return append(b, 0, 0)
	}
	blob := []byte{0x5a, 0x5a}
	chunk := func(id byte, data []byte) {
		blob = append(blob, id)
		blob = binary.BigEndian.AppendUint16(blob, uint16(len(data)))
		blob = append(blob, data...)
	}
	chunk(2, enc(name))
	chunk(4, enc(desc))
	return append(blob, 255)
}

var codeSeq atomic.Int64

func goodTournament() simpleSearchObject {
	attrs := []uint32{1, 0, 0, 1, 1, 1, 1, 1, 1, 0, 1, 1, 1, 1, 0, 0, 0, 0, 0, 0}
	return simpleSearchObject{
		Attributes: attrs, Metadata: metaBlob("Cup", "desc"), CommunityID: 77,
		CommunityCode: strings.Repeat("0", 12)[:12-len(itoa(codeSeq.Add(1)))] + itoa(codeSeq.Load()),
		DateTime:      dateTimeAttribute{StartDateTime: 100, EndDateTime: 200},
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestVerifyTournament(t *testing.T) {
	if e := verifyTournament(goodTournament()); e != nil {
		t.Fatalf("good tournament refused: %v", e)
	}
	cases := map[string]func(*simpleSearchObject){
		"attribute 0 out of set": func(o *simpleSearchObject) { o.Attributes[0] = 3 },
		"attribute 3 zero":       func(o *simpleSearchObject) { o.Attributes[3] = 0 },
		"attribute 8 too big":    func(o *simpleSearchObject) { o.Attributes[8] = 10 },
		"short attributes":       func(o *simpleSearchObject) { o.Attributes = o.Attributes[:19] },
		"bad metadata":           func(o *simpleSearchObject) { o.Metadata = []byte{1, 2, 3} },
		"huge metadata":          func(o *simpleSearchObject) { o.Metadata = make([]byte, maxTournamentMetadata+1) },
		"empty name":             func(o *simpleSearchObject) { o.Metadata = metaBlob("", "x") },
		"long name":              func(o *simpleSearchObject) { o.Metadata = metaBlob(strings.Repeat("a", 65), "") },
		"long description":       func(o *simpleSearchObject) { o.Metadata = metaBlob("n", strings.Repeat("a", 513)) },
		"control char in name":   func(o *simpleSearchObject) { o.Metadata = metaBlob("a\x07b", "") },
		"starts after it ends":   func(o *simpleSearchObject) { o.DateTime.StartDateTime, o.DateTime.EndDateTime = 300, 200 },
	}
	for name, mut := range cases {
		o := goodTournament()
		mut(&o)
		if verifyTournament(o) == nil {
			t.Errorf("%s accepted", name)
		}
	}
	for _, code := range []string{"", "12345678901", "1234567890123", "12345678901a"} {
		o := goodTournament()
		o.CommunityCode = code
		if verifyCommunity(o) == nil {
			t.Errorf("community code %q accepted", code)
		}
	}
	o := goodTournament()
	o.CommunityID = 0
	if verifyCommunity(o) == nil {
		t.Error("community id 0 accepted")
	}
}

// The store tests need a Postgres; set MK8_TEST_DSN to run them.
func testStore(t *testing.T) *tournamentStore {
	dsn := os.Getenv("MK8_TEST_DSN")
	if dsn == "" {
		t.Skip("MK8_TEST_DSN not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	st, err := newTournamentStore(db)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(`DELETE FROM mk8.tournaments`)
	return st
}

func TestTournamentLifecycle(t *testing.T) {
	st := testStore(t)
	const alice, bob = 1800000001, 1800000002
	o := goodTournament()
	id, e := st.create(alice, o)
	if e != nil || id < 20000 {
		t.Fatalf("create: %v id=%d", e, id)
	}
	// duplicate community code
	if _, e := st.create(bob, o); e == nil {
		t.Fatal("duplicate community code accepted")
	}
	// a client claiming another owner is ignored
	o2 := goodTournament()
	o2.Owner = alice
	id2, e := st.create(bob, o2)
	if e != nil {
		t.Fatal(e)
	}
	var owner string
	st.db.QueryRow(`SELECT owner_pid FROM mk8.tournaments WHERE id=$1`, id2).Scan(&owner)
	if owner != "1800000002" {
		t.Fatalf("owner = %s, want the connection's pid", owner)
	}

	// bob cannot modify or delete alice's tournament
	mod := goodTournament()
	mod.Metadata = metaBlob("Renamed", "new")
	if e := st.update(id, bob, mod); e == nil || e.ResultCode != nex.NewError(nex.ResultCodes.Core.AccessDenied, "").ResultCode {
		t.Fatalf("non-owner update: %v", e)
	}
	if e := st.delete(id, bob); e == nil || e.ResultCode != nex.NewError(nex.ResultCodes.Core.AccessDenied, "").ResultCode {
		t.Fatalf("non-owner delete: %v", e)
	}
	// alice can; the code stays
	mod.CommunityCode = "999999999999"
	if e := st.update(id, alice, mod); e != nil {
		t.Fatal(e)
	}
	var name, ccode string
	st.db.QueryRow(`SELECT name, community_code FROM mk8.tournaments WHERE id=$1`, id).Scan(&name, &ccode)
	if name != "Renamed" || ccode != o.CommunityCode {
		t.Fatalf("after update name=%q code=%q", name, ccode)
	}
	// invalid update leaves it untouched
	bad := goodTournament()
	bad.Attributes[0] = 9
	if e := st.update(id, alice, bad); e == nil {
		t.Fatal("invalid update accepted")
	}
	// missing ids
	if e := st.update(1, alice, mod); e == nil || e.ResultCode != nex.NewError(nex.ResultCodes.Core.InvalidIndex, "").ResultCode {
		t.Fatalf("missing update: %v", e)
	}
	if e := st.delete(1, alice); e == nil || e.ResultCode != nex.NewError(nex.ResultCodes.Core.InvalidIndex, "").ResultCode {
		t.Fatalf("missing delete: %v", e)
	}
	// scores go with the tournament
	st.db.Exec(`INSERT INTO mk8.tournament_scores (tournament_id, season_id, pid, score, team_id) VALUES ($1,1,5,10,0)`, id)
	if e := st.delete(id, alice); e != nil {
		t.Fatal(e)
	}
	var n int
	st.db.QueryRow(`SELECT count(*) FROM mk8.tournament_scores WHERE tournament_id=$1`, id).Scan(&n)
	if n != 0 {
		t.Fatal("scores survived delete")
	}
	if e := st.delete(id, alice); e == nil {
		t.Fatal("second delete succeeded")
	}
}

func TestTournamentOwnerCap(t *testing.T) {
	st := testStore(t)
	for i := 0; i < maxTournamentsPerOwner; i++ {
		if _, e := st.create(42, goodTournament()); e != nil {
			t.Fatalf("create %d: %v", i, e)
		}
	}
	if _, e := st.create(42, goodTournament()); e == nil {
		t.Fatal("cap not enforced")
	}
	if _, e := st.create(43, goodTournament()); e != nil {
		t.Fatalf("other owner blocked: %v", e)
	}
}

func TestSearchWhereDateTimeFilter(t *testing.T) {
	where0, args0, err := buildSearchWhere(simpleSearchParam{ID: 7})
	if err != nil || strings.Contains(where0, "start_datetime") || len(args0) != 1 {
		t.Fatalf("unexpected where without datetime: %q %v err=%v", where0, args0, err)
	}
	where1, args1, err := buildSearchWhere(simpleSearchParam{DateTime: 123456})
	if err != nil || !strings.Contains(where1, "start_datetime <= $") || !strings.Contains(where1, "end_datetime >= $") || len(args1) != 2 {
		t.Fatalf("unexpected datetime where: %q %v err=%v", where1, args1, err)
	}

	// Hyphenated and whitespace-padded community codes normalize to 12 digits.
	whereCode, argsCode, err := buildSearchWhere(simpleSearchParam{CommunityCode: " 1234-5678-9012 "})
	if err != nil || !strings.Contains(whereCode, "community_code = $1") || len(argsCode) != 1 || argsCode[0] != "123456789012" {
		t.Fatalf("unexpected normalized code where: %q %v err=%v", whereCode, argsCode, err)
	}

	// NEX DateTime::Future sentinels (year >= 9999) are treated as unset/unbounded.
	for _, sentinel := range []uint64{0x9C3F3E0000, 0x9C3F3F7EFB} {
		whereFut, argsFut, err := buildSearchWhere(simpleSearchParam{DateTime: sentinel})
		if err != nil || strings.Contains(whereFut, "start_datetime") || strings.Contains(whereFut, "end_datetime") || len(argsFut) != 0 {
			t.Fatalf("future sentinel %#x should be ignored: %q %v err=%v", sentinel, whereFut, argsFut, err)
		}
	}

	// Exact community code lookup skips the DateTime active-window filter.
	whereCodeDT, argsCodeDT, err := buildSearchWhere(simpleSearchParam{
		CommunityCode: "1234-5678-9012",
		DateTime:      123456,
	})
	if err != nil || strings.Contains(whereCodeDT, "start_datetime") || strings.Contains(whereCodeDT, "end_datetime") || len(argsCodeDT) != 1 || argsCodeDT[0] != "123456789012" {
		t.Fatalf("exact code lookup should ignore datetime: %q %v err=%v", whereCodeDT, argsCodeDT, err)
	}

	// Exact ID lookup skips the DateTime active-window filter.
	whereIDDT, argsIDDT, err := buildSearchWhere(simpleSearchParam{ID: 7, DateTime: 123456})
	if err != nil || strings.Contains(whereIDDT, "start_datetime") || strings.Contains(whereIDDT, "end_datetime") || len(argsIDDT) != 1 {
		t.Fatalf("exact ID lookup should ignore datetime: %q %v err=%v", whereIDDT, argsIDDT, err)
	}
}

func TestOfficialCupValidation(t *testing.T) {
	req := OfficialCupRequest{
		Name:        "Weekend Cup",
		Description: "Teams 150cc",
		RedTeam:     "Red",
		BlueTeam:    "Blue",
		RepeatType:  1,
		GamesetNum:  12,
	}
	if _, err := req.normalizeAndValidate(); !errors.Is(err, ErrBadCup) {
		t.Fatalf("missing start/end: err=%v, want ErrBadCup", err)
	}

	start := time.Date(2026, 12, 18, 18, 0, 0, 0, time.UTC)
	end := start.Add(48 * time.Hour)

	for _, cup := range []struct {
		name, red, blue string
	}{
		{"Winter Kickoff Cup", "", ""},
		{"Fire vs Snow Cup", "Fire", "Snow"},
		{"New Year Grand Prix", "", ""},
		{"January Team Cup", "Red Shells", "Blue Shells"},
	} {
		r := OfficialCupRequest{
			Name:        cup.name,
			Description: strings.Repeat("d", 100),
			RedTeam:     cup.red,
			BlueTeam:    cup.blue,
			Start:       &start,
			End:         &end,
		}
		if _, err := r.normalizeAndValidate(); err != nil {
			t.Errorf("official cup %q (%q/%q) rejected: %v", cup.name, cup.red, cup.blue, err)
		}
	}

	exact := OfficialCupRequest{
		Name:     strings.Repeat("★", maxOfficialCupNameRunes),
		RedTeam:  strings.Repeat("赤", maxOfficialCupTeamRunes),
		BlueTeam: strings.Repeat("青", maxOfficialCupTeamRunes),
		Start:    &start,
		End:      &end,
	}
	if _, err := exact.normalizeAndValidate(); err != nil {
		t.Fatalf("exact rune limits rejected: %v", err)
	}

	for _, tc := range []struct {
		label string
		mut   func(*OfficialCupRequest)
	}{
		{"empty name", func(r *OfficialCupRequest) { r.Name = "   " }},
		{"name 21 ASCII", func(r *OfficialCupRequest) { r.Name = strings.Repeat("a", maxOfficialCupNameRunes+1) }},
		{"name 21 multibyte", func(r *OfficialCupRequest) { r.Name = strings.Repeat("★", maxOfficialCupNameRunes+1) }},
		{"red_team 13 ASCII", func(r *OfficialCupRequest) { r.RedTeam = strings.Repeat("r", maxOfficialCupTeamRunes+1) }},
		{"blue_team 13 ASCII", func(r *OfficialCupRequest) { r.BlueTeam = strings.Repeat("b", maxOfficialCupTeamRunes+1) }},
		{"blue_team 13 multibyte", func(r *OfficialCupRequest) { r.BlueTeam = strings.Repeat("青", maxOfficialCupTeamRunes+1) }},
	} {
		r := OfficialCupRequest{Name: "OK", Start: &start, End: &end}
		tc.mut(&r)
		if _, err := r.normalizeAndValidate(); !errors.Is(err, ErrBadCup) {
			t.Errorf("%s: err=%v, want ErrBadCup", tc.label, err)
		}
	}
}
