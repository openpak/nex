package nex

import (
	"net"
	"os"
	"testing"

	"github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	commonglobals "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
	matchmakingtypes "github.com/PretendoNetwork/nex-protocols-go/v2/match-making/types"
)

func makeMCNATPeer(pid uint64, pubIP, lanIP string, natm, natf uint32) *nex.PRUDPConnection {
	sock := nex.NewSocketConnection(nil, &net.UDPAddr{IP: net.ParseIP(pubIP), Port: 12345}, nil)
	conn := nex.NewPRUDPConnection(sock)
	conn.SetPID(types.NewPID(pid))
	conn.ConnectionState = nex.StateConnected
	conn.StationURLs = types.List[types.StationURL]{
		types.NewStationURL(types.String("prudp:/address=" + lanIP + ";port=10000;type=1;natm=0;natf=0")),
		types.NewStationURL(types.String("prudp:/address=" + pubIP + ";port=12345;type=3;natm=0;natf=0")),
	}
	commonglobals.RecordPeerNAT(conn, natm, natf)
	return conn
}

func TestGameSpecificCanJoinMatchmakeSessionNATGate(t *testing.T) {
	t.Setenv("PN_MINECRAFT_ALLOW_PUBLIC_MATCHMAKING", "1")
	_ = os.Getenv("PN_MINECRAFT_ALLOW_PUBLIC_MATCHMAKING")

	endpoint := nex.NewPRUDPEndPoint(1)
	manager := commonglobals.NewMatchmakingManager(endpoint, nil)

	host := makeMCNATPeer(100, "203.0.113.10", "10.0.0.5", 1, 2) // moderate
	strictJoiner := makeMCNATPeer(200, "198.51.100.20", "192.168.1.5", 2, 2)
	openJoiner := makeMCNATPeer(201, "198.51.100.21", "192.168.1.6", 1, 1)
	defer func() {
		commonglobals.ClearPeerNAT(host)
		commonglobals.ClearPeerNAT(strictJoiner)
		commonglobals.ClearPeerNAT(openJoiner)
	}()

	endpoint.Connections.Set("host", host)
	endpoint.Connections.Set("strict", strictJoiner)
	endpoint.Connections.Set("open", openJoiner)

	session := matchmakingtypes.NewMatchmakeSession()
	session.OpenParticipation = true
	session.Gathering.ID = 77
	session.Gathering.HostPID = host.PID()
	session.Gathering.OwnerPID = host.PID()
	session.Attributes = []types.UInt32{0x30881}

	if err := gameSpecificCanJoinMatchmakeSession(manager, strictJoiner.PID(), session); err == nil {
		t.Fatalf("expected strict joiner to be rejected from moderate host room")
	} else if err.ResultCode != nex.NewError(nex.ResultCodes.RendezVous.SessionVoid, "").ResultCode {
		t.Fatalf("got error code 0x%x, want SessionVoid", err.ResultCode)
	}

	if err := gameSpecificCanJoinMatchmakeSession(manager, openJoiner.PID(), session); err != nil {
		t.Fatalf("expected open joiner to be allowed, got %v", err)
	}
}
