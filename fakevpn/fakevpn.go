// Package fakevpn is a stand-in for Mullvad, for tests and for trying
// Veil out without an account. It never touches the real internet.
//
// A Server is a WireGuard server inside the process, on the loopback
// address. Veil's tunnel connects to it as it would to Mullvad, through
// the same code, and finds a small fake internet behind it: the exit
// check am.i.mullvad.net would answer, a DNS server that knows no names,
// and room for a torrent seeder (see Seed). Packets to any other
// address go nowhere.
package fakevpn

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"golang.org/x/crypto/curve25519"
	"golang.org/x/time/rate"
	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"

	"github.com/marrasen/veil/tunnel"
)

// The addresses inside the fake tunnel: the server's, which is the
// whole fake internet, and the client's.
var (
	ServerIP = netip.MustParseAddr("10.99.0.1")
	ClientIP = netip.MustParseAddr("10.99.0.2")
)

// Server is a running fake VPN server.
type Server struct {
	dev  *device.Device
	net  *netstack.Net
	web  *http.Server
	mux  *http.ServeMux
	dns  net.PacketConn
	side *Side
	// Client is the tunnel configuration that connects to this server.
	Client tunnel.Config
}

// Options tune the fake internet.
type Options struct {
	// Rate limits what the fake internet sends, in bytes a second, so
	// a download takes long enough to watch. Zero is no limit.
	Rate int
}

// Start starts a server on a free loopback UDP port.
func Start(o Options) (*Server, error) {
	serverKey, serverPub, err := newKey()
	if err != nil {
		return nil, err
	}
	clientKey, clientPub, err := newKey()
	if err != nil {
		return nil, err
	}
	port, err := freeUDPPort()
	if err != nil {
		return nil, err
	}
	tdev, tnet, err := netstack.CreateNetTUN([]netip.Addr{ServerIP}, nil, 1280)
	if err != nil {
		return nil, err
	}
	dev := device.NewDevice(tdev, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	uapi := fmt.Sprintf("private_key=%s\nlisten_port=%d\npublic_key=%s\nallowed_ip=%s/32\n",
		hex.EncodeToString(serverKey[:]), port, hex.EncodeToString(clientPub[:]), ClientIP)
	if err := dev.IpcSet(uapi); err != nil {
		dev.Close()
		return nil, err
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		return nil, err
	}
	s := &Server{dev: dev, net: tnet}
	s.side = &Side{net: tnet}
	if o.Rate > 0 {
		s.side.limit = rate.NewLimiter(rate.Limit(o.Rate), 64<<10)
	}
	if err := s.serveExitCheck(); err != nil {
		s.Close()
		return nil, err
	}
	if err := s.serveDNS(); err != nil {
		s.Close()
		return nil, err
	}
	s.Client = tunnel.Config{
		PrivateKey:    clientKey,
		PeerPublicKey: serverPub,
		Addresses:     []netip.Addr{ClientIP},
		DNS:           []netip.Addr{ServerIP},
		Endpoint:      netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port)),
		Name:          "fake-vpn",
		CheckURL:      "http://" + ServerIP.String() + "/json",
	}
	return s, nil
}

// Close stops the server.
func (s *Server) Close() {
	if s.web != nil {
		s.web.Close()
	}
	if s.dns != nil {
		s.dns.Close()
	}
	s.dev.Close()
}

// Side is the fake internet's end of the tunnel, as a network a torrent
// engine can run on, at ServerIP.
func (s *Server) Side() *Side { return s.side }

// Handle has the fake internet answer http://ServerIP/path with h, as for
// a made-up site.
func (s *Server) Handle(path string, h http.Handler) { s.mux.Handle(path, h) }

func newKey() (priv, pub [32]byte, err error) {
	if _, err = rand.Read(priv[:]); err != nil {
		return
	}
	priv[0] &= 248
	priv[31] = (priv[31] & 127) | 64
	p, err := curve25519.X25519(priv[:], curve25519.Basepoint)
	copy(pub[:], p)
	return
}

func freeUDPPort() (int, error) {
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port, nil
}

// serveExitCheck answers as am.i.mullvad.net does, for tunnel.Check.
func (s *Server) serveExitCheck() error {
	l, err := s.net.ListenTCP(&net.TCPAddr{IP: ServerIP.AsSlice(), Port: 80})
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	s.mux = mux
	mux.HandleFunc("/json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(tunnel.Exit{IP: ServerIP.String(), Country: "Fakeland", City: "Loopback", Mullvad: true, Hostname: "fake-vpn"})
	})
	s.web = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go s.web.Serve(l)
	return nil
}

// serveDNS answers every question with "no such name", at once, so a
// lookup through the tunnel fails fast instead of timing out.
func (s *Server) serveDNS() error {
	c, err := s.net.ListenUDP(&net.UDPAddr{IP: ServerIP.AsSlice(), Port: 53})
	if err != nil {
		return err
	}
	s.dns = c
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			if n < 12 {
				continue
			}
			msg := append([]byte(nil), buf[:n]...)
			flags := binary.BigEndian.Uint16(msg[2:4])
			// QR, the asker's opcode and RD, RA, NXDOMAIN; no answers.
			flags = 0x8000 | flags&0x7900 | 0x0080 | 3
			binary.BigEndian.PutUint16(msg[2:4], flags)
			binary.BigEndian.PutUint16(msg[6:8], 0)
			binary.BigEndian.PutUint16(msg[8:10], 0)
			binary.BigEndian.PutUint16(msg[10:12], 0)
			// Keep the header and the question only.
			if end := questionEnd(msg); end > 0 {
				msg = msg[:end]
			}
			_, _ = c.WriteTo(msg, from)
		}
	}()
	return nil
}

// questionEnd is where a DNS message's first question ends, or 0.
func questionEnd(msg []byte) int {
	if binary.BigEndian.Uint16(msg[4:6]) == 0 {
		return 12
	}
	i := 12
	for i < len(msg) {
		l := int(msg[i])
		if l == 0 {
			i++
			break
		}
		i += 1 + l
	}
	i += 4
	if i > len(msg) {
		return 0
	}
	return i
}

// Side is the fake internet's end of the tunnel. It satisfies
// engine.Network.
type Side struct {
	net   *netstack.Net
	limit *rate.Limiter
}

func (s *Side) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	network = strings.TrimSuffix(strings.TrimSuffix(network, "4"), "6") + "4"
	c, err := s.net.DialContext(ctx, network, address)
	if err != nil || s.limit == nil {
		return c, err
	}
	return &slowConn{Conn: c, limit: s.limit}, nil
}

func (s *Side) ListenUDP(port int) (net.PacketConn, error) {
	c, err := s.net.ListenUDP(&net.UDPAddr{IP: ServerIP.AsSlice(), Port: port})
	if err != nil || s.limit == nil {
		return c, err
	}
	return &slowPacketConn{PacketConn: c, limit: s.limit}, nil
}

func (s *Side) ListenTCP(port int) (net.Listener, error) {
	l, err := s.net.ListenTCP(&net.TCPAddr{IP: ServerIP.AsSlice(), Port: port})
	if err != nil || s.limit == nil {
		return l, err
	}
	return slowListener{Listener: l, limit: s.limit}, nil
}

func (s *Side) LookupHost(context.Context, string) ([]string, error) {
	return nil, errors.New("the fake internet has no names")
}

func (s *Side) IPv4() net.IP { return ServerIP.AsSlice() }

type slowListener struct {
	net.Listener
	limit *rate.Limiter
}

func (l slowListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &slowConn{Conn: c, limit: l.limit}, nil
}

type slowConn struct {
	net.Conn
	limit *rate.Limiter
}

func (c *slowConn) Write(p []byte) (int, error) {
	var n int
	for len(p) > 0 {
		k := min(len(p), 16<<10)
		if err := c.limit.WaitN(context.Background(), k); err != nil {
			return n, err
		}
		w, err := c.Conn.Write(p[:k])
		n += w
		if err != nil {
			return n, err
		}
		p = p[k:]
	}
	return n, nil
}

type slowPacketConn struct {
	net.PacketConn
	limit *rate.Limiter
}

func (c *slowPacketConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	if err := c.limit.WaitN(context.Background(), min(len(p), 64<<10)); err != nil {
		return 0, err
	}
	return c.PacketConn.WriteTo(p, addr)
}
