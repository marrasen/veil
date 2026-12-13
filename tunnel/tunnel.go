package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

// mtu leaves room for WireGuard's overhead on any ordinary link.
const mtu = 1280

// Tunnel is a running WireGuard tunnel and the network stack behind it.
type Tunnel struct {
	cfg Config
	dev *device.Device
	net *netstack.Net
}

// Start brings the tunnel up. It returns once the device runs; the
// handshake with the server happens on the first packet. Use Check to
// see that traffic flows.
func Start(cfg Config) (*Tunnel, error) {
	addrs := []netip.Addr{cfg.IPv4()}
	tdev, tnet, err := netstack.CreateNetTUN(addrs, cfg.DNS, mtu)
	if err != nil {
		return nil, fmt.Errorf("network stack: %w", err)
	}
	dev := device.NewDevice(tdev, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	if err := dev.IpcSet(cfg.uapi()); err != nil {
		dev.Close()
		return nil, fmt.Errorf("configure WireGuard: %w", err)
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		return nil, fmt.Errorf("start WireGuard: %w", err)
	}
	t := &Tunnel{cfg: cfg, dev: dev, net: tnet}
	setActive(t)
	return t, nil
}

// Close takes the tunnel down. Every socket made through it fails from
// then on.
func (t *Tunnel) Close() {
	setActive(nil)
	t.dev.Close()
}

// Config is the configuration the tunnel runs with.
func (t *Tunnel) Config() Config { return t.cfg }

// IPv4 is the tunnel's own address, the one peers' packets are sent to
// inside the tunnel.
func (t *Tunnel) IPv4() net.IP { return net.IP(t.cfg.IPv4().AsSlice()) }

// DialContext opens a connection through the tunnel. Host names are
// looked up through the tunnel's DNS server.
func (t *Tunnel) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	switch network {
	case "tcp6", "udp6":
		return nil, fmt.Errorf("%s is not used through the tunnel", network)
	case "tcp", "tcp4":
		network = "tcp4"
	case "udp", "udp4":
		network = "udp4"
	}
	return t.net.DialContext(ctx, network, address)
}

// ListenUDP opens a UDP socket inside the tunnel on port, or any port
// for 0.
func (t *Tunnel) ListenUDP(port int) (net.PacketConn, error) {
	return t.net.ListenUDP(&net.UDPAddr{IP: t.IPv4(), Port: port})
}

// ListenTCP listens for TCP connections inside the tunnel on port.
func (t *Tunnel) ListenTCP(port int) (net.Listener, error) {
	return t.net.ListenTCP(&net.TCPAddr{IP: t.IPv4(), Port: port})
}

// LookupHost looks a name up through the tunnel's DNS server.
func (t *Tunnel) LookupHost(ctx context.Context, host string) ([]string, error) {
	return t.net.LookupContextHost(ctx, host)
}

// LastHandshake is when the server last answered, or the zero time if it
// never has.
func (t *Tunnel) LastHandshake() time.Time {
	s, err := t.dev.IpcGet()
	if err != nil {
		return time.Time{}
	}
	var sec, nsec int64
	for _, line := range strings.Split(s, "\n") {
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "last_handshake_time_sec":
			sec, _ = strconv.ParseInt(v, 10, 64)
		case "last_handshake_time_nsec":
			nsec, _ = strconv.ParseInt(v, 10, 64)
		}
	}
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(sec, nsec)
}

// HTTPClient is an HTTP client whose every connection goes through the
// tunnel, its DNS included, and that ignores any proxy set on Windows.
func (t *Tunnel) HTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:             nil,
			DialContext:       t.DialContext,
			ForceAttemptHTTP2: true,
		},
	}
}

// Exit is how the internet sees the tunnel, as Mullvad reports it.
type Exit struct {
	IP       string `json:"ip"`
	Country  string `json:"country"`
	City     string `json:"city"`
	Mullvad  bool   `json:"mullvad_exit_ip"`
	Hostname string `json:"mullvad_exit_ip_hostname"`
}

// Check asks am.i.mullvad.net, through the tunnel, which address the
// request came from. It fails if the tunnel carries no traffic.
func (t *Tunnel) Check(ctx context.Context) (Exit, error) {
	var e Exit
	url := "https://am.i.mullvad.net/json"
	if t.cfg.CheckURL != "" {
		url = t.cfg.CheckURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return e, err
	}
	resp, err := t.HTTPClient(20 * time.Second).Do(req)
	if err != nil {
		return e, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return e, err
	}
	if resp.StatusCode != http.StatusOK {
		return e, fmt.Errorf("am.i.mullvad.net answered %s", resp.Status)
	}
	if err := json.Unmarshal(body, &e); err != nil {
		return e, err
	}
	if !e.Mullvad {
		return e, fmt.Errorf("traffic leaves from %s, which is not a Mullvad server", e.IP)
	}
	return e, nil
}

// The process-wide resolver: every name the process looks up, through
// any library, goes to the active tunnel's DNS server, through the
// tunnel. With no tunnel, lookups fail. Nothing ever asks the
// computer's own DNS server, which would tell it what is being fetched.

var (
	activeMu sync.Mutex
	active   *Tunnel
)

var errNoTunnel = errors.New("not connected: names are looked up only through the VPN")

func setActive(t *Tunnel) {
	activeMu.Lock()
	active = t
	activeMu.Unlock()
}

// Active is the tunnel that is up, or nil.
func Active() *Tunnel { return current() }

func current() *Tunnel {
	activeMu.Lock()
	defer activeMu.Unlock()
	return active
}

// GuardHTTP makes Go's default HTTP transport, which any library uses
// unless it brings its own, dial through the active tunnel, and fail
// while there is none. Veil's update checks go this way, so GitHub sees
// a Mullvad address, never the user's own.
func GuardHTTP() {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		tun := current()
		if tun == nil {
			return nil, errNoTunnel
		}
		return tun.DialContext(ctx, network, address)
	}
	http.DefaultTransport = t
}

// GuardDNS sends every DNS lookup in the process through the tunnel. Call
// it first thing in main, before any network code runs.
func GuardDNS() {
	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			t := current()
			if t == nil {
				return nil, errNoTunnel
			}
			server := netip.AddrPortFrom(t.cfg.DNS[0], 53).String()
			return t.DialContext(ctx, network, server)
		},
	}
}
