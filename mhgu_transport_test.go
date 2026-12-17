package nexhost

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	nex "github.com/PretendoNetwork/nex-go/v2"
	"github.com/PretendoNetwork/nex-go/v2/constants"
	"github.com/PretendoNetwork/nex-go/v2/types"
	ticket_granting "github.com/PretendoNetwork/nex-protocols-go/v2/ticket-granting"
	ticket_granting_types "github.com/PretendoNetwork/nex-protocols-go/v2/ticket-granting/types"
)

func testSelfSignedTLSConfig(t *testing.T) *tls.Config {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "g2896bd04-lp1.s.n.srv.nintendo.net"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"g2896bd04-lp1.s.n.srv.nintendo.net"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	}
}

func makeMHGUAuthPacket(t *testing.T, server *nex.PRUDPServer, pType uint16, flags uint16, seq uint16, payload []byte) []byte {
	t.Helper()
	var opts []byte
	if pType == constants.SynPacket || pType == constants.ConnectPacket {
		opts = append(opts, 0, 4, 1, 0, 0, 0) // minorVersion=1, supportedFunctions=0
		if pType == constants.ConnectPacket {
			opts = append(opts, 0x80, 16)
			opts = append(opts, make([]byte, 16)...)
		}
	}
	out := make([]byte, 0, 12+len(opts)+len(payload))
	out = append(out, 0x80, uint8(len(opts)))
	out = binary.LittleEndian.AppendUint16(out, uint16(len(payload)))
	out = append(out, uint8((constants.StreamTypeRVSecure<<4)|constants.StreamTypeRVSecure))
	out = append(out, 15, 1, 0)
	out = binary.LittleEndian.AppendUint16(out, pType|(flags<<4))
	out = binary.LittleEndian.AppendUint16(out, seq)
	out = append(out, opts...)
	out = append(out, payload...)
	_ = server
	return out
}

func makeValidateAndRequestTicketWithParamRMC(t *testing.T, ep *nex.PRUDPEndPoint, token string) []byte {
	t.Helper()
	authInfo := ticket_granting_types.NewAuthenticationInfo()
	authInfo.Token = types.NewString(token)
	authInfo.NGSVersion = types.NewUInt32(4)
	authInfo.TokenType = 1
	authInfo.ServerVersion = types.NewUInt32(40400)

	holder := types.NewDataHolder()
	holder.Object = authInfo

	param := ticket_granting_types.NewValidateAndRequestTicketParam()
	param.PlatformType = types.NewUInt32(3)
	param.Username = types.NewString("0000000000000001")
	param.ExtraData = holder
	param.APIVersionGeneral = types.NewUInt32(40400)

	params := nex.NewByteStreamOut(ep.LibraryVersions(), ep.ByteStreamSettings())
	param.WriteTo(params)

	msg := nex.NewRMCRequest(ep)
	msg.ProtocolID = ticket_granting.ProtocolID
	msg.MethodID = ticket_granting.MethodLoginWithContext
	msg.CallID = 1
	msg.Parameters = params.Bytes()
	return msg.Bytes()
}

func writeClientWSFrame(t *testing.T, w io.Writer, payload []byte) {
	t.Helper()
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	frame := []byte{0x82}
	if len(payload) < 126 {
		frame = append(frame, 0x80|byte(len(payload)))
	} else {
		frame = append(frame, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	}
	frame = append(frame, mask[:]...)
	for i, b := range payload {
		frame = append(frame, b^mask[i%4])
	}
	if _, err := w.Write(frame); err != nil {
		t.Fatal(err)
	}
}

func readServerWSFrame(t *testing.T, r *bufio.Reader) []byte {
	t.Helper()
	var h [2]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		t.Fatal(err)
	}
	if h[0] != 0x82 {
		t.Fatalf("expected server WS binary frame 0x82, got 0x%02x", h[0])
	}
	n := int(h[1] & 0x7F)
	if n == 126 {
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			t.Fatal(err)
		}
		n = int(binary.BigEndian.Uint16(ext[:]))
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		t.Fatal(err)
	}
	return buf
}

func readBareFrame(t *testing.T, r io.Reader) []byte {
	t.Helper()
	head := make([]byte, 12)
	if _, err := io.ReadFull(r, head); err != nil {
		t.Fatal(err)
	}
	if head[0] != 0x80 {
		t.Fatalf("expected PRUDPLite 0x80, got 0x%02x", head[0])
	}
	body := make([]byte, int(head[1])+int(binary.LittleEndian.Uint16(head[2:4])))
	if _, err := io.ReadFull(r, body); err != nil {
		t.Fatal(err)
	}
	return append(head, body...)
}

// TestMHGUAuthLoginAndKerberosV0Ticket verifies that MHGU's hybrid configuration
// (NEX 4.4.0, Kerberos v0, TLS auth over either WebSocket or bare PRUDPLite,
// UDP secure endpoint) completes a full login handshake, returns an unencrypted
// RMC response with a 124-byte Kerberos v0 ticket, and that the secure endpoint
// decrypts the ticket cleanly.
func TestMHGUAuthLoginAndKerberosV0Ticket(t *testing.T) {
	baas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Player{PID: 1800000099, BaasUserID: "mhgu-test", Nickname: "Hunter"})
	}))
	defer baas.Close()

	for _, mode := range []string{"websocket", "bare"} {
		t.Run(mode, func(t *testing.T) {
			cfg := testConfig()
			cfg.Title = "monster-hunter-generations-ultimate"
			cfg.PortBase = 22120
			cfg.Version = "40400"
			cfg.Transport = "websocket"
			cfg.SecureTransport = "udp"
			cfg.SecureHost = "145.241.199.19"
			cfg.InternalURL = baas.URL
			host := New2(t, cfg)
			host.Auth.Server.KerberosTicketVersion = 0
			host.Secure.Server.KerberosTicketVersion = 0

			ln, err := tls.Listen("tcp", "127.0.0.1:0", testSelfSignedTLSConfig(t))
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			go func() { _ = host.authServer.ServeWebSocket(ln) }()

			conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true})
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

			br := bufio.NewReader(conn)
			send := func(b []byte) {
				if mode == "websocket" {
					writeClientWSFrame(t, conn, b)
				} else {
					if _, err := conn.Write(b); err != nil {
						t.Fatal(err)
					}
				}
			}
			recv := func() []byte {
				if mode == "websocket" {
					return readServerWSFrame(t, br)
				}
				return readBareFrame(t, br)
			}

			if mode == "websocket" {
				req := "GET / HTTP/1.1\r\nHost: g2896bd04-lp1.s.n.srv.nintendo.net\r\n" +
					"Upgrade: websocket\r\nConnection: Upgrade\r\n" +
					"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n" +
					"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Protocol: NEX\r\n\r\n"
				if _, err := conn.Write([]byte(req)); err != nil {
					t.Fatal(err)
				}
				resp, err := http.ReadResponse(br, nil)
				if err != nil {
					t.Fatalf("upgrade response: %v", err)
				}
				if resp.StatusCode != http.StatusSwitchingProtocols || resp.Header.Get("Sec-WebSocket-Protocol") != "NEX" {
					t.Fatalf("bad upgrade response: %d proto=%q", resp.StatusCode, resp.Header.Get("Sec-WebSocket-Protocol"))
				}
			}

			// SYN
			send(makeMHGUAuthPacket(t, host.authServer, constants.SynPacket, constants.PacketFlagReliable|constants.PacketFlagNeedsAck|constants.PacketFlagHasSize, 0, nil))
			synAckRaw := recv()
			if synAckRaw[0] != 0x80 {
				t.Fatalf("bad SYN-ACK marker 0x%02x", synAckRaw[0])
			}

			// CONNECT
			send(makeMHGUAuthPacket(t, host.authServer, constants.ConnectPacket, constants.PacketFlagReliable|constants.PacketFlagNeedsAck|constants.PacketFlagHasSize, 1, nil))
			connAckRaw := recv()
			if connAckRaw[0] != 0x80 {
				t.Fatalf("bad CONNECT-ACK marker 0x%02x", connAckRaw[0])
			}

			// DATA: ValidateAndRequestTicketWithParam (method 6, seq=2 after CONNECT seq=1)
			rmcReq := makeValidateAndRequestTicketWithParamRMC(t, host.Auth, "test-baas-id-token")
			send(makeMHGUAuthPacket(t, host.authServer, constants.DataPacket, constants.PacketFlagReliable|constants.PacketFlagNeedsAck, 2, rmcReq))

			var loginPayload []byte
			for i := 0; i < 2; i++ {
				raw := recv()
				pkt, err := nex.NewPRUDPPacketLite(host.authServer, nil, nex.NewByteStreamIn(raw, host.Auth.LibraryVersions(), host.Auth.ByteStreamSettings()))
				if err != nil {
					t.Fatalf("decode response packet %d: %v", i, err)
				}
				if pkt.Type() == constants.DataPacket && !pkt.HasFlag(constants.PacketFlagAck) {
					loginPayload = pkt.Payload()
				}
			}
			if len(loginPayload) == 0 {
				t.Fatal("did not receive login DATA response")
			}

			// Decode plaintext RMC response (proves payload was not RC4-encrypted).
			rmcResp := nex.NewRMCMessage(host.Auth)
			if err := rmcResp.FromBytes(loginPayload); err != nil {
				t.Fatalf("decode plaintext RMC login response: %v", err)
			}
			if !rmcResp.IsSuccess {
				t.Fatalf("login RMC returned error 0x%08x", rmcResp.ErrorCode)
			}

			var res ticket_granting_types.ValidateAndRequestTicketResult
			resStream := nex.NewByteStreamIn(rmcResp.Parameters, host.Auth.LibraryVersions(), host.Auth.ByteStreamSettings())
			if err := res.ExtractFrom(resStream); err != nil {
				t.Fatalf("extract ValidateAndRequestTicketResult: %v", err)
			}
			if uint64(res.SourcePID) != 1800000099 {
				t.Fatalf("SourcePID = %d, want 1800000099", res.SourcePID)
			}
			if got, ok := res.ServiceNodeURL.PortNumber(); !ok || got != 22121 {
				t.Fatalf("ServiceNodeURL port = %d (ok=%v), want 22121", got, ok)
			}
			if len(res.BufResponse) != 124 {
				t.Fatalf("Kerberos v0 ticket len = %d, want 124", len(res.BufResponse))
			}

			// Decrypt client ticket with SourceKey and verify Secure endpoint accepts it.
			sourceKey, err := hex.DecodeString(string(res.SourceKey))
			if err != nil {
				t.Fatalf("decode SourceKey: %v", err)
			}
			decryptedTicket, err := nex.NewKerberosEncryption(sourceKey).Decrypt(res.BufResponse)
			if err != nil {
				t.Fatalf("decrypt client ticket with SourceKey: %v", err)
			}
			ts := nex.NewByteStreamIn(decryptedTicket, host.Secure.LibraryVersions(), host.Secure.ByteStreamSettings())
			sessionKey := ts.ReadBytesNext(32)
			targetPID := types.NewPID(0)
			if err := targetPID.ExtractFrom(ts); err != nil {
				t.Fatalf("extract target PID: %v", err)
			}
			internalTicket := types.NewBuffer(nil)
			if err := internalTicket.ExtractFrom(ts); err != nil {
				t.Fatalf("extract internal ticket: %v", err)
			}

			// Build secure CONNECT checkData encrypted under sessionKey.
			checkStream := nex.NewByteStreamOut(host.Secure.LibraryVersions(), host.Secure.ByteStreamSettings())
			res.SourcePID.WriteTo(checkStream)
			checkStream.WriteUInt32LE(1)          // CID
			checkStream.WriteUInt32LE(0x12345678) // checkValue
			encCheck := nex.NewKerberosEncryption(sessionKey).Encrypt(checkStream.Bytes())

			connectPayload := nex.NewByteStreamOut(host.Secure.LibraryVersions(), host.Secure.ByteStreamSettings())
			internalTicket.WriteTo(connectPayload)
			types.NewBuffer(encCheck).WriteTo(connectPayload)

			gotSessionKey, gotPID, gotCheck, err := host.Secure.ReadKerberosTicket(connectPayload.Bytes())
			if err != nil {
				t.Fatalf("Secure.ReadKerberosTicket failed: %v", err)
			}
			if uint64(gotPID) != 1800000099 || gotCheck != 0x12345678 || len(gotSessionKey) != 32 {
				t.Fatalf("unexpected secure ticket parse: pid=%d check=0x%x keyLen=%d", gotPID, gotCheck, len(gotSessionKey))
			}
		})
	}
}

// buildSwitchStyleTicketParamRMC encodes a TicketGranting 0x0A.0x06 request matching
// Switch NEX 4.x AuthenticationInfo wire framing (u32 TokenType = 4 bytes rather than u8),
// optionally appending PlatformTypeForPlatformPID and arbitrary extra trailing bytes.
func buildSwitchStyleTicketParamRMC(ep *nex.PRUDPEndPoint, token string, platformTypeForPID uint32, extraTrailing []byte) []byte {
	// Inner AuthenticationInfo content: String Token, u32 NGSVersion, u32 TokenType, u32 ServerVersion.
	aiBody := nex.NewByteStreamOut(ep.LibraryVersions(), ep.ByteStreamSettings())
	types.NewString(token).WriteTo(aiBody)
	aiBody.WriteUInt32LE(4)     // NGSVersion
	aiBody.WriteUInt32LE(2)     // TokenType (4 bytes on Switch NEX 4.x)
	aiBody.WriteUInt32LE(40400) // ServerVersion

	// DataHolder buffer = Data header (v0, len=0) + AuthenticationInfo header (v0, len) + aiBody.
	holderBuf := nex.NewByteStreamOut(ep.LibraryVersions(), ep.ByteStreamSettings())
	types.NewData().WriteTo(holderBuf)
	var aiHdr types.Structure
	aiHdr.WriteHeaderTo(holderBuf, uint32(len(aiBody.Bytes())))
	holderBuf.Write(aiBody.Bytes())

	// ValidateAndRequestTicketParam content.
	paramBody := nex.NewByteStreamOut(ep.LibraryVersions(), ep.ByteStreamSettings())
	paramBody.WriteUInt32LE(3) // PlatformType = Switch
	types.NewString("0000000000000001").WriteTo(paramBody)
	types.NewString("AuthenticationInfo").WriteTo(paramBody)
	bufBytes := holderBuf.Bytes()
	paramBody.WriteUInt32LE(uint32(len(bufBytes) + 4))
	paramBody.WriteUInt32LE(uint32(len(bufBytes)))
	paramBody.Write(bufBytes)
	types.NewBool(false).WriteTo(paramBody) // IgnoreAPIVersionCheck
	paramBody.WriteUInt32LE(40400)          // APIVersionGeneral
	paramBody.WriteUInt32LE(0)              // APIVersionCustom
	if platformTypeForPID != 0 {
		paramBody.WriteUInt32LE(platformTypeForPID)
	}
	if len(extraTrailing) > 0 {
		paramBody.Write(extraTrailing)
	}

	params := nex.NewByteStreamOut(ep.LibraryVersions(), ep.ByteStreamSettings())
	var paramHdr types.Structure
	paramHdr.WriteHeaderTo(params, uint32(len(paramBody.Bytes())))
	params.Write(paramBody.Bytes())

	msg := nex.NewRMCRequest(ep)
	msg.ProtocolID = ticket_granting.ProtocolID
	msg.MethodID = ticket_granting.MethodLoginWithContext
	msg.CallID = 1
	msg.Parameters = params.Bytes()
	return msg.Bytes()
}

// TestMHGUAuthSwitchU32TokenTypeAndFallback verifies that Switch NEX 4.x AuthenticationInfo
// payloads carrying a 4-byte TokenType (3 bytes longer than nex-protocols-go's uint8) do not
// trigger Core::InvalidArgument (2306-0111), that PlatformPID is returned when requested, and
// that extra trailing fields still succeed via the tolerant fallback parser.
func TestMHGUAuthSwitchU32TokenTypeAndFallback(t *testing.T) {
	baas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Player{PID: 1800000123, BaasUserID: "mhgu-u32", Nickname: "Hunter"})
	}))
	defer baas.Close()

	cases := []struct {
		name           string
		platformForPID uint32
		extraTrailing  []byte
		wantPlatformID uint64
	}{
		{name: "u32_token_type_no_platform_pid", platformForPID: 0, extraTrailing: nil, wantPlatformID: 0},
		{name: "u32_token_type_with_platform_pid", platformForPID: 3, extraTrailing: nil, wantPlatformID: 1800000123},
		{name: "extra_trailing_bytes_after_platform_pid", platformForPID: 3, extraTrailing: []byte{0xDE, 0xAD}, wantPlatformID: 1800000123},
		{name: "u8_platform_type_switch_triggers_fallback_with_platform_pid", platformForPID: 0, extraTrailing: []byte{0x03}, wantPlatformID: 1800000123},
		{name: "u8_platform_type_zero_triggers_fallback_without_platform_pid", platformForPID: 0, extraTrailing: []byte{0x00}, wantPlatformID: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig()
			cfg.Title = "monster-hunter-generations-ultimate"
			cfg.PortBase = 22120
			cfg.Version = "40400"
			cfg.Transport = "websocket"
			cfg.SecureTransport = "udp"
			cfg.SecureHost = "145.241.199.19"
			cfg.InternalURL = baas.URL
			host := New2(t, cfg)
			host.Auth.Server.KerberosTicketVersion = 0
			host.Secure.Server.KerberosTicketVersion = 0

			ln, err := tls.Listen("tcp", "127.0.0.1:0", testSelfSignedTLSConfig(t))
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			go func() { _ = host.authServer.ServeWebSocket(ln) }()

			conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{InsecureSkipVerify: true})
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			br := bufio.NewReader(conn)

			req := "GET / HTTP/1.1\r\nHost: g2896bd04-lp1.s.n.srv.nintendo.net\r\n" +
				"Upgrade: websocket\r\nConnection: Upgrade\r\n" +
				"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n" +
				"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Protocol: NEX\r\n\r\n"
			if _, err := conn.Write([]byte(req)); err != nil {
				t.Fatal(err)
			}
			if resp, err := http.ReadResponse(br, nil); err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
				t.Fatalf("upgrade failed: err=%v resp=%v", err, resp)
			}

			writeClientWSFrame(t, conn, makeMHGUAuthPacket(t, host.authServer, constants.SynPacket, constants.PacketFlagReliable|constants.PacketFlagNeedsAck|constants.PacketFlagHasSize, 0, nil))
			_ = readServerWSFrame(t, br)
			writeClientWSFrame(t, conn, makeMHGUAuthPacket(t, host.authServer, constants.ConnectPacket, constants.PacketFlagReliable|constants.PacketFlagNeedsAck|constants.PacketFlagHasSize, 1, nil))
			_ = readServerWSFrame(t, br)

			rmcReq := buildSwitchStyleTicketParamRMC(host.Auth, "test-switch-jwt-token", tc.platformForPID, tc.extraTrailing)
			writeClientWSFrame(t, conn, makeMHGUAuthPacket(t, host.authServer, constants.DataPacket, constants.PacketFlagReliable|constants.PacketFlagNeedsAck, 2, rmcReq))

			var loginPayload []byte
			for i := 0; i < 2; i++ {
				raw := readServerWSFrame(t, br)
				pkt, err := nex.NewPRUDPPacketLite(host.authServer, nil, nex.NewByteStreamIn(raw, host.Auth.LibraryVersions(), host.Auth.ByteStreamSettings()))
				if err != nil {
					t.Fatalf("decode packet %d: %v", i, err)
				}
				if pkt.Type() == constants.DataPacket && !pkt.HasFlag(constants.PacketFlagAck) {
					loginPayload = pkt.Payload()
				}
			}

			rmcResp := nex.NewRMCMessage(host.Auth)
			if err := rmcResp.FromBytes(loginPayload); err != nil {
				t.Fatalf("decode RMC response: %v", err)
			}
			if !rmcResp.IsSuccess {
				t.Fatalf("expected login success, got RMC error 0x%08x", rmcResp.ErrorCode)
			}
			var res ticket_granting_types.ValidateAndRequestTicketResult
			resStream := nex.NewByteStreamIn(rmcResp.Parameters, host.Auth.LibraryVersions(), host.Auth.ByteStreamSettings())
			if err := res.ExtractFrom(resStream); err != nil {
				t.Fatalf("extract ValidateAndRequestTicketResult: %v", err)
			}
			if uint64(res.SourcePID) != 1800000123 {
				t.Fatalf("SourcePID = %d, want 1800000123", res.SourcePID)
			}
			if uint64(res.PlatformPID) != tc.wantPlatformID {
				t.Fatalf("PlatformPID = %d, want %d", res.PlatformPID, tc.wantPlatformID)
			}
		})
	}
}

// TestMHGUDualSecureTransportConfig verifies NEX_SECURE_TRANSPORT=dual validates
// in two-listener mode and is rejected in single-listener mode.
func TestMHGUDualSecureTransportConfig(t *testing.T) {
	cfg := testConfig()
	cfg.Transport = "websocket"
	cfg.SecureTransport = "dual"
	cfg.StreamID = 1
	cfg.SecureStreamID = 1
	if err := cfg.validate(); err != nil {
		t.Fatalf("two-listener dual secure transport rejected: %v", err)
	}
	h := New2(t, cfg)
	if got := h.transportName("dual"); got != "ws (TLS at the front proxy) + udp" {
		t.Fatalf("transportName(dual) = %q", got)
	}
	cfg.SecureStreamID = 2
	if err := cfg.validate(); err == nil {
		t.Fatal("single-listener dual secure transport was accepted")
	}
}
