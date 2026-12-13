// Package engine is the torrent client, wired so that its only network is
// the tunnel.
//
// The torrent library would otherwise reach the network in several ways
// of its own. Each is closed or sent through the tunnel here:
//
//   - peer connections over TCP: the library's own TCP sockets are turned
//     off, and a dialer and a listener inside the tunnel are added instead;
//   - uTP and the DHT: they share one UDP socket, made inside the tunnel;
//   - trackers over HTTP and UDP, metadata and web seeds over HTTP: their
//     dialers and sockets come from the tunnel, with no proxy;
//   - DNS, anywhere: tunnel.GuardDNS sends every lookup through the tunnel;
//   - UPnP and NAT-PMP port mapping, which talk to the home router: off;
//   - local service discovery, which multicasts on the home network: off;
//   - WebTorrent, which uses WebRTC and its own sockets: off.
package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/dht/v2"
	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"

	"github.com/marrasen/veil/tunnel"
)

// Engine is a torrent client that talks only through a tunnel.
type Engine struct {
	cl       *torrent.Client
	tun      *tunnel.Tunnel
	stateDir string
	// oldDir is where downloads of an earlier Veil, which had one
	// folder, are.
	oldDir string
	// pc remembers which pieces are done, for every folder, in stateDir,
	// so the download folders hold only the downloads.
	pc storage.PieceCompletion

	mu      sync.Mutex
	last    map[metainfo.Hash]sample
	stores  map[string]storage.ClientImplCloser
	records map[metainfo.Hash]record
}

// record is what Veil keeps about a download to start it again on the
// next run: where it goes, and the magnet link it came from, if any.
type record struct {
	Dir    string `json:"dir"`
	Magnet string `json:"magnet,omitempty"`
}

type sample struct {
	at       time.Time
	down, up int64
	downRate float64
	upRate   float64
}

// New starts a client that keeps what it needs to resume in stateDir.
// Each download goes to the folder it was added with. oldDir is where an
// earlier Veil put every download. port is the port inside the tunnel to
// take peer connections on; Mullvad forwards none, so it matters little.
func New(t *tunnel.Tunnel, stateDir, oldDir string, port int) (*Engine, error) {
	if err := os.MkdirAll(filepath.Join(stateDir, "torrents"), 0o700); err != nil {
		return nil, err
	}
	scrub(stateDir)
	pc, err := storage.NewBoltPieceCompletion(stateDir)
	if err != nil {
		pc = storage.NewMapPieceCompletion()
	}
	cfg := torrent.NewDefaultClientConfig()
	cfg.DataDir = filepath.Join(stateDir, "unsorted")
	cfg.DefaultStorage = storage.NewFileOpts(storage.NewFileClientOpts{ClientBaseDir: cfg.DataDir, PieceCompletion: sharedCompletion{pc}})
	cfg.Seed = true
	cfg.ListenPort = port
	cfg.ListenHost = func(string) string { return t.IPv4().String() }

	// Off: anything that would use the home network or its own sockets.
	cfg.NoDefaultPortForwarding = true
	cfg.LocalServiceDiscovery = nil
	cfg.DisableWebtorrent = true
	cfg.DisableIPv6 = true
	cfg.DisableTCP = true // the library's TCP sockets; the tunnel's are added below

	// uTP and the DHT share this socket.
	cfg.ListenPacket = func(network, addr string) (net.PacketConn, error) {
		return t.ListenUDP(port)
	}
	// Trackers, metadata and web seeds.
	cfg.HTTPProxy = nil
	cfg.HTTPDialContext = t.DialContext
	cfg.TrackerDialContext = t.DialContext
	cfg.TrackerListenPacket = func(network, addr string) (net.PacketConn, error) {
		return t.ListenUDP(0)
	}
	cfg.WebTransport = &http.Transport{Proxy: nil, DialContext: t.DialContext, MaxConnsPerHost: 10}
	cfg.DhtStartingNodes = func(network string) dht.StartingNodesGetter {
		return func() ([]dht.Addr, error) { return bootstrap(t) }
	}

	cl, err := torrent.NewClient(cfg)
	if err != nil {
		pc.Close()
		return nil, fmt.Errorf("torrent client: %w", err)
	}
	// Peer connections over TCP, inside the tunnel.
	cl.AddDialer(torrent.NetworkDialer{Network: "tcp4", Dialer: t})
	if l, err := t.ListenTCP(port); err == nil {
		cl.AddListener(l)
	}

	e := &Engine{cl: cl, tun: t, stateDir: stateDir, oldDir: oldDir, pc: pc,
		last: map[metainfo.Hash]sample{}, stores: map[string]storage.ClientImplCloser{}, records: map[metainfo.Hash]record{}}
	e.resume()
	return e, nil
}

// bootstrap looks the DHT's well-known starting nodes up through the
// tunnel.
func bootstrap(t *tunnel.Tunnel) ([]dht.Addr, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var addrs []dht.Addr
	for _, hp := range dht.DefaultGlobalBootstrapHostPorts {
		host, port, err := net.SplitHostPort(hp)
		if err != nil {
			continue
		}
		ips, err := t.LookupHost(ctx, host)
		if err != nil {
			continue
		}
		for _, ip := range ips {
			ua, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(ip, port))
			if err != nil || ua.IP.To4() == nil {
				continue
			}
			addrs = append(addrs, dht.NewAddr(ua))
		}
	}
	if len(addrs) == 0 {
		return nil, errors.New("no DHT starting node resolved")
	}
	return addrs, nil
}

// Status is one download as it stands.
type Status struct {
	Hash      string
	Name      string
	HaveInfo  bool
	Size      int64
	Done      int64
	DownRate  float64 // bytes a second
	UpRate    float64
	Peers     int
	Seeding   bool
	Completed bool
	// Dir is the folder it downloads into, and Path the file or folder
	// it makes there, once its name is known.
	Dir, Path string
}

// Progress is how far the download is, from 0 to 1.
func (s Status) Progress() float64 {
	if s.Size <= 0 {
		return 0
	}
	return float64(s.Done) / float64(s.Size)
}

// Snapshot reports every download, sorted by name. Rates are averaged
// since the snapshot before.
func (e *Engine) Snapshot() []Status {
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []Status
	for _, t := range e.cl.Torrents() {
		h := t.InfoHash()
		st := t.Stats()
		s := Status{Hash: h.HexString(), Name: t.Name(), Peers: st.ActivePeers, Dir: e.records[h].Dir}
		if s.Name == "" {
			s.Name = h.HexString()
		}
		if t.Info() != nil {
			s.HaveInfo = true
			s.Size = t.Length()
			s.Done = t.BytesCompleted()
			s.Completed = s.Done == s.Size
			s.Seeding = t.Seeding()
			if s.Dir != "" && !strings.ContainsAny(t.Name(), `/\`) {
				s.Path = filepath.Join(s.Dir, t.Name())
			}
		}
		down := st.BytesReadUsefulData.Int64()
		up := st.BytesWrittenData.Int64()
		if prev, ok := e.last[h]; ok {
			if dt := now.Sub(prev.at).Seconds(); dt > 0.2 {
				s.DownRate = smooth(prev.downRate, float64(down-prev.down)/dt)
				s.UpRate = smooth(prev.upRate, float64(up-prev.up)/dt)
				e.last[h] = sample{at: now, down: down, up: up, downRate: s.DownRate, upRate: s.UpRate}
			} else {
				s.DownRate, s.UpRate = prev.downRate, prev.upRate
			}
		} else {
			e.last[h] = sample{at: now, down: down, up: up}
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// Network is how the engine's network stands.
type Network struct {
	// DHTNodes is the nodes the DHT knows, and DHTGood those that
	// answered lately.
	DHTNodes, DHTGood int
	// Peers is the peers connected, over every download, and Connecting
	// the connections being tried.
	Peers, Connecting int
	// Down and Up are the bytes of torrent data received and sent since
	// the engine started.
	Down, Up int64
}

// Network reports how the engine's network stands.
func (e *Engine) Network() Network {
	var n Network
	for _, s := range e.cl.DhtServers() {
		if st, ok := s.Stats().(dht.ServerStats); ok {
			n.DHTNodes += st.Nodes
			n.DHTGood += st.GoodNodes
		}
	}
	st := e.cl.Stats()
	n.Peers = st.ActivePeers
	n.Connecting = st.ActiveHalfOpenAttempts
	n.Down = st.BytesReadUsefulData.Int64()
	n.Up = st.BytesWrittenData.Int64()
	return n
}

func smooth(prev, now float64) float64 {
	if prev == 0 {
		return now
	}
	return prev*0.6 + now*0.4
}
