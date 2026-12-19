package engine

import (
	"errors"
	"io"
	"net"
	"sync"
)

// packetConn is a UDP socket in the tunnel for the torrent library. The
// library ends the whole program when a socket it hasn't closed yet stops
// working, as each does when the tunnel goes first. So once the tunnel is
// gone, reading waits until the library closes the socket itself.
type packetConn struct {
	net.PacketConn
	once   sync.Once
	closed chan struct{}
}

func newPacketConn(c net.PacketConn, err error) (net.PacketConn, error) {
	if err != nil {
		return nil, err
	}
	return &packetConn{PacketConn: c, closed: make(chan struct{})}, nil
}

func (c *packetConn) ReadFrom(b []byte) (int, net.Addr, error) {
	n, from, err := c.PacketConn.ReadFrom(b)
	// The tunnel's sockets give EOF once they are closed, and only then.
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		<-c.closed
		return 0, nil, net.ErrClosed
	}
	return n, from, err
}

func (c *packetConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.PacketConn.Close()
}
