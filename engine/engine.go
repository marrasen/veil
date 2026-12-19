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
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/dht/v2"
	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
)

// Network is where the engine gets every socket: the tunnel, in Veil. A
// *tunnel.Tunnel is one.
type Network interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
	ListenUDP(port int) (net.PacketConn, error)
	ListenTCP(port int) (net.Listener, error)
	LookupHost(ctx context.Context, host string) ([]string, error)
	// IPv4 is the engine's own address on the network.
	IPv4() net.IP
}

// Engine is a torrent client that talks only through a tunnel.
type Engine struct {
	cl       *torrent.Client
	tun      Network
	stateDir string
	// vault encrypts what is kept about the downloads.
	vault *vault
	// oldDir is where downloads of an earlier Veil, which had one
	// folder, are.
	oldDir string
	// pc remembers which pieces are done, for every folder, by the
	// vault, so the download folders hold only the downloads.
	pc storage.PieceCompletion

	// conns is how many peers a download may connect to while it runs.
	conns int

	mu      sync.Mutex
	last    map[metainfo.Hash]sample
	stores  map[string]storage.ClientImplCloser
	records map[metainfo.Hash]record
	// moving holds downloads taken out of the client while their files
	// move from the staging folder, as they last stood; problems says
	// why a download's files couldn't move.
	moving   map[metainfo.Hash]Status
	problems map[metainfo.Hash]string
	// programs names the programs in each download.
	programs map[metainfo.Hash][]string
	// counted is how much of each download's traffic its record holds
	// already, since the client took it on. unsaved are the records with
	// traffic not yet on disk, written every saveEvery; savedAt is when
	// they last were.
	counted map[metainfo.Hash]traffic
	unsaved map[metainfo.Hash]bool
	savedAt time.Time
	// lacking is since when some of a running download has been out of
	// reach of the peers connected.
	lacking map[metainfo.Hash]time.Time
}

// saveEvery is how often the downloads' totals go to disk.
const saveEvery = 30 * time.Second

type traffic struct{ down, up int64 }

// record is what Veil keeps about a download to start it again on the
// next run: where it goes, where it downloads until it is complete, the
// magnet link it came from, if any, and whether it is paused.
type record struct {
	// Hash is its info hash, set as it is written.
	Hash    string `json:"hash,omitempty"`
	Dir     string `json:"dir"`
	Staging string `json:"staging,omitempty"`
	Magnet  string `json:"magnet,omitempty"`
	Paused  bool   `json:"paused,omitempty"`
	// Programs says the user wants it though it holds programs.
	Programs bool `json:"programs,omitempty"`
	// Added is when it was added, and Finished when it was complete.
	// They are unset where an earlier Veil didn't note them.
	Added    time.Time `json:"added,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
	// Down and Up are the bytes downloaded and shared, over every run.
	Down int64 `json:"down,omitempty"`
	Up   int64 `json:"up,omitempty"`
}

// where is the folder the download's files are in now.
func (r record) where() string {
	if r.Staging != "" {
		return r.Staging
	}
	return r.Dir
}

type sample struct {
	at       time.Time
	down, up int64
	downRate float64
	upRate   float64
}

// New starts a client that keeps what it needs to resume in stateDir,
// encrypted with key, made with NewKey.
// Each download goes to the folder it was added with. oldDir is where an
// earlier Veil put every download. port is the port inside the tunnel to
// take peer connections on; Mullvad forwards none, so it matters little.
func New(t Network, stateDir string, key []byte, oldDir string, port int) (*Engine, error) {
	v, err := openVault(stateDir, key)
	if err != nil {
		return nil, err
	}
	if err := Encrypt(stateDir, key); err != nil {
		return nil, err
	}
	scrub(stateDir)
	pc, err := v.pieces()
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
		return newPacketConn(t.ListenUDP(port))
	}
	// Trackers, metadata and web seeds.
	cfg.HTTPProxy = nil
	cfg.HTTPDialContext = t.DialContext
	cfg.TrackerDialContext = t.DialContext
	cfg.TrackerListenPacket = func(network, addr string) (net.PacketConn, error) {
		return newPacketConn(t.ListenUDP(0))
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

	e := &Engine{cl: cl, tun: t, stateDir: stateDir, vault: v, oldDir: oldDir, pc: pc, conns: cfg.EstablishedConnsPerTorrent,
		last: map[metainfo.Hash]sample{}, stores: map[string]storage.ClientImplCloser{}, records: map[metainfo.Hash]record{},
		moving: map[metainfo.Hash]Status{}, problems: map[metainfo.Hash]string{}, programs: map[metainfo.Hash][]string{},
		counted: map[metainfo.Hash]traffic{}, unsaved: map[metainfo.Hash]bool{}, savedAt: time.Now(),
		lacking: map[metainfo.Hash]time.Time{}}
	e.resume()
	return e, nil
}

// bootstrap looks the DHT's well-known starting nodes up through the
// tunnel.
func bootstrap(t Network) ([]dht.Addr, error) {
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
	// Paused says the user paused it: it neither downloads nor shares.
	Paused bool
	// Programs names the programs in it. Held says it is paused because
	// of them, and the user hasn't let it go on.
	Programs []string
	Held     bool
	// Moving says its files are on their way from the staging folder to
	// Dir. Problem says why they couldn't move, if they couldn't.
	Moving  bool
	Problem string
	// Dir is the folder it goes in. Staging, until the download is
	// complete and moved, is the folder it downloads in. Path is the
	// file or folder it makes, where it is now, once its name is known.
	Dir, Staging, Path string
	// Added and Finished are when it was added and when it was complete,
	// or zero where that isn't known. Downloaded and Uploaded are the
	// bytes received and shared, over every run.
	Added, Finished      time.Time
	Downloaded, Uploaded int64
	// Health is how well it can be had, while it downloads.
	Health Health
}

// Ratio is how much was shared for each byte downloaded.
func (s Status) Ratio() float64 {
	if s.Downloaded <= 0 {
		return 0
	}
	return float64(s.Uploaded) / float64(s.Downloaded)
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
		if _, ok := e.moving[h]; ok {
			continue
		}
		e.count(t)
		e.noteFinished(t)
		s := e.statusOf(t)
		s.Health = e.healthOf(t, now)
		st := t.Stats()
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
	for _, s := range e.moving {
		out = append(out, s)
	}
	if now.Sub(e.savedAt) >= saveEvery {
		e.saveCounts()
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// count adds t's traffic since the last count to its record. The caller
// holds e.mu.
func (e *Engine) count(t *torrent.Torrent) {
	h := t.InfoHash()
	r, ok := e.records[h]
	if !ok {
		return
	}
	st := t.Stats()
	now, was := traffic{st.BytesReadUsefulData.Int64(), st.BytesWrittenData.Int64()}, e.counted[h]
	if now == was {
		return
	}
	r.Down += max(now.down-was.down, 0)
	r.Up += max(now.up-was.up, 0)
	e.records[h], e.counted[h], e.unsaved[h] = r, now, true
}

// noteFinished notes when t was complete. One an earlier Veil added, which
// didn't note that, is left without a date unless it downloaded just now.
// The caller holds e.mu, and has counted t.
func (e *Engine) noteFinished(t *torrent.Torrent) {
	h := t.InfoHash()
	r, ok := e.records[h]
	if !ok || !r.Finished.IsZero() || t.Info() == nil || t.BytesCompleted() < t.Length() ||
		r.Added.IsZero() && e.counted[h].down == 0 {
		return
	}
	r.Finished = time.Now()
	e.records[h] = r
	e.writeRecord(h)
}

// saveCounts writes the records whose totals have changed. The caller
// holds e.mu.
func (e *Engine) saveCounts() {
	for h := range e.unsaved {
		e.writeRecord(h)
	}
	clear(e.unsaved)
	e.savedAt = time.Now()
}

// statusOf is how t stands, without its rates. The caller holds e.mu.
func (e *Engine) statusOf(t *torrent.Torrent) Status {
	h := t.InfoHash()
	r := e.records[h]
	s := Status{Hash: h.HexString(), Name: t.Name(), Peers: t.Stats().ActivePeers,
		Dir: r.Dir, Staging: r.Staging, Paused: r.Paused, Problem: e.problems[h],
		Programs: e.programs[h], Held: len(e.programs[h]) > 0 && !r.Programs,
		Added: r.Added, Finished: r.Finished, Downloaded: r.Down, Uploaded: r.Up}
	if s.Name == "" {
		s.Name = h.HexString()
	}
	if t.Info() != nil {
		s.HaveInfo = true
		s.Size = t.Length()
		s.Done = t.BytesCompleted()
		s.Completed = s.Done == s.Size
		s.Seeding = t.Seeding()
		if w := r.where(); w != "" && safeName(t.Name()) {
			s.Path = filepath.Join(w, t.Name())
		}
		if r.Added.IsZero() {
			// An earlier Veil didn't count: what is there was downloaded.
			s.Downloaded = max(s.Downloaded, s.Done)
		}
	}
	return s
}

// safeName says a torrent's name is one file or folder name, safe to
// join to a folder.
func safeName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

// File is one file of a download.
type File struct {
	// Path is where it is inside the download, with / between folders.
	Path       string
	Size, Done int64
}

// Files lists a download's files, once its metadata is in.
func (e *Engine) Files(hash string) []File {
	var h metainfo.Hash
	if h.FromHexString(hash) != nil {
		return nil
	}
	t, ok := e.cl.Torrent(h)
	if !ok || t.Info() == nil {
		return nil
	}
	var out []File
	for _, f := range t.Files() {
		out = append(out, File{Path: f.DisplayPath(), Size: f.Length(), Done: f.BytesCompleted()})
	}
	return out
}

// NetStats is how the engine's network stands.
type NetStats struct {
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

// NetStats reports how the engine's network stands.
func (e *Engine) NetStats() NetStats {
	var n NetStats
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
	if now < 0 {
		now = 0
	}
	if prev == 0 {
		return now
	}
	return prev*0.6 + now*0.4
}
