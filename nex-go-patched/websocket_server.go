package nex

import (
	"bufio"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	wsGUID               = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	maxWSMessage         = 1 << 17 // 128 KiB: bounds a single PRUDPLite WebSocket message
	streamSniffTimeout   = 30 * time.Second
	streamReadTimeout    = 120 * time.Second
	streamWriteTimeout   = 10 * time.Second
	maxBarePayloadLength = 65535
)

// WebSocketServer serves PRUDPLite over TCP or TLS, sniffing each connection's
// first bytes so both HTTP/1.1 WebSocket-upgraded clients and bare PRUDPLite
// stream clients receive matching framing on the wire.
type WebSocketServer struct {
	prudpServer *PRUDPServer
}

func (ws *WebSocketServer) listen(port int) {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		panic(err)
	}
	if err := ws.serve(ln); err != nil {
		panic(err)
	}
}

func (ws *WebSocketServer) listenSecure(port int, certFile, keyFile string) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		panic(err)
	}
	ln, err := tls.Listen("tcp", fmt.Sprintf(":%d", port), &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		panic(err)
	}
	if err := ws.serve(ln); err != nil {
		panic(err)
	}
}

func (ws *WebSocketServer) serve(ln net.Listener) error {
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go ws.serveConn(conn)
	}
}

func (ws *WebSocketServer) cleanupAddr(addr net.Addr) {
	if addr == nil {
		return
	}
	want := addr.String()
	ws.prudpServer.Endpoints.Each(func(_ uint8, pep *PRUDPEndPoint) bool {
		connections := make([]*PRUDPConnection, 0)
		pep.Connections.Each(func(_ string, pc *PRUDPConnection) bool {
			if pc.Socket != nil && pc.Socket.Address != nil && pc.Socket.Address.String() == want {
				connections = append(connections, pc)
			}
			return false
		})
		for _, connection := range connections {
			pep.CleanupConnection(connection)
		}
		return false
	})
}

func (ws *WebSocketServer) serveConn(conn net.Conn) {
	defer func() {
		ws.cleanupAddr(conn.RemoteAddr())
		_ = conn.Close()
	}()

	_ = conn.SetReadDeadline(time.Now().Add(streamSniffTimeout))
	br := bufio.NewReader(conn)
	first, err := br.Peek(4)
	if err != nil {
		return
	}

	if string(first) == "GET " {
		ws.serveWebSocketConn(conn, br)
		return
	}
	ws.serveBareConn(conn, br)
}

func (ws *WebSocketServer) serveWebSocketConn(conn net.Conn, br *bufio.Reader) {
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	key := req.Header.Get("Sec-WebSocket-Key")
	if !strings.EqualFold(req.Header.Get("Upgrade"), "websocket") || key == "" {
		_, _ = conn.Write([]byte("HTTP/1.1 400 Bad Request\r\nConnection: close\r\n\r\n"))
		return
	}
	sum := sha1.Sum([]byte(key + wsGUID))
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + base64.StdEncoding.EncodeToString(sum[:]) + "\r\n"
	if proto := req.Header.Get("Sec-WebSocket-Protocol"); proto != "" {
		chosen := strings.TrimSpace(strings.Split(proto, ",")[0])
		if chosen != "" {
			resp += "Sec-WebSocket-Protocol: " + chosen + "\r\n"
		}
	}
	_ = conn.SetWriteDeadline(time.Now().Add(streamWriteTimeout))
	if _, err := conn.Write([]byte(resp + "\r\n")); err != nil {
		return
	}

	stream := &wsFrameStream{conn: conn}
	var assembled []byte
	for {
		_ = conn.SetReadDeadline(time.Now().Add(streamReadTimeout))
		fin, opcode, payload, err := readWSFrame(br)
		if err != nil {
			return
		}
		switch opcode {
		case 0x8: // close
			_ = stream.writeFrame(0x8, nil)
			return
		case 0x9: // ping
			if err := stream.writeFrame(0xA, payload); err != nil {
				return
			}
		case 0xA: // pong
			continue
		case 0x0, 0x1, 0x2:
			if opcode != 0x0 {
				assembled = assembled[:0]
			}
			if len(assembled)+len(payload) > maxWSMessage {
				return
			}
			assembled = append(assembled, payload...)
			if !fin {
				continue
			}
			packetData := append([]byte(nil), assembled...)
			assembled = assembled[:0]
			if err := ws.prudpServer.handleSocketMessageStream(packetData, conn.RemoteAddr(), stream); err != nil {
				logger.Error(logErr(err))
			}
		default:
			return
		}
	}
}

func (ws *WebSocketServer) serveBareConn(conn net.Conn, br *bufio.Reader) {
	stream := &bareFrameStream{conn: conn}
	head := make([]byte, 12)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(streamReadTimeout))
		if _, err := io.ReadFull(br, head); err != nil {
			return
		}
		if head[0] != 0x80 {
			return
		}
		optionsLength := int(head[1])
		payloadLength := int(binary.LittleEndian.Uint16(head[2:4]))
		if payloadLength > maxBarePayloadLength {
			return
		}
		frame := make([]byte, 12+optionsLength+payloadLength)
		copy(frame[:12], head)
		if _, err := io.ReadFull(br, frame[12:]); err != nil {
			return
		}
		if err := ws.prudpServer.handleSocketMessageStream(frame, conn.RemoteAddr(), stream); err != nil {
			logger.Error(logErr(err))
		}
	}
}

func readWSFrame(r *bufio.Reader) (fin bool, opcode byte, payload []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(r, h[:]); err != nil {
		return false, 0, nil, err
	}
	fin = h[0]&0x80 != 0
	opcode = h[0] & 0x0F
	masked := h[1]&0x80 != 0
	length := uint64(h[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err = io.ReadFull(r, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err = io.ReadFull(r, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > maxWSMessage {
		return false, 0, nil, fmt.Errorf("websocket frame too large: %d", length)
	}
	var mask [4]byte
	if masked {
		if _, err = io.ReadFull(r, mask[:]); err != nil {
			return false, 0, nil, err
		}
	}
	payload = make([]byte, length)
	if _, err = io.ReadFull(r, payload); err != nil {
		return false, 0, nil, err
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return fin, opcode, payload, nil
}

type wsFrameStream struct {
	conn net.Conn
	wmu  sync.Mutex
}

func (w *wsFrameStream) SendFrame(data []byte) error {
	return w.writeFrame(0x2, data)
}

func (w *wsFrameStream) writeFrame(opcode byte, p []byte) error {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	frame := make([]byte, 0, 10+len(p))
	frame = append(frame, 0x80|opcode)
	switch {
	case len(p) < 126:
		frame = append(frame, byte(len(p)))
	case len(p) <= 0xFFFF:
		frame = append(frame, 126, byte(len(p)>>8), byte(len(p)))
	default:
		frame = append(frame, 127)
		frame = binary.BigEndian.AppendUint64(frame, uint64(len(p)))
	}
	frame = append(frame, p...)
	_ = w.conn.SetWriteDeadline(time.Now().Add(streamWriteTimeout))
	_, err := w.conn.Write(frame)
	return err
}

type bareFrameStream struct {
	conn net.Conn
	wmu  sync.Mutex
}

func (b *bareFrameStream) SendFrame(data []byte) error {
	b.wmu.Lock()
	defer b.wmu.Unlock()
	_ = b.conn.SetWriteDeadline(time.Now().Add(streamWriteTimeout))
	_, err := b.conn.Write(data)
	return err
}
