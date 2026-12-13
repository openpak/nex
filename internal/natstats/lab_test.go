package natstats

import (
	"encoding/binary"
	"strings"
	"testing"

	nex "github.com/PretendoNetwork/nex-go/v2"
)

type testEndpoint struct{ nex.EndpointInterface }

func (testEndpoint) LibraryVersions() *nex.LibraryVersions       { return nex.NewLibraryVersions() }
func (testEndpoint) ByteStreamSettings() *nex.ByteStreamSettings { return nex.NewByteStreamSettings() }

func TestProbeScopeAndWire(t *testing.T) {
	raw := `{"title":"lab","mode":7,"address":"127.0.0.1","port":24000,"address_type":2,"game_server_id":1234}`
	for _, bad := range []string{"", raw + "{}", strings.Replace(raw, "127.0.0.1", "203.0.113.1", 1), strings.Replace(raw, "lab", "other", 1)} {
		if _, ok := parseProbe("lab", bad); ok {
			t.Fatal("unexpected lab activation")
		}
	}
	d, ok := parseProbe("lab", raw)
	if !ok {
		t.Fatal("rejected private listener")
	}
	m := d.reply(testEndpoint{}, 78)
	b := m.Parameters
	le := binary.LittleEndian
	if m.CallID != 78 || m.MethodID != 6 || len(b) != 34 || le.Uint32(b) != 7 || le.Uint64(b[4:]) == 0 || string(b[14:24]) != "127.0.0.1\x00" || le.Uint16(b[24:]) != 24000 || le.Uint32(b[26:]) != 2 || le.Uint32(b[30:]) != 1234 {
		t.Fatalf("bad descriptor %x", b)
	}
}
