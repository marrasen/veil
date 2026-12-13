package fakevpn

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/tunnel"
)

// up starts a fake server and Veil's own tunnel to it.
func up(t *testing.T) (*Server, *tunnel.Tunnel) {
	t.Helper()
	srv, err := Start(Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	tun, err := tunnel.Start(srv.Client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tun.Close)
	return srv, tun
}

// The tunnel's exit check passes through the fake server, and a name
// lookup through it fails fast.
func TestTunnelCheck(t *testing.T) {
	_, tun := up(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	exit, err := tun.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if exit.IP != ServerIP.String() || !exit.Mullvad {
		t.Errorf("exit = %+v", exit)
	}
	start := time.Now()
	if _, err := tun.LookupHost(ctx, "router.bittorrent.com"); err == nil {
		t.Error("a name resolved on the fake internet")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("the failed lookup took %v", d)
	}
}

var sampleFiles = []SampleFile{{Path: "a.bin", Size: 3 << 20}, {Path: "sub/b.bin", Size: 700 << 10}}

// waitFor polls the engine until ok says the download is as wanted.
func waitFor(t *testing.T, e *engine.Engine, hash string, d time.Duration, ok func(engine.Status) bool) engine.Status {
	t.Helper()
	deadline := time.Now().Add(d)
	var last engine.Status
	for time.Now().Before(deadline) {
		for _, s := range e.Snapshot() {
			if s.Hash == hash {
				last = s
				if ok(s) {
					return s
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out; last status %+v", last)
	return last
}

// A magnet link downloads through the tunnel into the staging folder,
// moves to its folder once complete, and lists its files. Removed, it
// leaves only the files.
func TestDownloadStagedThenRemove(t *testing.T) {
	srv, tun := up(t)
	work := t.TempDir()
	sample, err := srv.Seed(filepath.Join(work, "net"), "Veil sample", sampleFiles, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer sample.Close()

	state, done, staging := filepath.Join(work, "state"), filepath.Join(work, "done"), filepath.Join(work, "staging")
	e, err := engine.New(tun, state, "", 30000)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { e.Close() }()
	if err := e.AddMagnet(sample.Magnet, engine.Target{Dir: done, Staging: staging}); err != nil {
		t.Fatal(err)
	}
	s := waitFor(t, e, sample.Hash, 60*time.Second, func(s engine.Status) bool {
		return s.Completed && s.Staging == "" && !s.Moving
	})
	if s.Problem != "" {
		t.Fatal(s.Problem)
	}
	if want := filepath.Join(done, "Veil sample"); s.Path != want {
		t.Errorf("path = %q; want %q", s.Path, want)
	}
	for _, f := range sampleFiles {
		got, err := os.ReadFile(filepath.Join(done, "Veil sample", filepath.FromSlash(f.Path)))
		if err != nil {
			t.Fatal(err)
		}
		want, _ := os.ReadFile(filepath.Join(sample.Dir, "Veil sample", filepath.FromSlash(f.Path)))
		if !bytes.Equal(got, want) {
			t.Errorf("%s differs from the seeder's", f.Path)
		}
	}
	if left, _ := os.ReadDir(staging); len(left) != 0 {
		t.Errorf("staging still holds %v", left)
	}
	files := e.Files(sample.Hash)
	if len(files) != 2 || files[0].Done != files[0].Size || files[1].Done != files[1].Size {
		t.Errorf("files = %+v", files)
	}

	if err := e.Remove(sample.Hash, false); err != nil {
		t.Fatal(err)
	}
	e.Close()
	if left, _ := os.ReadDir(filepath.Join(state, "torrents")); len(left) != 0 {
		t.Errorf("state still holds %v", left)
	}
	if _, err := os.Stat(filepath.Join(state, ".torrent.bolt.db")); !os.IsNotExist(err) {
		t.Errorf("the piece record is still there (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(done, "Veil sample", "a.bin")); err != nil {
		t.Errorf("the downloaded file went: %v", err)
	}
	// Started again, the engine has nothing to resume.
	e, err = engine.New(tun, state, "", 30000)
	if err != nil {
		t.Fatal(err)
	}
	if got := e.Snapshot(); len(got) != 0 {
		t.Errorf("after a restart the engine lists %+v", got)
	}
}

// A paused download fetches nothing, stays paused across a restart, and
// completes once resumed.
func TestPauseResume(t *testing.T) {
	srv, tun := up(t)
	work := t.TempDir()
	sample, err := srv.Seed(filepath.Join(work, "net"), "Paused sample", sampleFiles, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer sample.Close()
	state, done := filepath.Join(work, "state"), filepath.Join(work, "done")
	e, err := engine.New(tun, state, "", 30001)
	if err != nil {
		t.Fatal(err)
	}
	// The magnet link names the seeder; the .torrent file names no peer,
	// and the fake internet has no tracker or DHT to find one.
	if err := e.AddMagnet(sample.Magnet, engine.Target{Dir: done}); err != nil {
		t.Fatal(err)
	}
	if err := e.SetPaused(sample.Hash, true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	s := waitFor(t, e, sample.Hash, time.Second, func(engine.Status) bool { return true })
	if !s.Paused || s.HaveInfo || s.Done != 0 || s.Peers != 0 {
		t.Fatalf("paused, it stands at %+v", s)
	}
	e.Close()

	e, err = engine.New(tun, state, "", 30001)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	s = waitFor(t, e, sample.Hash, 5*time.Second, func(engine.Status) bool { return true })
	if !s.Paused {
		t.Fatal("not paused after a restart")
	}
	if err := e.SetPaused(sample.Hash, false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, e, sample.Hash, 60*time.Second, func(s engine.Status) bool { return s.Completed && !s.Paused })
}
