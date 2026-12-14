//go:build splatoon_fixture

package nex

import (
	"net"
	"sync"
	"testing"
	"time"

	nexgo "github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	common "github.com/PretendoNetwork/nex-protocols-common-go/v2/globals"
	dbjoin "github.com/PretendoNetwork/nex-protocols-common-go/v2/matchmake-extension/database"
	mm "github.com/PretendoNetwork/nex-protocols-go/v2/match-making/types"
	notifications "github.com/PretendoNetwork/nex-protocols-go/v2/notifications"
	eventcodes "github.com/PretendoNetwork/nex-protocols-go/v2/notifications/constants"
	events "github.com/PretendoNetwork/nex-protocols-go/v2/notifications/types"
	"github.com/PretendoNetwork/plogger-go"
	"github.com/openpak/nex/titles/splatoon/globals"
)

func TestOpposingPartiesAndRematch(t *testing.T) {
	db := testDB(t)
	// testDB resets the matchmaking tables. The join code also records tracking rows.
	_, err := db.Exec(`
 ALTER TABLE matchmaking.gatherings ADD owner_pid bigint, ADD max_participants integer, ADD flags bigint;
 CREATE TABLE matchmaking.join_messages(gathering_id bigint, pid bigint, message text, PRIMARY KEY(gathering_id,pid));
 CREATE SCHEMA IF NOT EXISTS tracking;
 CREATE TABLE IF NOT EXISTS tracking.join_gathering(date timestamp, source_pid bigint, gathering_id bigint, new_participants numeric[], total_participants numeric[]);
 INSERT INTO matchmaking.gatherings(id,type,participants,owner_pid,max_participants,flags)
 VALUES(254,'MatchmakeSession','{}',1,8,1024);
 INSERT INTO matchmaking.matchmake_sessions VALUES(254,12,false);`)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := nexgo.NewPRUDPEndPoint(1)
	server := nexgo.NewPRUDPServer()
	server.LibraryVersions, server.ByteStreamSettings = streams()
	server.BindPRUDPEndPoint(endpoint)
	manager := &common.MatchmakingManager{Database: db, Endpoint: endpoint, Mutex: &sync.RWMutex{}}
	old, logger := globals.MatchmakingManager, globals.Logger
	globals.MatchmakingManager, globals.Logger = manager, plogger.NewLogger()
	t.Cleanup(func() { globals.MatchmakingManager, globals.Logger = old, logger })
	listen := func() *net.UDPConn {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	sender := listen()
	endpoint.DefaultStreamSettings.InitialRTT = 30000 // avoid retries while checking the ordered events
	var peers [9]*net.UDPConn
	clients := make([]*nexgo.PRUDPConnection, 9)
	for i := range clients {
		peers[i] = listen()
		clients[i] = nexgo.NewLoopbackPeer(endpoint, sender, peers[i])
		t.Cleanup(clients[i].SlidingWindow(0).TimeoutManager.Stop)
		clients[i].SetPID(types.PID(i + 1))
	}
	// Flag 0x400 asks for a participation event for every joining player.
	checkJoin := func(first, total int) {
		t.Helper()
		for i, peer := range peers[:total] {
			peer.SetReadDeadline(time.Now().Add(2 * time.Second))
			read := func() events.NotificationEvent {
				t.Helper()
				var buf [2048]byte
				n, addr, err := peer.ReadFromUDP(buf[:])
				if err != nil || addr.String() != sender.LocalAddr().String() {
					t.Fatalf("peer %d: %v", i+1, err)
				}
				c := clients[i]
				packet, err := nexgo.NewPRUDPPacketV0(server, c, nexgo.NewByteStreamIn(buf[:n], server.LibraryVersions, server.ByteStreamSettings))
				if err != nil {
					t.Fatal(err)
				}
				c.SlidingWindow(0).TimeoutManager.AcknowledgePacket(packet.SequenceID())
				payload, err := c.StreamSettings.EncryptionAlgorithm.Decrypt(packet.Payload())
				if err != nil {
					t.Fatal(err)
				}
				msg := nexgo.NewRMCMessage(endpoint)
				if err := msg.FromBytes(payload); err != nil || msg.ProtocolID != notifications.ProtocolID || msg.MethodID != notifications.MethodProcessNotificationEvent {
					t.Fatalf("notification: %v", err)
				}
				event := events.NewNotificationEvent()
				if err := event.ExtractFrom(nexgo.NewByteStreamIn(msg.Parameters, server.LibraryVersions, server.ByteStreamSettings)); err != nil {
					t.Fatal(err)
				}
				if event.Param1 != 254 || int(event.PIDSource) != first {
					t.Fatalf("unexpected source: %+v", event)
				}
				return event
			}
			if i+1 > first {
				event := read()
				if event.Type != eventcodes.NotificationCategoryAddedToGathering.Build() || int(event.Param2) != i+1 {
					t.Fatalf("switch: %+v", event)
				}
			}
			for pid := first; pid <= total; pid++ {
				event := read()
				if event.Type != eventcodes.NotificationCategoryParticipationEvent.Build(eventcodes.ParticipationEventsParticipate) || int(event.Param2) != pid || int(event.Param3) != total {
					t.Fatalf("participation: %+v", event)
				}
			}
		}
	}
	param := mm.NewAutoMatchmakeParam()
	session := &param.SourceMatchmakeSession
	session.ID, session.GameMode = 254, 12
	join := func(i int, extra ...types.PID) (uint32, *nexgo.Error) {
		return dbjoin.JoinMatchmakeSessionWithParticipants(manager, *session, clients[i], extra, "", 0)
	}
	if n, e := join(0, 2, 3, 4); e != nil || n != 4 {
		t.Fatalf("first party %d %v", n, e)
	}
	checkJoin(1, 4)
	packet := new(nexgo.PRUDPPacket)
	packet.SetSender(clients[0])
	onAfterAutoMatchmakeWithParamPostpone(packet, param)
	var open bool
	if err := db.QueryRow("SELECT open_participation FROM matchmaking.matchmake_sessions WHERE id=254").Scan(&open); err != nil || !open {
		t.Fatalf("lobby closed: %v", err)
	}
	if n, e := join(4, 6, 7, 8); e != nil || n != 8 {
		t.Fatalf("second party %d %v", n, e)
	}
	checkJoin(5, 8)
	if _, e := join(8); e == nil || e.ResultCode&0x7fffffff != nexgo.ResultCodes.RendezVous.SessionFull {
		t.Fatalf("ninth join: %v", e)
	}
	var roster string
	if err := db.QueryRow("SELECT participants::text FROM matchmaking.gatherings WHERE id=254").Scan(&roster); err != nil || roster != "{1,2,3,4,5,6,7,8}" {
		t.Fatalf("roster %s %v", roster, err)
	}
	store := festStore{db: db}
	if err := store.setup(); err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 2; round++ {
		for i, c := range clients[:8] {
			p := NewCompetitionRankingUploadScoreParam()
			p.FestID, p.TeamID, p.Score, p.IsFirstUpload = 254, types.UInt8(i/4), types.UInt32(100+round), types.Bool(round == 0)
			if i/4 == round {
				p.TeamScore = 1
			}
			if err := store.record(uint64(c.PID()), p); err != nil {
				t.Fatal(err)
			}
		}
		tally, err := store.tally(254)
		if err != nil || tally.Players != 8 || tally.Votes != [2]uint32{4, 4} || tally.Wins != [2]uint32{4, uint32(round * 4)} {
			t.Fatalf("round %d: %+v %v", round, tally, err)
		}
	}

	// Distinguish the current increment model from an unverified cumulative model.
	// Team 0 keeps its previous 1 on a loss if the client sends a running total.
	for round := 0; round < 2; round++ {
		for i, c := range clients[:8] {
			p := NewCompetitionRankingUploadScoreParam()
			p.FestID, p.TeamID, p.IsFirstUpload = 255, types.UInt8(i/4), types.Bool(round == 0)
			if i/4 == 0 || round == 1 {
				p.TeamScore = 1
			}
			if err := store.record(uint64(c.PID()), p); err != nil {
				t.Fatal(err)
			}
		}
	}
	tally, err := store.tally(255)
	if err != nil || tally.Wins != [2]uint32{8, 4} {
		t.Fatalf("cumulative input under sum semantics: %+v %v", tally, err)
	}
}
