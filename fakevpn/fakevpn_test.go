package fakevpn

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	g "github.com/anacrolix/generics"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"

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

// noTrace checks nothing in the state folder tells what the download is
// or where it goes.
func noTrace(t *testing.T, state string, s *Sample, dirs ...string) {
	t.Helper()
	raw, _ := hex.DecodeString(s.Hash)
	words := append([]string{s.Hash, string(raw), s.Name, "a.bin", "magnet:", "pieces"}, dirs...)
	files := 0
	err := filepath.WalkDir(state, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		b, err := os.ReadFile(p)
		if err != nil {
			// The library holds its record open, which Windows may refuse.
			t.Logf("skipped %s: %v", p, err)
			return nil
		}
		for _, w := range words {
			if bytes.Contains(b, []byte(w)) || strings.Contains(d.Name(), w) {
				t.Errorf("%s gives away %q", p, w)
			}
		}
		return nil
	})
	if err != nil || files == 0 {
		t.Errorf("looked at %d files: %v", files, err)
	}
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
	key := engine.NewKey()
	e, err := engine.New(tun, state, key, "", 30000)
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

	noTrace(t, state, sample, done, staging)
	if err := e.Remove(sample.Hash, false); err != nil {
		t.Fatal(err)
	}
	e.Close()
	if left, _ := os.ReadDir(filepath.Join(state, "torrents")); len(left) != 0 {
		t.Errorf("state still holds %v", left)
	}
	if _, err := os.Stat(filepath.Join(done, "Veil sample", "a.bin")); err != nil {
		t.Errorf("the downloaded file went: %v", err)
	}
	// Started again, the engine has nothing to resume.
	e, err = engine.New(tun, state, key, "", 30000)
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
	key := engine.NewKey()
	e, err := engine.New(tun, state, key, "", 30001)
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
	// The seeder may have answered just before the pause, so what counts
	// is that nothing more comes in once the peers are gone.
	before := waitFor(t, e, sample.Hash, 5*time.Second, func(s engine.Status) bool { return s.Paused && s.Peers == 0 })
	time.Sleep(3 * time.Second)
	s := waitFor(t, e, sample.Hash, time.Second, func(engine.Status) bool { return true })
	if !s.Paused || s.Completed || s.HaveInfo != before.HaveInfo || s.Done != before.Done || s.Peers != 0 {
		t.Fatalf("paused at %+v, it went on to %+v", before, s)
	}
	e.Close()
	noTrace(t, state, sample, done)

	e, err = engine.New(tun, state, key, "", 30001)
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

// What an earlier Veil kept in the clear is encrypted as the engine
// starts, and the downloads go on from where they were.
func TestEncryptsOldList(t *testing.T) {
	srv, tun := up(t)
	work := t.TempDir()
	sample, err := srv.Seed(filepath.Join(work, "net"), "Old sample", sampleFiles, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer sample.Close()
	meta, err := os.ReadFile(sample.TorrentFile)
	if err != nil {
		t.Fatal(err)
	}
	var h metainfo.Hash
	if err := h.FromHexString(sample.Hash); err != nil {
		t.Fatal(err)
	}
	for _, withRecord := range []bool{true, false} {
		state := filepath.Join(work, "state", map[bool]string{true: "new", false: "oldest"}[withRecord])
		torrents := filepath.Join(state, "torrents")
		if err := os.MkdirAll(torrents, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(torrents, sample.Hash+".torrent"), meta, 0o600); err != nil {
			t.Fatal(err)
		}
		oldDir := sample.Dir
		if withRecord {
			oldDir = ""
			b, _ := json.Marshal(map[string]any{"dir": sample.Dir, "magnet": sample.Magnet, "paused": true})
			if err := os.WriteFile(filepath.Join(torrents, sample.Hash+".json"), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		pc, err := storage.NewBoltPieceCompletion(state)
		if err != nil {
			t.Fatal(err)
		}
		if err := pc.Set(metainfo.PieceKey{InfoHash: h, Index: 0}, g.Some(true)); err != nil {
			t.Fatal(err)
		}
		pc.Close()

		key := engine.NewKey()
		if err := engine.Encrypt(state, key); err != nil {
			t.Fatal(err)
		}
		noTrace(t, state, sample, sample.Dir)
		e, err := engine.New(tun, state, key, oldDir, 30002)
		if err != nil {
			t.Fatal(err)
		}
		s := waitFor(t, e, sample.Hash, 10*time.Second, func(s engine.Status) bool { return s.HaveInfo && s.Done > 0 })
		if s.Name != "Old sample" || s.Dir != sample.Dir || s.Paused != withRecord {
			t.Errorf("it came back as %+v", s)
		}
		e.Close()
		noTrace(t, state, sample, sample.Dir)

		// Another key reads nothing, and breaks nothing.
		e, err = engine.New(tun, state, engine.NewKey(), "", 30002)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.Snapshot(); len(got) != 0 {
			t.Errorf("another key lists %+v", got)
		}
		e.Close()
	}
}

// A download with a program in it stops before it fetches anything, also
// across a restart, and goes on once the user says so. Removed with its
// files, complete or not and with the engine on or off, it leaves the
// folder as it was.
func TestProgramHeldThenFilesDeleted(t *testing.T) {
	srv, tun := up(t)
	work := t.TempDir()
	files := []SampleFile{{Path: "Film.mkv.exe", Size: 3 << 20}, {Path: "sub/b.bin", Size: 700 << 10}}
	sample, err := srv.Seed(filepath.Join(work, "net"), "Fake film", files, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer sample.Close()
	state, done, key := filepath.Join(work, "state"), filepath.Join(work, "done"), engine.NewKey()
	// The user's own file, in a folder of the same name.
	own := filepath.Join(done, "Fake film", "mine.txt")
	if err := os.MkdirAll(filepath.Dir(own), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(own, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	clean := func(when string) {
		t.Helper()
		var left []string
		_ = filepath.WalkDir(done, func(p string, d fs.DirEntry, err error) error {
			if err == nil && p != done {
				left = append(left, d.Name())
			}
			return nil
		})
		if strings.Join(left, " ") != "Fake film mine.txt" {
			t.Errorf("%s: left %v", when, left)
		}
	}
	start := func() *engine.Engine {
		t.Helper()
		e, err := engine.New(tun, state, key, "", 30003)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}

	e := start()
	defer func() { e.Close() }()
	if err := e.AddMagnet(sample.Magnet, engine.Target{Dir: done}); err != nil {
		t.Fatal(err)
	}
	held := func(s engine.Status) bool { return s.Held }
	s := waitFor(t, e, sample.Hash, 30*time.Second, held)
	if !s.Paused || len(s.Programs) != 1 || s.Programs[0] != "Film.mkv.exe" {
		t.Errorf("held as %+v", s)
	}
	time.Sleep(time.Second)
	if s = waitFor(t, e, sample.Hash, time.Second, held); s.Done != 0 {
		t.Errorf("it downloaded %d bytes while held", s.Done)
	}
	e.Close()
	e = start()
	waitFor(t, e, sample.Hash, 10*time.Second, held)
	if err := e.SetPaused(sample.Hash, false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, e, sample.Hash, time.Second, func(s engine.Status) bool { return !s.Held && !s.Paused })
	if err := e.Remove(sample.Hash, true); err != nil {
		t.Fatal(err)
	}
	clean("held")

	// Wanted from the start, it isn't held, and completes.
	want := engine.Target{Dir: done, Programs: true}
	complete := func(s engine.Status) bool { return s.Completed && !s.Held && !s.Paused }
	if err := e.AddMagnet(sample.Magnet, want); err != nil {
		t.Fatal(err)
	}
	waitFor(t, e, sample.Hash, 60*time.Second, complete)
	if err := e.Remove(sample.Hash, true); err != nil {
		t.Fatal(err)
	}
	clean("complete")

	// The same with the engine off.
	if err := e.AddMagnet(sample.Magnet, want); err != nil {
		t.Fatal(err)
	}
	waitFor(t, e, sample.Hash, 60*time.Second, complete)
	e.Close()
	part := filepath.Join(done, "Fake film", "sub", "b.bin")
	// Closed at once, it may have that name still.
	if err := os.Rename(part, part+".part"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := engine.Forget(state, key, sample.Hash, true); err != nil {
		t.Fatal(err)
	}
	clean("engine off")
	e = start()
	if got := e.Snapshot(); len(got) != 0 {
		t.Errorf("still listed: %+v", got)
	}
}

// When a download was added and finished, and how much went each way, are
// kept across its move out of the staging folder and a restart.
func TestDatesAndTotals(t *testing.T) {
	srv, tun := up(t)
	work := t.TempDir()
	sample, err := srv.Seed(filepath.Join(work, "net"), "Counted sample", sampleFiles, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer sample.Close()
	state, done, key := filepath.Join(work, "state"), filepath.Join(work, "done"), engine.NewKey()
	start := time.Now()
	e, err := engine.New(tun, state, key, "", 30005)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.AddMagnet(sample.Magnet, engine.Target{Dir: done, Staging: filepath.Join(work, "staging")}); err != nil {
		t.Fatal(err)
	}
	s := waitFor(t, e, sample.Hash, 60*time.Second, func(s engine.Status) bool { return s.Completed && !s.Moving && s.Staging == "" })
	e.Close()
	check := func(s engine.Status) {
		t.Helper()
		if s.Added.Before(start) || s.Finished.Before(s.Added) || s.Finished.After(time.Now()) {
			t.Errorf("added %v, finished %v, begun %v", s.Added, s.Finished, start)
		}
		if s.Downloaded < s.Size || s.Downloaded > 2*s.Size {
			t.Errorf("downloaded %d of %d", s.Downloaded, s.Size)
		}
	}
	check(s)
	e, err = engine.New(tun, state, key, "", 30005)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	again := waitFor(t, e, sample.Hash, 20*time.Second, func(s engine.Status) bool { return s.Completed })
	check(again)
	if !again.Added.Equal(s.Added) || !again.Finished.Equal(s.Finished) || again.Downloaded != s.Downloaded {
		t.Errorf("after a restart %+v, before %+v", again, s)
	}
}
