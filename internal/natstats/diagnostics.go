// SPDX-License-Identifier: AGPL-3.0-only
// Package natstats observes the common NAT traversal callbacks. A process
// serves one title. No account IDs, addresses, station URLs or packets persist.
package natstats

import (
	"crypto/subtle"
	"encoding/json"
	"github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	common "github.com/PretendoNetwork/nex-protocols-common-go/v2/nat-traversal"
	nat "github.com/PretendoNetwork/nex-protocols-go/v2/nat-traversal"
	"net/http"
	"os"
	"sync/atomic"
)

var ok, failed, requests, properties atomic.Uint64

func NewCommonProtocol(p nat.Interface) *common.CommonProtocol {
	c := common.NewCommonProtocol(p)
	installProbe(p)
	c.OnAfterReportNATProperties = func(nex.PacketInterface, types.UInt32, types.UInt32, types.UInt32) { properties.Add(1) }
	c.OnAfterGetRelaySignatureKey = func(nex.PacketInterface) { requests.Add(1) }
	c.OnAfterReportNATTraversalResult = func(_ nex.PacketInterface, _ types.UInt32, result types.Bool, _ types.UInt32) { record(bool(result)) }
	c.OnAfterReportNATTraversalResultDetail = func(_ nex.PacketInterface, _ types.UInt32, result types.Bool, _ types.Int32, _ types.UInt32) {
		record(bool(result))
	}
	return c
}
func record(result bool) {
	if result {
		ok.Add(1)
	} else {
		failed.Add(1)
	}
}
func Mount(mux *http.ServeMux, title string) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		key := os.Getenv("NEX_DIAGNOSTICS_KEY")
		if len(key) < 32 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+key)) != 1 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(map[string]any{"title": title, "transport": "nex", "counters": map[string]uint64{"punch_ok": ok.Load(), "punch_failed": failed.Load(), "native_requests": requests.Load(), "properties": properties.Load()}})
	}
	mux.HandleFunc("GET /internal/network", handler)
	listenLocal(handler)
}
