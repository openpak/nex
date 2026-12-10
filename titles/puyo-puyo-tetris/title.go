// Package ppt is Puyo Puyo Tetris (Wii U) on the shared NEX host, adapted from Pretendo's
// puyo-puyo-tetris server (AGPL-3.0; history merged here). The server code is upstream's:
// it builds its own authentication and secure PRUDP servers over UDP and logs consoles in
// through the account server (nn-account) over gRPC, so it is a Run-shaped title.
//
// Run translates the host Config into the PN_* environment upstream reads, then calls
// upstream's former init() and main(). Variables outside the Config (AES keys, S3, local
// auth) pass through the environment untouched; see README.md.
package ppt

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	nexhost "github.com/openpak/nex"
	"github.com/openpak/nex/titles/puyo-puyo-tetris/globals"
)

// Title is this game's entry in the shared NEX host.
var Title = nexhost.Title{Name: "puyo-puyo-tetris", Defaults: defaults, Run: Run}

func defaults(c *nexhost.Config) { c.Transport = "udp" }

// Run maps the Config onto upstream's environment, then starts upstream's servers.
func Run(cfg nexhost.Config) error {
	setenv("NEX_ACCESS_KEY", cfg.AccessKey)
	// Rewards: count online sessions (two players sharing a gathering for 3 minutes).
	nexhost.WatchSessions(cfg, "game_sessions.puyo-puyo-tetris", "wiiu")
	setenv("PN_PUYOPUYOTETRIS_ACCOUNT_GRPC_API_KEY", cfg.AccountGRPCKey)
	setenv("PN_PUYOPUYOTETRIS_ACCOUNT_GRPC_HOST", hostOf(cfg.AccountGRPCAddr))
	setenv("PN_PUYOPUYOTETRIS_ACCOUNT_GRPC_PORT", portOf(cfg.AccountGRPCAddr))
	setenv("PN_PUYOPUYOTETRIS_AUTHENTICATION_SERVER_PORT", strconv.Itoa(cfg.AuthPort()))
	setenv("PN_PUYOPUYOTETRIS_FRIENDS_GRPC_API_KEY", cfg.FriendsGRPCKey)
	setenv("PN_PUYOPUYOTETRIS_FRIENDS_GRPC_HOST", hostOf(cfg.FriendsGRPCAddr))
	setenv("PN_PUYOPUYOTETRIS_FRIENDS_GRPC_PORT", portOf(cfg.FriendsGRPCAddr))
	setenv("PN_PUYOPUYOTETRIS_POSTGRES_URI", cfg.DatabaseURL)
	setenv("PN_PUYOPUYOTETRIS_SECURE_SERVER_HOST", cfg.SecureHost)
	setenv("PN_PUYOPUYOTETRIS_SECURE_SERVER_PORT", strconv.Itoa(cfg.SecurePort()))
	initialize()
	if nexhost.CoreStorage(nexhost.CoreDataStoreStore) {
		s, err := nexhost.NewCoreDataStore(cfg, nexhost.CoreTitle{
			Key: "puyo-puyo-tetris", Name: "Puyo Puyo Tetris", Network: "wiiu",
		}, 0, globals.GetUserFriendPIDs)
		if err != nil {
			return fmt.Errorf("NEX_CORE_STORAGE=datastore: %w", err)
		}
		globals.CoreDataStore = s
	}
	coreRankings, rankingsSrc, err := nexhost.ScoreboardRankings(cfg, nexhost.CoreTitle{
		Key: "puyo-puyo-tetris", Name: "Puyo Puyo Tetris", Network: "wiiu", Kind: "score",
	}, globals.Postgres)
	if err != nil {
		return err
	}
	globals.CoreRankings = coreRankings
	nexhost.ServeRankings(rankingsSrc)
	run()
	return nil
}

func setenv(name, value string) {
	if value != "" && os.Getenv(name) == "" {
		_ = os.Setenv(name, value)
	}
}

func hostOf(addr string) string {
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		return addr[:i]
	}
	return addr
}

func portOf(addr string) string {
	if i := strings.LastIndex(addr, ":"); i >= 0 {
		return addr[i+1:]
	}
	return ""
}

var _ = strconv.Itoa
