// SPDX-License-Identifier: AGPL-3.0-only
package natstats

import (
	"encoding/json"
	"io"
	"net/netip"
	"os"
	"strings"
	"time"

	nex "github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	nat "github.com/PretendoNetwork/nex-protocols-go/v2/nat-traversal"
)

// A single title may point method 6 at a private test listener. Keep the
// upstream handler unless every setting is explicit and valid.
type descriptor struct {
	Title   string `json:"title"`
	Mode    int32  `json:"mode"`
	Address string `json:"address"`
	Port    uint16 `json:"port"`
	Kind    int32  `json:"address_type"`
	Server  uint32 `json:"game_server_id"`
}

func parseProbe(title, raw string) (descriptor, bool) {
	var d descriptor
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if title == "" || decoder.Decode(&d) != nil || decoder.Decode(new(any)) != io.EOF || title != d.Title || d.Mode == 0 || d.Port < 1024 || d.Server == 0 {
		return descriptor{}, false
	}
	ip, err := netip.ParseAddr(d.Address)
	return d, err == nil && ip.Is4() && (ip.IsPrivate() || ip.IsLoopback())
}

func installProbe(p nat.Interface) {
	d, enabled := parseProbe(os.Getenv("NEX_TITLE"), os.Getenv("NEX_NATIVE_PROBE"))
	if !enabled {
		return
	}
	until := time.Now().Add(10 * time.Minute)
	p.SetHandlerGetRelaySignatureKey(func(err error, packet nex.PacketInterface, call uint32) (*nex.RMCMessage, *nex.Error) {
		if err != nil || packet == nil || packet.Sender() == nil {
			return nil, nex.NewError(nex.ResultCodes.Core.InvalidArgument, "invalid relay request")
		}
		ep := packet.Sender().Endpoint()
		current := d
		if !time.Now().Before(until) {
			current = descriptor{}
		}
		requests.Add(1)
		return current.reply(ep, call), nil
	})
}

func (d descriptor) reply(ep nex.EndpointInterface, call uint32) *nex.RMCMessage {
	out := nex.NewByteStreamOut(ep.LibraryVersions(), ep.ByteStreamSettings())
	types.NewInt32(d.Mode).WriteTo(out)
	types.NewDateTime(0).Now().WriteTo(out)
	types.NewString(d.Address).WriteTo(out)
	types.NewUInt16(d.Port).WriteTo(out)
	types.NewInt32(d.Kind).WriteTo(out)
	types.NewUInt32(d.Server).WriteTo(out)
	msg := nex.NewRMCSuccess(ep, out.Bytes())
	msg.ProtocolID = nat.ProtocolID
	msg.MethodID = nat.MethodGetRelaySignatureKey
	msg.CallID = call
	return msg
}
