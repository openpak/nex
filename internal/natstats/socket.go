// SPDX-License-Identifier: AGPL-3.0-only
package natstats

import (
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

// The container gets its own private directory. Never share the host's
// health mux (which can include unrelated administrative routes).
func listenLocal(handler http.HandlerFunc) {
	if os.Getenv("NEX_DIAGNOSTICS_SOCKET") != "1" || len(os.Getenv("NEX_DIAGNOSTICS_KEY")) < 32 {
		return
	}
	const path = "/run/openpak-net/counters.sock"
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSocket != 0 {
		if conn, err := net.DialTimeout("unix", path, time.Second); err == nil {
			conn.Close()
			return
		}
		if err := os.Remove(path); err != nil {
			log.Print("cannot clear stale diagnostics socket")
			return
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		log.Print("cannot bind diagnostics socket")
		return
	}
	if os.Chmod(path, 0600) != nil {
		ln.Close()
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /internal/network", handler)
	server := http.Server{Handler: mux, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: 5 * time.Second}
	go func() {
		defer ln.Close()
		if err := server.Serve(ln); err != nil {
			log.Print("diagnostics socket stopped")
		}
	}()
}
