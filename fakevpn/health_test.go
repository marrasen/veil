package fakevpn

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/tunnel"
)

// A download's health goes by what the connected peers have: all of it from
// a seeder, and only part where a peer lacks a file.
func TestHealth(t *testing.T) {
	srv, err := Start(Options{Rate: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	tun, err := tunnel.Start(srv.Client)
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	work := t.TempDir()
	sample, err := srv.Seed(filepath.Join(work, "net"), "Health sample", sampleFiles, 9)
	if err != nil {
		t.Fatal(err)
	}
	get := func(name string, port int, ok func(engine.Status) bool) engine.Status {
		t.Helper()
		e, err := engine.New(tun, filepath.Join(work, name), engine.NewKey(), "", port)
		if err != nil {
			t.Fatal(err)
		}
		defer e.Close()
		if err := e.AddMagnet(sample.Magnet, engine.Target{Dir: filepath.Join(work, name+"-files")}); err != nil {
			t.Fatal(err)
		}
		return waitFor(t, e, sample.Hash, 30*time.Second, ok)
	}
	s := get("whole", 30011, func(s engine.Status) bool { return !s.Completed && s.Health.Seeds > 0 })
	if s.Health.Level != engine.HealthFair || s.Health.Seeds != 1 || s.Health.Reach != 1 {
		t.Errorf("with one seeder: %+v", s.Health)
	}
	s = get("done", 30012, func(s engine.Status) bool { return s.Completed })
	if s.Health != (engine.Health{}) {
		t.Errorf("complete: %+v", s.Health)
	}

	// The seeder comes back without one of its files.
	torrent, err := os.ReadFile(sample.TorrentFile)
	if err != nil {
		t.Fatal(err)
	}
	sample.Close()
	if err := os.Remove(filepath.Join(sample.Dir, sample.Name, "sub", "b.bin")); err != nil {
		t.Fatal(err)
	}
	part, err := engine.New(srv.side, filepath.Join(work, "part"), engine.NewKey(), "", SeedPort)
	if err != nil {
		t.Fatal(err)
	}
	defer part.Close()
	if err := part.AddTorrent(torrent, engine.Target{Dir: sample.Dir, Programs: true}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, part, sample.Hash, 20*time.Second, func(s engine.Status) bool { return s.Progress() > 0.7 })
	s = get("partial", 30013, func(s engine.Status) bool { return s.Health.Reach > 0 })
	if h := s.Health; h.Level != engine.HealthChecking || h.Seeds != 0 || h.Peers != 1 || h.Reach < 0.7 || h.Reach > 0.95 {
		t.Errorf("with a peer that lacks a file: %+v", h)
	}
}
