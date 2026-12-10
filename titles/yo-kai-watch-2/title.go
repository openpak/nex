// Package ykw2 is Yo-kai Watch 2 (3DS) on the shared NEX host, adapted from Pretendo's
// yo-kai-watch-2 server (AGPL-3.0; history merged here). The server code is upstream's:
// it builds its own authentication and secure PRUDP servers over UDP and logs consoles in
// through the account server (nn-account) over gRPC, so it is a Run-shaped title.
//
// Run translates the host Config into the PN_* environment upstream reads, then calls
// upstream's former init() and main(). Variables outside the Config pass through the
// environment untouched; see OPENPAK.md.
package ykw2

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	nexhost "github.com/openpak/nex"
	"github.com/openpak/nex/titles/yo-kai-watch-2/globals"
)

// Title is this game's entry in the shared NEX host.
var Title = nexhost.Title{Name: "yo-kai-watch-2", Defaults: defaults, Run: Run}

func defaults(c *nexhost.Config) { c.Transport = "udp" }

// Run maps the Config onto upstream's environment, then starts upstream's servers.
func Run(cfg nexhost.Config) error {
	setenv("NEX_ACCESS_KEY", cfg.AccessKey)
	// Rewards: count online sessions (two players sharing a gathering for 3 minutes).
	nexhost.WatchSessions(cfg, "game_sessions.yo-kai-watch-2", "3ds")
	setenv("PN_YKW2_ACCOUNT_GRPC_API_KEY", cfg.AccountGRPCKey)
	setenv("PN_YKW2_ACCOUNT_GRPC_HOST", hostOf(cfg.AccountGRPCAddr))
	setenv("PN_YKW2_ACCOUNT_GRPC_PORT", portOf(cfg.AccountGRPCAddr))
	setenv("PN_YKW2_AUTHENTICATION_SERVER_PORT", strconv.Itoa(cfg.AuthPort()))
	setenv("PN_YKW2_FRIENDS_GRPC_API_KEY", cfg.FriendsGRPCKey)
	setenv("PN_YKW2_FRIENDS_GRPC_HOST", hostOf(cfg.FriendsGRPCAddr))
	setenv("PN_YKW2_FRIENDS_GRPC_PORT", portOf(cfg.FriendsGRPCAddr))
	setenv("PN_YKW2_POSTGRES_URI", cfg.DatabaseURL)
	setenv("PN_YKW2_SECURE_SERVER_HOST", cfg.SecureHost)
	setenv("PN_YKW2_SECURE_SERVER_PORT", strconv.Itoa(cfg.SecurePort()))
	initialize()
	coreTitle := nexhost.CoreTitle{Key: "yo-kai-watch-2", Name: "Yo-kai Watch 2", Network: "3ds", Kind: "score"}
	if nexhost.CoreStorage(nexhost.CoreMessagingStore) {
		s, err := nexhost.NewCoreMessaging(cfg, coreTitle)
		if err != nil {
			return fmt.Errorf("NEX_CORE_STORAGE=messaging: %w", err)
		}
		globals.CoreMessaging = s
	}
	coreRankings, rankingsSrc, err := nexhost.ScoreboardRankings(cfg, coreTitle, globals.Postgres)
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
