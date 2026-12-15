package nex_match_making

import (
	"net"
	"testing"

	nex "github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	"github.com/openpak/nex/titles/wiiu-chat/globals"
)

func setupChatEndpoint(t *testing.T) (*nex.PRUDPEndPoint, func(uint64) *nex.PRUDPConnection) {
	t.Helper()
	prevSrv := globals.SecureServer
	prevEP := globals.SecureEndpoint
	t.Cleanup(func() {
		globals.SecureServer = prevSrv
		globals.SecureEndpoint = prevEP
	})

	srv := nex.NewPRUDPServer()
	ep := nex.NewPRUDPEndPoint(1)
	ep.Server = srv
	globals.SecureServer = srv
	globals.SecureEndpoint = ep

	attach := func(pid uint64) *nex.PRUDPConnection {
		sock := nex.NewSocketConnection(nil, &net.UDPAddr{IP: net.ParseIP("203.0.113.10"), Port: int(10000 + pid)}, nil)
		conn := nex.NewPRUDPConnection(sock)
		conn.SetPID(types.NewPID(pid))
		conn.ConnectionState = nex.StateConnected
		conn.StationURLs = types.List[types.StationURL]{
			types.NewStationURL("prudp:/address=203.0.113.10;port=10001;type=3;natm=1;natf=1"),
		}
		ep.Connections.Set(string(rune(pid)), conn)
		return conn
	}
	return ep, attach
}

func makeChatPacket(conn *nex.PRUDPConnection) *nex.PRUDPPacketV1 {
	pkt, _ := nex.NewPRUDPPacketV1(globals.SecureServer, conn, nil)
	return pkt
}

func TestUnregisterGatheringOwnership(t *testing.T) {
	_, attach := setupChatEndpoint(t)
	owner := attach(1001)
	stranger := attach(2002)

	ended := make([]types.PID, 0, 1)
	prevEnd := endCall
	endCall = func(caller types.PID) { ended = append(ended, caller) }
	t.Cleanup(func() { endCall = prevEnd })

	if _, nexErr := UnregisterGathering(nil, makeChatPacket(stranger), 1, 1001); nexErr == nil {
		t.Fatalf("expected non-owner UnregisterGathering to fail")
	} else if nexErr.ResultCode != nex.NewError(nex.ResultCodes.RendezVous.PermissionDenied, "").ResultCode {
		t.Fatalf("got error code 0x%x, want PermissionDenied", nexErr.ResultCode)
	}
	if len(ended) != 0 {
		t.Fatalf("EndCall invoked for non-owner: %v", ended)
	}

	if msg, nexErr := UnregisterGathering(nil, makeChatPacket(owner), 2, 1001); nexErr != nil || msg == nil {
		t.Fatalf("expected owner UnregisterGathering to succeed, got msg=%v err=%v", msg, nexErr)
	}
	if len(ended) != 1 || ended[0] != 1001 {
		t.Fatalf("expected EndCall(1001), got %v", ended)
	}
}

func TestGetSessionUrlsAuthAndOfflineCaller(t *testing.T) {
	_, attach := setupChatEndpoint(t)
	caller := attach(1001)
	callee := attach(1002)
	stranger := attach(1003)

	prevCheck := isCallParticipant
	isCallParticipant = func(c, p types.PID) bool {
		return c == 1001 && p == 1002
	}
	t.Cleanup(func() { isCallParticipant = prevCheck })

	// Stranger cannot read caller's StationURLs.
	if _, nexErr := GetSessionUrls(nil, makeChatPacket(stranger), 1, 1001); nexErr == nil {
		t.Fatalf("expected stranger GetSessionUrls to fail")
	} else if nexErr.ResultCode != nex.NewError(nex.ResultCodes.RendezVous.PermissionDenied, "").ResultCode {
		t.Fatalf("got error code 0x%x, want PermissionDenied", nexErr.ResultCode)
	}

	// Active callee succeeds when caller is online.
	if msg, nexErr := GetSessionUrls(nil, makeChatPacket(callee), 2, 1001); nexErr != nil || msg == nil {
		t.Fatalf("expected callee GetSessionUrls to succeed, got msg=%v err=%v", msg, nexErr)
	}

	// Offline caller returns SessionVoid instead of panicking.
	isCallParticipant = func(c, p types.PID) bool { return c == 9999 && p == 1002 }
	if _, nexErr := GetSessionUrls(nil, makeChatPacket(callee), 3, 9999); nexErr == nil {
		t.Fatalf("expected offline caller GetSessionUrls to fail")
	} else if nexErr.ResultCode != nex.NewError(nex.ResultCodes.RendezVous.SessionVoid, "").ResultCode {
		t.Fatalf("got error code 0x%x, want SessionVoid", nexErr.ResultCode)
	}

	// Caller itself succeeds.
	if msg, nexErr := GetSessionUrls(nil, makeChatPacket(caller), 4, 1001); nexErr != nil || msg == nil {
		t.Fatalf("expected caller self GetSessionUrls to succeed, got msg=%v err=%v", msg, nexErr)
	}
}
