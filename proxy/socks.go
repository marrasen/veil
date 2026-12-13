// Package proxy is a SOCKS5 proxy on the loopback address, for a browser
// to send its connections through Veil's tunnel.
//
// It offers CONNECT only: TCP, which is all a browser needs. It takes
// host names as they are and looks them up through the tunnel, so the
// browser's DNS goes through the VPN as well. While no tunnel is up it
// refuses every request, so a browser set to use it fails rather than
// going out directly.
package proxy

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Dialer opens a connection through the tunnel, or fails if there is
// none.
type Dialer func(ctx context.Context, network, address string) (net.Conn, error)

// Server is a running proxy.
type Server struct {
	l    net.Listener
	dial Dialer
	wg   sync.WaitGroup

	mu    sync.Mutex
	conns map[net.Conn]struct{}

	observe atomic.Pointer[func(Request)]

	// Counters for Stats.
	open, served, failed, up, down atomic.Int64
}

// Stats is how much the proxy has carried since it started.
type Stats struct {
	// Open is the connections carrying data now.
	Open int
	// Served and Failed count the requests that connected and those
	// that didn't.
	Served, Failed int64
	// Up is the bytes sent from programs out through the tunnel, and
	// Down the bytes that came back.
	Up, Down int64
}

// Stats reports the proxy's counters.
func (s *Server) Stats() Stats {
	return Stats{
		Open: int(s.open.Load()), Served: s.served.Load(), Failed: s.failed.Load(),
		Up: s.up.Load(), Down: s.down.Load(),
	}
}

// Request is one connection asked of the proxy.
type Request struct {
	// Client is the connection from the program that asked.
	Client net.Conn
	// Target is the address asked for, as host:port.
	Target string
	// ByName says the program gave a name for the proxy to look up,
	// rather than an IP address it had looked up itself.
	ByName bool
	// Err is why the proxy couldn't connect, or nil.
	Err error
}

// Observe has f told of every request, on the request's own goroutine,
// after the proxy has tried to connect and before data flows.
func (s *Server) Observe(f func(Request)) { s.observe.Store(&f) }

// Listen starts a proxy on 127.0.0.1:port that dials through dial.
func Listen(port int, dial Dialer) (*Server, error) {
	l, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	s := &Server{l: l, dial: dial, conns: map[net.Conn]struct{}{}}
	s.wg.Add(1)
	go s.accept()
	return s, nil
}

// Addr is where the proxy listens.
func (s *Server) Addr() string { return s.l.Addr().String() }

// Close stops the proxy and cuts every connection through it.
func (s *Server) Close() error {
	err := s.l.Close()
	s.CutAll()
	s.wg.Wait()
	return err
}

// CutAll closes every connection open through the proxy, as when the
// tunnel they ran through goes down.
func (s *Server) CutAll() {
	s.mu.Lock()
	for c := range s.conns {
		c.Close()
	}
	s.mu.Unlock()
}

func (s *Server) track(c net.Conn, on bool) {
	s.mu.Lock()
	if on {
		s.conns[c] = struct{}{}
	} else {
		delete(s.conns, c)
	}
	s.mu.Unlock()
}

func (s *Server) accept() {
	defer s.wg.Done()
	for {
		c, err := s.l.Accept()
		if err != nil {
			return
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.track(c, true)
			defer s.track(c, false)
			defer c.Close()
			s.serve(c)
		}()
	}
}

// SOCKS5 reply codes.
const (
	repOK             = 0x00
	repFailure        = 0x01
	repNetUnreachable = 0x03
	repHostUnreach    = 0x04
	repRefused        = 0x05
	repCmdUnsupported = 0x07
	repAddrUnsupport  = 0x08
)

var errProtocol = errors.New("not a SOCKS5 request")

func (s *Server) serve(c net.Conn) {
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	target, byName, err := handshake(c)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	up, err := s.dial(ctx, "tcp", target)
	cancel()
	if f := s.observe.Load(); f != nil {
		(*f)(Request{Client: c, Target: target, ByName: byName, Err: err})
	}
	if err != nil {
		code := byte(repHostUnreach)
		var ne net.Error
		switch {
		case errors.Is(err, ErrNoTunnel):
			code = repNetUnreachable
		case errors.As(err, &ne) && ne.Timeout():
			code = repHostUnreach
		case isRefused(err):
			code = repRefused
		}
		s.failed.Add(1)
		reply(c, code)
		return
	}
	s.served.Add(1)
	s.track(up, true)
	defer s.track(up, false)
	defer up.Close()
	if err := reply(c, repOK); err != nil {
		return
	}
	_ = c.SetDeadline(time.Time{})
	s.open.Add(1)
	defer s.open.Add(-1)
	pipe(c, up, &s.down, &s.up)
}

// ErrNoTunnel is what a Dialer returns while the VPN is down.
var ErrNoTunnel = errors.New("the VPN is not connected")

func isRefused(err error) bool {
	for e := err; e != nil; e = errors.Unwrap(e) {
		if s := e.Error(); len(s) > 0 && (contains(s, "refused") || contains(s, "reset")) {
			return true
		}
	}
	return false
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// handshake reads the greeting and the request, and returns the address
// asked for as host:port, and whether it was a name.
func handshake(c net.Conn) (string, bool, error) {
	target, byName, err := readRequest(c)
	return target, byName, err
}

func readRequest(c net.Conn) (target string, byName bool, err error) {
	var hdr [2]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil {
		return "", false, err
	}
	if hdr[0] != 5 {
		return "", false, errProtocol
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(c, methods); err != nil {
		return "", false, err
	}
	noAuth := false
	for _, m := range methods {
		if m == 0x00 {
			noAuth = true
		}
	}
	if !noAuth {
		c.Write([]byte{5, 0xff})
		return "", false, errProtocol
	}
	if _, err := c.Write([]byte{5, 0x00}); err != nil {
		return "", false, err
	}

	var req [4]byte
	if _, err := io.ReadFull(c, req[:]); err != nil {
		return "", false, err
	}
	if req[0] != 5 {
		return "", false, errProtocol
	}
	var host string
	switch req[3] {
	case 0x01: // IPv4
		var a [4]byte
		if _, err := io.ReadFull(c, a[:]); err != nil {
			return "", false, err
		}
		host = net.IP(a[:]).String()
	case 0x03: // a name, looked up through the tunnel when dialled
		var n [1]byte
		if _, err := io.ReadFull(c, n[:]); err != nil {
			return "", false, err
		}
		name := make([]byte, n[0])
		if _, err := io.ReadFull(c, name); err != nil {
			return "", false, err
		}
		host, byName = string(name), true
	case 0x04: // IPv6: the tunnel carries IPv4 only
		var a [16]byte
		io.ReadFull(c, a[:])
		var p [2]byte
		io.ReadFull(c, p[:])
		reply(c, repAddrUnsupport)
		return "", false, errProtocol
	default:
		reply(c, repAddrUnsupport)
		return "", false, errProtocol
	}
	var p [2]byte
	if _, err := io.ReadFull(c, p[:]); err != nil {
		return "", false, err
	}
	if req[1] != 0x01 { // CONNECT only; no BIND, no UDP
		reply(c, repCmdUnsupported)
		return "", false, errProtocol
	}
	return net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(p[:])))), byName, nil
}

func reply(c net.Conn, code byte) error {
	_, err := c.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
	return err
}

// pipe copies both ways until both sides are done, adding what goes to a
// to toA and what goes to b to toB.
func pipe(a, b net.Conn, toA, toB *atomic.Int64) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn, n *atomic.Int64) {
		io.Copy(dst, counter{src, n})
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			cw.CloseWrite()
		} else {
			dst.Close()
		}
		done <- struct{}{}
	}
	go cp(a, b, toA)
	go cp(b, a, toB)
	<-done
	<-done
}

// counter is a reader that adds what it reads to n.
type counter struct {
	r io.Reader
	n *atomic.Int64
}

func (c counter) Read(p []byte) (int, error) {
	k, err := c.r.Read(p)
	c.n.Add(int64(k))
	return k, err
}
