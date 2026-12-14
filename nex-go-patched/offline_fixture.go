//go:build splatoon_fixture

package nex

import "net"

// NewLoopbackPeer connects an already established synthetic peer to the real
// send path without running the authentication or listener goroutines.
func NewLoopbackPeer(endpoint *PRUDPEndPoint, sender, receiver *net.UDPConn) *PRUDPConnection {
	endpoint.Server.udpSocket = sender
	c := NewPRUDPConnection(NewSocketConnection(endpoint.Server, receiver.LocalAddr(), nil))
	c.endpoint = endpoint
	c.StreamSettings = endpoint.DefaultStreamSettings.Copy()
	c.InitializeSlidingWindows(0)
	c.ConnectionState = StateConnected
	endpoint.Connections.Set(receiver.LocalAddr().String(), c)
	return c
}
