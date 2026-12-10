// Package sasrtwiiu is Sonic & All-Stars Racing Transformed (Wii U) on the shared NEX host, adapted from Pretendo's
// sonic-all-stars-racing-transformed-wiiu server (AGPL-3.0; history merged here). The server code is upstream's:
// it builds its own authentication and secure PRUDP servers over UDP and logs consoles in
// through the account server (nn-account) over gRPC, so it is a Run-shaped title.
//
// Run translates the host Config into the PN_* environment upstream reads, then calls
// upstream's former init() and main(). Variables outside the Config pass through the
// environment untouched; see README.md.
package sasrtwiiu

import (
	"os"
	"strconv"
	"strings"

	nexhost "github.com/openpak/nex"
	"github.com/openpak/nex/titles/sonic-all-stars-racing-transformed-wiiu/globals"
)

// Title is this game's entry in the shared NEX host.
var Title = nexhost.Title{Name: "sonic-all-stars-racing-transformed-wiiu", Defaults: defaults, Run: Run}

func defaults(c *nexhost.Config) { c.Transport = "udp" }

// Run maps the Config onto upstream's environment, then starts upstream's servers.
func Run(cfg nexhost.Config) error {
	setenv("NEX_ACCESS_KEY", cfg.AccessKey)
	// Rewards: count online sessions (two players sharing a gathering for 3 minutes).
	nexhost.WatchSessions(cfg, "game_sessions.sonic-all-stars-racing-transformed-wiiu", "wiiu")
	setenv("PN_SASRTWIIU_ACCOUNT_GRPC_API_KEY", cfg.AccountGRPCKey)
	setenv("PN_SASRTWIIU_ACCOUNT_GRPC_HOST", hostOf(cfg.AccountGRPCAddr))
	setenv("PN_SASRTWIIU_ACCOUNT_GRPC_PORT", portOf(cfg.AccountGRPCAddr))
	setenv("PN_SASRTWIIU_AUTHENTICATION_SERVER_PORT", strconv.Itoa(cfg.AuthPort()))
	setenv("PN_SASRTWIIU_FRIENDS_GRPC_API_KEY", cfg.FriendsGRPCKey)
	setenv("PN_SASRTWIIU_FRIENDS_GRPC_HOST", hostOf(cfg.FriendsGRPCAddr))
	setenv("PN_SASRTWIIU_FRIENDS_GRPC_PORT", portOf(cfg.FriendsGRPCAddr))
	setenv("PN_SASRTWIIU_POSTGRES_URI", cfg.DatabaseURL)
	setenv("PN_SASRTWIIU_SECURE_SERVER_HOST", cfg.SecureHost)
	setenv("PN_SASRTWIIU_SECURE_SERVER_PORT", strconv.Itoa(cfg.SecurePort()))
	initialize()
	coreRankings, rankingsSrc, err := nexhost.ScoreboardRankings(cfg, nexhost.CoreTitle{
		Key: "sonic-all-stars-racing-transformed-wiiu", Name: "Sonic & All-Stars Racing Transformed", Network: "wiiu", Kind: "score",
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
