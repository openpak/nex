package coredatastore

import (
	"bytes"
	"testing"

	nex "github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/types"
	"github.com/PretendoNetwork/nex-protocols-go/v2/datastore/constants"
	ds "github.com/PretendoNetwork/nex-protocols-go/v2/datastore/types"
)

type v1Packet struct {
	nex.PacketInterface
	conn v1Conn
}
type v1Conn struct {
	nex.ConnectionInterface
	ep  nex.EndpointInterface
	pid types.PID
}

func (p v1Packet) Sender() nex.ConnectionInterface { return p.conn }
func (c v1Conn) PID() types.PID                    { return c.pid }
func (c v1Conn) Endpoint() nex.EndpointInterface   { return c.ep }

func TestV1Transfers(t *testing.T) {
	s, ts, _ := newStore()
	defer ts.bucket.srv.Close()
	s.Cfg.Title, s.Cfg.Network = "mario-kart-7", "3ds"
	server := nex.NewPRUDPServer()
	server.LibraryVersions.SetDefault(nex.NewLibraryVersion(2, 4, 3))
	ep := nex.NewPRUDPEndPoint(1)
	server.BindPRUDPEndPoint(ep)
	packet := v1Packet{conn: v1Conn{ep: ep, pid: 1}}
	body := []byte("private fixture")
	p := ds.NewDataStorePreparePostParamV1()
	p.Size = types.UInt32(len(body))
	p.DataType = 7
	p.Flag = constants.DataFlagNeedCompletion
	p.Permission = permission(uint8(constants.PermissionPrivate), nil)
	p.DelPermission = p.Permission
	if postFromV1(p).PersistenceInitParam.PersistenceSlotID != noPersistenceSlot {
		t.Fatal("unexpected persistent slot")
	}
	msg, ne := s.preparePostV1(nil, packet, 123, p)
	if ne != nil || msg.MethodID != 2 || msg.CallID != 123 {
		t.Fatalf("prepare: %v", ne)
	}
	info := ds.NewDataStoreReqPostInfoV1()
	if err := info.ExtractFrom(nex.NewByteStreamIn(msg.Parameters, ep.LibraryVersions(), ep.ByteStreamSettings())); err != nil {
		t.Fatal(err)
	}
	form := map[string]string{}
	for _, kv := range info.FormFields {
		form[string(kv.Key)] = string(kv.Value)
	}
	if err := upload(string(info.URL), form, body); err != nil {
		t.Fatal(err)
	}
	done := ds.NewDataStoreCompletePostParamV1()
	done.DataID, done.IsSuccess = info.DataID, true
	msg, ne = s.completePostV1(nil, packet, 124, done)
	if ne != nil || msg.MethodID != 3 || msg.CallID != 124 {
		t.Fatalf("complete: %v", ne)
	}
	get := ds.NewDataStorePrepareGetParamV1()
	get.DataID = info.DataID
	msg, ne = s.prepareGetV1(nil, packet, 125, get)
	if ne != nil || msg.MethodID != 1 || msg.CallID != 125 {
		t.Fatalf("get: %v", ne)
	}
	result := ds.NewDataStoreReqGetInfoV1()
	if err := result.ExtractFrom(nex.NewByteStreamIn(msg.Parameters, ep.LibraryVersions(), ep.ByteStreamSettings())); err != nil {
		t.Fatal(err)
	}
	if got, err := download(string(result.URL)); err != nil || !bytes.Equal(body, got) {
		t.Fatalf("download: %v", err)
	}
	packet.conn.pid = 3
	if _, ne := s.prepareGetV1(nil, packet, 126, get); ne == nil {
		t.Fatal("private body visible to another player")
	}
	oversized := ds.NewDataStoreReqPostInfo()
	oversized.DataID = 1 << 32
	if _, ne := postInfoV1(oversized); ne == nil {
		t.Fatal("truncated object id")
	}
}
