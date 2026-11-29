package titles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	nexhost "github.com/openpak/nex"
	mhgu "github.com/openpak/nex/titles/monster-hunter-generations-ultimate"
	smb35 "github.com/openpak/nex/titles/super-mario-bros-35"
)

// Wii U titles that count online sessions; every other session title below is a 3DS one.
var sessionWiiU = map[string]bool{
	"bayonetta-2": true, "dr-luigi": true, "monster-hunter-3-ultimate": true, "minecraft-wiiu": true,
	"pokken-tournament": true, "puyo-puyo-tetris": true, "sonic-all-stars-racing-transformed-wiiu": true, "terraria": true,
}

var sessionTitles = []string{
	"animal-crossing-new-leaf", "bayonetta-2", "dr-luigi", "f1-2011", "ice-station-z", "ironfall-invasion",
	"kid-icarus-uprising", "luigis-mansion-2", "metroid-prime-federation-force", "minecraft-wiiu",
	"monster-hunter-3-ultimate", "monster-hunter-4", "monster-hunter-4-ultimate", "monster-hunter-generations",
	"monster-hunter-stories", "monster-hunter-xx", "pokemon-gen6", "pokken-tournament", "puyo-puyo-20th",
	"puyo-puyo-tetris", "resident-evil-the-mercenaries-3d", "sonic-all-stars-racing-transformed-wiiu",
	"steel-diver-sub-wars", "super-street-fighter-iv", "terraria", "tetris-axis", "tri-force-heroes",
	"yo-kai-watch-2", "yo-kai-watch-blasters",
}

// Titles with no gathering matchmaking: no session metric, on purpose.
var noSessions = []string{"miracle-cure", "wiiu-chat", "pikmin-3", "super-mario-3d-world", "super-mario-maker",
	"team-kirby-clash-deluxe", "pokemon-rumble-world", "mario-vs-donkey-kong-tipping-stars"}

// Titles whose Ranking protocol is backed by the shared scoreboard store and served on the contract.
var scoreboardTitles = []string{"tetris-axis", "puyo-puyo-20th", "pokken-tournament", "super-smash-bros-3ds",
	"super-smash-bros-wiiu", "yo-kai-watch-2", "monster-hunter-4", "monster-hunter-stories", "monster-hunter-xx",
	"ice-station-z", "resident-evil-the-mercenaries-3d"}

var scoreboardWiiU = map[string]bool{"super-smash-bros-wiiu": true, "pokken-tournament": true}

func read(t *testing.T, dir string) (title, all string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "title.go"))
	if err != nil {
		t.Fatal(err)
	}
	title = string(b)
	filepath.Walk(dir, func(p string, i os.FileInfo, err error) error {
		if err == nil && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			if b, err := os.ReadFile(p); err == nil {
				all += string(b)
			}
		}
		return nil
	})
	return title, all
}

func TestSessionMetricsWired(t *testing.T) {
	for _, d := range sessionTitles {
		title, all := read(t, d)
		ns := "3ds"
		if sessionWiiU[d] {
			ns = "wiiu"
		}
		if want := `nexhost.WatchSessions(cfg, "game_sessions.` + d + `", "` + ns + `")`; !strings.Contains(title, want) {
			t.Errorf("%s: want %s in title.go", d, want)
		}
		if !strings.Contains(all, "common_globals.NewMatchmakingManager") {
			t.Errorf("%s: not on the common Postgres matchmaking manager", d)
		}
	}
	for _, d := range noSessions {
		if title, _ := read(t, d); strings.Contains(title, "WatchSessions") {
			t.Errorf("%s has no gathering matchmaking but wires WatchSessions", d)
		}
	}
}

func TestScoreboardTitlesPersistAndServe(t *testing.T) {
	for _, d := range scoreboardTitles {
		title, all := read(t, d)
		ns := "3ds"
		if scoreboardWiiU[d] {
			ns = "wiiu"
		}
		if !strings.Contains(all, "scoreboard.Install(") || !strings.Contains(all, "globals.CoreRankings)") {
			t.Errorf("%s: Ranking does not pass globals.CoreRankings to scoreboard.Install", d)
		}
		if !strings.Contains(title, "nexhost.ScoreboardRankings(") {
			t.Errorf("%s: title.go does not wire nexhost.ScoreboardRankings", d)
		}
		if !strings.Contains(title, `Key: "`+d+`"`) || !strings.Contains(title, `Network: "`+ns+`"`) {
			t.Errorf("%s: CoreTitle missing Key %q or Network %q in title.go", d, d, ns)
		}
		if !strings.Contains(title, "nexhost.ServeRankings(rankingsSrc)") {
			t.Errorf("%s: rankings contract not served from ScoreboardRankings", d)
		}
	}
}

// Titles whose Messaging / MessageDelivery protocol is wired for NEX_CORE_STORAGE=messaging.
var coreMessagingTitles = map[string]string{
	"monster-hunter-4":                    "3ds",
	"monster-hunter-3-ultimate":           "wiiu",
	"monster-hunter-xx":                   "3ds",
	"monster-hunter-stories":              "3ds",
	"yo-kai-watch-2":                      "3ds",
	"yo-kai-watch-blasters":               "3ds",
	"ice-station-z":                       "3ds",
	"resident-evil-the-mercenaries-3d":    "3ds",
	"pokemon-gen6":                        "3ds",
	"monster-hunter-generations-ultimate": "switch",
	"super-mario-bros-35":                 "switch",
}

// Titles whose DataStore (0x73) protocol is wired for NEX_CORE_STORAGE=datastore.
var coreDataStoreTitles = map[string]string{
	"mario-kart-8":                        "wiiu",
	"mario-kart-7":                        "3ds",
	"mario-vs-donkey-kong-tipping-stars":  "wiiu",
	"pokken-tournament":                   "wiiu",
	"monster-hunter-generations-ultimate": "switch",
	"puyo-puyo-tetris":                    "wiiu",
	"animal-crossing-new-leaf":            "3ds",
}

func readAllGo(t *testing.T, dir string) string {
	t.Helper()
	var all string
	if err := filepath.Walk(dir, func(p string, i os.FileInfo, err error) error {
		if err == nil && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			all += string(b)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return all
}

func TestCoreMessagingTitlesWired(t *testing.T) {
	for d, ns := range coreMessagingTitles {
		all := readAllGo(t, d)
		for _, want := range []string{
			"nexhost.CoreStorage(nexhost.CoreMessagingStore)",
			"nexhost.NewCoreMessaging(",
			"NEX_CORE_STORAGE=messaging:",
			`Key: "` + d + `"`,
			`Network: "` + ns + `"`,
			".Hook(",
		} {
			if !strings.Contains(all, want) {
				t.Errorf("%s: missing %q for core messaging wiring", d, want)
			}
		}
		if d == "monster-hunter-3-ultimate" {
			if !strings.Contains(all, "globals.CoreMessaging.Install(messagingProtocol, globals.MessagingManager)") {
				t.Errorf("%s: missing 0x17 CoreMessaging.Install", d)
			}
			if !strings.Contains(all, "if globals.CoreMessaging == nil") {
				t.Errorf("%s: local ProcessMessage override must be skipped when CoreMessaging is active", d)
			}
		}
	}
}

func TestCoreDataStoreTitlesWired(t *testing.T) {
	for d, ns := range coreDataStoreTitles {
		all := readAllGo(t, d)
		for _, want := range []string{
			"nexhost.CoreStorage(nexhost.CoreDataStoreStore)",
			"nexhost.NewCoreDataStore(",
			"NEX_CORE_STORAGE=datastore:",
			`Key: "` + d + `"`,
			`Network: "` + ns + `"`,
			".Install(",
		} {
			if !strings.Contains(all, want) {
				t.Errorf("%s: missing %q for core datastore wiring", d, want)
			}
		}
	}
}

// Custom-ranking titles wired for NEX_CORE_STORAGE=rankings (beyond the 11 scoreboard titles
// and mario-kart-8).
var customCoreRankingsTitles = map[string]string{
	"puyo-puyo-tetris":                        "wiiu",
	"sonic-all-stars-racing-transformed-wiiu": "wiiu",
	"terraria":                                "wiiu",
	"dr-luigi":                                "wiiu",
	"miracle-cure":                            "3ds",
	"pikmin-3":                                "wiiu",
	"super-mario-bros-35":                     "switch",
}

func TestCustomCoreRankingsTitlesWired(t *testing.T) {
	for d, ns := range customCoreRankingsTitles {
		all := readAllGo(t, d)
		if !strings.Contains(all, `Key: "`+d+`"`) || !strings.Contains(all, `Network: "`+ns+`"`) {
			t.Errorf("%s: CoreTitle missing Key %q or Network %q", d, d, ns)
		}
		if d == "super-mario-bros-35" {
			for _, want := range []string{
				"nexhost.CoreStorage(nexhost.CoreRankingsStore)",
				"nexhost.NewCoreTitleStorage(",
				"NEX_CORE_STORAGE=rankings:",
				"coreRanking2Store",
			} {
				if !strings.Contains(all, want) {
					t.Errorf("%s: missing %q for core ranking2 wiring", d, want)
				}
			}
			continue
		}
		if !strings.Contains(all, "globals.CoreRankings") || !strings.Contains(all, ".Install(") {
			t.Errorf("%s: missing globals.CoreRankings Install wiring", d)
		}
		if !strings.Contains(all, "nexhost.ServeRankings(rankingsSrc)") {
			t.Errorf("%s: rankings contract not served from rankingsSrc", d)
		}
		hasHelper := strings.Contains(all, "nexhost.ScoreboardRankings(") ||
			strings.Contains(all, "nexhost.LegacyCoreRankings(") ||
			strings.Contains(all, "nexhost.NewCoreRankings(")
		if !hasHelper {
			t.Errorf("%s: missing core rankings constructor call", d)
		}
	}
}

func TestHostTitlesFailFastOnMissingCoreSettings(t *testing.T) {
	for _, v := range []string{
		"NEX_CHAT_ADDR", "NEX_CHAT_KEY", "CHAT_INTERNAL_KEY",
		"NEX_TITLE_STORAGE_ADDR", "NEX_TITLE_STORAGE_KEY", "TITLE_STORAGE_INTERNAL_KEY",
		"NEX_CORE_ADDR", "ACCOUNT_GRPC_ADDR", "NEX_CORE_KEY", "ACCOUNT_INTERNAL_KEY",
	} {
		t.Setenv(v, "")
	}
	host := &nexhost.Host{}
	t.Setenv("NEX_CORE_STORAGE", "messaging")
	if _, err := smb35.New(host, smb35.Config{DatabaseURL: "postgres://unused"}); err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=messaging:") {
		t.Fatalf("smb35: expected fail-fast messaging error, got %v", err)
	}
	t.Setenv("NEX_CORE_STORAGE", "rankings")
	if _, err := smb35.New(host, smb35.Config{DatabaseURL: "postgres://unused"}); err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=rankings:") {
		t.Fatalf("smb35: expected fail-fast rankings error, got %v", err)
	}
	// MHGU needs Auth/Secure endpoints only for KerberosTicketVersion before core checks.
	cfg := mhgu.Title.Config()
	cfg.AccessKey = "01234567"
	cfg.Version = "4.4.0"
	cfg.Transport = "udp"
	cfg.StationScheme = "prudp"
	cfg.PortBase = 22100
	cfg.SecureHost = "127.0.0.1"
	cfg.InternalURL = "http://127.0.0.1:1"
	cfg.InternalKey = "k"
	h, err := nexhost.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NEX_CORE_STORAGE", "messaging")
	if err := mhgu.Register(h); err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=messaging:") {
		t.Fatalf("mhgu messaging: expected fail-fast error, got %v", err)
	}
	t.Setenv("NEX_CORE_STORAGE", "datastore")
	if err := mhgu.Register(h); err == nil || !strings.Contains(err.Error(), "NEX_CORE_STORAGE=datastore:") {
		t.Fatalf("mhgu datastore: expected fail-fast error, got %v", err)
	}
}
