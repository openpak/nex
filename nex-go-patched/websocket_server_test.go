package nex

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/PretendoNetwork/nex-go/v2/constants"
)

func buildTestLiteSyn(streamID uint8, minor uint32) []byte {
	s := NewPRUDPServer()
	p, _ := NewPRUDPPacketLite(s, nil, nil)
	p.SetType(constants.SynPacket)
	p.AddFlag(constants.PacketFlagReliable)
	p.AddFlag(constants.PacketFlagNeedsAck)
	p.AddFlag(constants.PacketFlagHasSize)
	p.SetSourceVirtualPortStreamType(constants.StreamTypeRVSecure)
	p.SetSourceVirtualPortStreamID(15)
	p.SetDestinationVirtualPortStreamType(constants.StreamTypeRVSecure)
	p.SetDestinationVirtualPortStreamID(streamID)
	p.minorVersion = minor
	return p.Bytes()
}

func buildTestLiteConnect(streamID uint8, minor uint32) []byte {
	s := NewPRUDPServer()
	p, _ := NewPRUDPPacketLite(s, nil, nil)
	p.SetType(constants.ConnectPacket)
	p.AddFlag(constants.PacketFlagReliable)
	p.AddFlag(constants.PacketFlagNeedsAck)
	p.AddFlag(constants.PacketFlagHasSize)
	p.SetSourceVirtualPortStreamType(constants.StreamTypeRVSecure)
	p.SetSourceVirtualPortStreamID(15)
	p.SetDestinationVirtualPortStreamType(constants.StreamTypeRVSecure)
	p.SetDestinationVirtualPortStreamID(streamID)
	p.SetSequenceID(1)
	p.minorVersion = minor
	p.liteSignature = make([]byte, 16)
	return p.Bytes()
}

func buildTestLiteData(streamID uint8, seq uint16, payload []byte) []byte {
	s := NewPRUDPServer()
	p, _ := NewPRUDPPacketLite(s, nil, nil)
	p.SetType(constants.DataPacket)
	p.AddFlag(constants.PacketFlagReliable)
	p.AddFlag(constants.PacketFlagNeedsAck)
	p.SetSourceVirtualPortStreamType(constants.StreamTypeRVSecure)
	p.SetSourceVirtualPortStreamID(15)
	p.SetDestinationVirtualPortStreamType(constants.StreamTypeRVSecure)
	p.SetDestinationVirtualPortStreamID(streamID)
	p.SetSequenceID(seq)
	p.SetPayload(payload)
	return p.Bytes()
}

func writeMaskedWSBinary(t *testing.T, w io.Writer, payload []byte) {
	t.Helper()
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		t.Fatal(err)
	}
	frame := []byte{0x82}
	switch {
	case len(payload) < 126:
		frame = append(frame, 0x80|byte(len(payload)))
	case len(payload) <= 0xFFFF:
		frame = append(frame, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	default:
		t.Fatalf("payload too large: %d", len(payload))
	}
	frame = append(frame, mask[:]...)
	masked := make([]byte, len(payload))
	for i, b := range payload {
		masked[i] = b ^ mask[i%4]
	}
	frame = append(frame, masked...)
	if _, err := w.Write(frame); err != nil {
		t.Fatalf("write ws frame: %v", err)
	}
}

func readServerWSBinary(t *testing.T, r *bufio.Reader) []byte {
	t.Helper()
	fin, opcode, payload, err := readWSFrame(r)
	if err != nil {
		t.Fatalf("read server ws frame: %v", err)
	}
	if !fin || opcode != 0x2 {
		t.Fatalf("expected final binary WS frame (fin=true, opcode=2), got fin=%v opcode=0x%x (raw unframed write?)", fin, opcode)
	}
	return payload
}

func readBareLiteFrame(t *testing.T, r io.Reader) []byte {
	t.Helper()
	head := make([]byte, 12)
	if _, err := io.ReadFull(r, head); err != nil {
		t.Fatalf("read bare header: %v", err)
	}
	if head[0] != 0x80 {
		t.Fatalf("expected PRUDPLite marker 0x80, got 0x%02x", head[0])
	}
	optLen := int(head[1])
	payLen := int(binary.LittleEndian.Uint16(head[2:4]))
	frame := make([]byte, 12+optLen+payLen)
	copy(frame[:12], head)
	if _, err := io.ReadFull(r, frame[12:]); err != nil {
		t.Fatalf("read bare body: %v", err)
	}
	return frame
}

func startTestLiteEchoServer(t *testing.T) (*PRUDPServer, net.Listener, []byte) {
	t.Helper()
	srv := NewPRUDPServer()
	ep := NewPRUDPEndPoint(1)
	srv.BindPRUDPEndPoint(ep)

	wantReply := []byte("plaintext-rmc-response-no-rc4")
	ep.OnData(func(packet PacketInterface) {
		in := packet.(PRUDPPacketInterface)
		resp, _ := NewPRUDPPacketLite(srv, in.Sender().(*PRUDPConnection), nil)
		resp.SetType(constants.DataPacket)
		resp.AddFlag(constants.PacketFlagReliable)
		resp.AddFlag(constants.PacketFlagNeedsAck)
		resp.SetSourceVirtualPortStreamType(in.DestinationVirtualPortStreamType())
		resp.SetSourceVirtualPortStreamID(in.DestinationVirtualPortStreamID())
		resp.SetDestinationVirtualPortStreamType(in.SourceVirtualPortStreamType())
		resp.SetDestinationVirtualPortStreamID(in.SourceVirtualPortStreamID())
		resp.SetPayload(wantReply)
		ep.Send(resp)
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.ServeWebSocket(ln) }()
	t.Cleanup(func() { _ = ln.Close() })
	return srv, ln, wantReply
}

func TestPRUDPLiteWebSocketFramedAndPlaintextData(t *testing.T) {
	srv, ln, wantReply := startTestLiteEchoServer(t)

	conn, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	req := "GET / HTTP/1.1\r\n" +
		"Host: g2896bd04-lp1.s.n.srv.nintendo.net\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Protocol: NEX\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("read upgrade response: %v", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("upgrade status = %d, want 101", resp.StatusCode)
	}
	if got := resp.Header.Get("Sec-WebSocket-Protocol"); got != "NEX" {
		t.Fatalf("Sec-WebSocket-Protocol = %q, want NEX", got)
	}

	// SYN -> must arrive back inside a valid WS binary frame with negotiated minorVersion.
	writeMaskedWSBinary(t, conn, buildTestLiteSyn(1, 2))
	synAckBytes := readServerWSBinary(t, br)
	synAck, err := NewPRUDPPacketLite(srv, nil, NewByteStreamIn(synAckBytes, srv.LibraryVersions, srv.ByteStreamSettings))
	if err != nil {
		t.Fatalf("decode SYN-ACK: %v", err)
	}
	if synAck.Type() != constants.SynPacket || !synAck.HasFlag(constants.PacketFlagAck) || !synAck.HasFlag(constants.PacketFlagHasSize) {
		t.Fatalf("unexpected SYN-ACK type=%d flags=0x%x", synAck.Type(), synAck.Flags())
	}
	if synAck.minorVersion != 2 {
		t.Fatalf("SYN-ACK minorVersion = %d, want 2", synAck.minorVersion)
	}
	if len(synAck.GetConnectionSignature()) != 16 {
		t.Fatalf("SYN-ACK connection signature len = %d, want 16", len(synAck.GetConnectionSignature()))
	}

	// CONNECT -> CONNECT-ACK
	writeMaskedWSBinary(t, conn, buildTestLiteConnect(1, 2))
	connAckBytes := readServerWSBinary(t, br)
	connAck, err := NewPRUDPPacketLite(srv, nil, NewByteStreamIn(connAckBytes, srv.LibraryVersions, srv.ByteStreamSettings))
	if err != nil {
		t.Fatalf("decode CONNECT-ACK: %v", err)
	}
	if connAck.Type() != constants.ConnectPacket || !connAck.HasFlag(constants.PacketFlagAck) || !connAck.HasFlag(constants.PacketFlagHasSize) {
		t.Fatalf("unexpected CONNECT-ACK type=%d flags=0x%x", connAck.Type(), connAck.Flags())
	}
	if connAck.minorVersion != 2 {
		t.Fatalf("CONNECT-ACK minorVersion = %d, want 2", connAck.minorVersion)
	}

	// Reliable DATA (seq=2, first DATA after CONNECT seq=1) -> server sends DATA ACK + reliable DATA reply with UNENCRYPTED payload.
	dummyRMC := []byte{
		0x09, 0x00, 0x00, 0x00, // RMC length = 9
		0x8A,                   // request flag (0x80) | protocol 0x0A
		0x01, 0x00, 0x00, 0x00, // callID = 1
		0x01, 0x00, 0x00, 0x00, // methodID = 1
	}
	writeMaskedWSBinary(t, conn, buildTestLiteData(1, 2, dummyRMC))

	var gotData []byte
	for i := 0; i < 2; i++ {
		frame := readServerWSBinary(t, br)
		pkt, err := NewPRUDPPacketLite(srv, nil, NewByteStreamIn(frame, srv.LibraryVersions, srv.ByteStreamSettings))
		if err != nil {
			t.Fatalf("decode server packet %d: %v", i, err)
		}
		if pkt.Type() == constants.DataPacket && !pkt.HasFlag(constants.PacketFlagAck) {
			gotData = pkt.Payload()
		}
	}
	if !bytes.Equal(gotData, wantReply) {
		t.Fatalf("PRUDPLite reliable DATA payload = %x (%q), want plaintext %x (%q)", gotData, string(gotData), wantReply, string(wantReply))
	}
}

func TestPRUDPLiteBareStreamAndPlaintextData(t *testing.T) {
	srv, ln, wantReply := startTestLiteEchoServer(t)

	conn, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	if _, err := conn.Write(buildTestLiteSyn(1, 1)); err != nil {
		t.Fatal(err)
	}
	synAckBytes := readBareLiteFrame(t, conn)
	synAck, err := NewPRUDPPacketLite(srv, nil, NewByteStreamIn(synAckBytes, srv.LibraryVersions, srv.ByteStreamSettings))
	if err != nil {
		t.Fatalf("decode bare SYN-ACK: %v", err)
	}
	if synAck.Type() != constants.SynPacket || !synAck.HasFlag(constants.PacketFlagAck) {
		t.Fatalf("unexpected bare SYN-ACK type=%d flags=0x%x", synAck.Type(), synAck.Flags())
	}

	if _, err := conn.Write(buildTestLiteConnect(1, 1)); err != nil {
		t.Fatal(err)
	}
	connAckBytes := readBareLiteFrame(t, conn)
	connAck, err := NewPRUDPPacketLite(srv, nil, NewByteStreamIn(connAckBytes, srv.LibraryVersions, srv.ByteStreamSettings))
	if err != nil {
		t.Fatalf("decode bare CONNECT-ACK: %v", err)
	}
	if connAck.Type() != constants.ConnectPacket || !connAck.HasFlag(constants.PacketFlagAck) {
		t.Fatalf("unexpected bare CONNECT-ACK type=%d flags=0x%x", connAck.Type(), connAck.Flags())
	}

	dummyRMC := []byte{
		0x09, 0x00, 0x00, 0x00,
		0x8A,
		0x01, 0x00, 0x00, 0x00,
		0x01, 0x00, 0x00, 0x00,
	}
	if _, err := conn.Write(buildTestLiteData(1, 2, dummyRMC)); err != nil {
		t.Fatal(err)
	}

	var gotData []byte
	for i := 0; i < 2; i++ {
		frame := readBareLiteFrame(t, conn)
		pkt, err := NewPRUDPPacketLite(srv, nil, NewByteStreamIn(frame, srv.LibraryVersions, srv.ByteStreamSettings))
		if err != nil {
			t.Fatalf("decode bare server packet %d: %v", i, err)
		}
		if pkt.Type() == constants.DataPacket && !pkt.HasFlag(constants.PacketFlagAck) {
			gotData = pkt.Payload()
		}
	}
	if !bytes.Equal(gotData, wantReply) {
		t.Fatalf("bare PRUDPLite reliable DATA payload = %x, want plaintext %x", gotData, wantReply)
	}
}

func TestPRUDPLiteConnectionSignatureIPv6(t *testing.T) {
	srv := NewPRUDPServer()
	srv.initPRUDPv1ConnectionSignatureKey()
	pkt, _ := NewPRUDPPacketLite(srv, nil, nil)

	sigA, err := pkt.CalculateConnectionSignature(&net.TCPAddr{IP: net.ParseIP("::1"), Port: 4444})
	if err != nil {
		t.Fatalf("IPv6 CalculateConnectionSignature failed: %v", err)
	}
	sigB, err := pkt.CalculateConnectionSignature(&net.TCPAddr{IP: net.ParseIP("2001:db8::1"), Port: 4444})
	if err != nil {
		t.Fatalf("IPv6 CalculateConnectionSignature failed: %v", err)
	}
	if len(sigA) != 16 || len(sigB) != 16 {
		t.Fatalf("unexpected signature lengths %d, %d", len(sigA), len(sigB))
	}
	if bytes.Equal(sigA, sigB) {
		t.Fatal("distinct IPv6 addresses produced identical connection signatures")
	}
}
