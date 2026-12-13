// SPDX-License-Identifier: AGPL-3.0-only
package natstats

import (
	"encoding/json"
	nat "github.com/PretendoNetwork/nex-protocols-go/v2/nat-traversal"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNATResults(t *testing.T) {
	c := NewCommonProtocol(nat.NewProtocol())
	before := ok.Load()
	c.OnAfterReportNATTraversalResult(nil, 123, true, 50)
	c.OnAfterReportNATTraversalResultDetail(nil, 123, false, 9, 100)
	c.OnAfterGetRelaySignatureKey(nil)
	key := strings.Repeat("x", 32)
	t.Setenv("NEX_DIAGNOSTICS_KEY", key)
	m := http.NewServeMux()
	Mount(m, "mario-kart-7")
	r := httptest.NewRequest("GET", "/internal/network", nil)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
	r.Header.Set("Authorization", "Bearer "+key)
	w = httptest.NewRecorder()
	m.ServeHTTP(w, r)
	var data struct{ Counters map[string]uint64 }
	if json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Counters["punch_ok"] != before+1 || data.Counters["punch_failed"] == 0 || data.Counters["native_requests"] == 0 {
		t.Fatal(w.Body.String())
	}
}
