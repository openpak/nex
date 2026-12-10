// Package pikmin3 is Pikmin 3 (Wii U) on the shared NEX host, adapted from Pretendo's
// pikmin-3 server (AGPL-3.0; history merged here). The server code is upstream's:
// it builds its own authentication and secure PRUDP servers over UDP and logs consoles in
// through the account server (nn-account) over gRPC, so it is a Run-shaped title.
//
// Run translates the host Config into the PN_* environment upstream reads, then calls
// upstream's former init() and main(). Variables outside the Config (AES keys, S3, local
// auth) pass through the environment untouched; see README.md.
package pikmin3

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	nexhost "github.com/openpak/nex"
	"github.com/openpak/nex/internal/rankingsapi"
	"github.com/openpak/nex/titles/pikmin-3/database"
	"github.com/openpak/nex/titles/pikmin-3/globals"
)

// Title is this game's entry in the shared NEX host.
var Title = nexhost.Title{Name: "pikmin-3", Defaults: defaults, Run: Run}

func defaults(c *nexhost.Config) { c.Transport = "udp" }

// Run maps the Config onto upstream's environment, then starts upstream's servers.
func Run(cfg nexhost.Config) error {
	setenv("NEX_ACCESS_KEY", cfg.AccessKey)
	setenv("PN_PIKMIN3_ACCOUNT_GRPC_API_KEY", cfg.AccountGRPCKey)
	setenv("PN_PIKMIN3_ACCOUNT_GRPC_HOST", hostOf(cfg.AccountGRPCAddr))
	setenv("PN_PIKMIN3_ACCOUNT_GRPC_PORT", portOf(cfg.AccountGRPCAddr))
	setenv("PN_PIKMIN3_AUTHENTICATION_SERVER_PORT", strconv.Itoa(cfg.AuthPort()))
	setenv("PN_PIKMIN3_POSTGRES_URI", cfg.DatabaseURL)
	setenv("PN_PIKMIN3_SECURE_SERVER_HOST", cfg.SecureHost)
	setenv("PN_PIKMIN3_SECURE_SERVER_PORT", strconv.Itoa(cfg.SecurePort()))
	initialize()
	var rankingsSrc rankingsapi.Source = Rankings{Store: database.Board}
	if nexhost.CoreStorage(nexhost.CoreRankingsStore) {
		s, err := nexhost.NewCoreRankings(cfg, nexhost.CoreTitle{
			Key: "pikmin-3", Name: "Pikmin 3", Network: "wiiu", Kind: "score",
		}, database.Postgres)
		if err != nil {
			return fmt.Errorf("NEX_CORE_STORAGE=rankings: %w", err)
		}
		globals.CoreRankings = s
		rankingsSrc = s
	}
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
