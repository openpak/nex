package nex

import (
	"net"

	"github.com/lxzan/gws"
)

type streamSender interface {
	SendFrame(data []byte) error
}

// SocketConnection represents a single open socket.
// A single socket may have many PRUDP connections open on it.
type SocketConnection struct {
	Server              *PRUDPServer // * PRUDP server the socket is connected to
	Address             net.Addr     // * Sockets address
	WebSocketConnection *gws.Conn    // * Only used in PRUDPLite
	stream              streamSender // * Sniffed PRUDPLite stream (WebSocket-framed or bare TCP/TLS)
}

// NewSocketConnection creates a new SocketConnection
func NewSocketConnection(server *PRUDPServer, address net.Addr, webSocketConnection *gws.Conn) *SocketConnection {
	return &SocketConnection{
		Server:              server,
		Address:             address,
		WebSocketConnection: webSocketConnection,
	}
}

func newStreamSocketConnection(server *PRUDPServer, address net.Addr, stream streamSender) *SocketConnection {
	return &SocketConnection{
		Server:  server,
		Address: address,
		stream:  stream,
	}
}
