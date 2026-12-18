package engine

import (
	"os"
	"path/filepath"
	"testing"

	g "github.com/anacrolix/generics"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
)

func hashOf(b byte) metainfo.Hash {
	var h metainfo.Hash
	for i := range h {
		h[i] = b
	}
	return h
}

// Forget leaves nothing of a download in the state folder: no metadata,
// no record, no done pieces. Another download's stay.
func TestForget(t *testing.T) {
	dir := t.TempDir()
	keep, gone := hashOf(1), hashOf(2)
	if err := os.MkdirAll(filepath.Join(dir, "torrents"), 0o700); err != nil {
		t.Fatal(err)
	}
	pc, err := storage.NewBoltPieceCompletion(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []metainfo.Hash{keep, gone} {
		if err := pc.Set(metainfo.PieceKey{InfoHash: h, Index: 0}, g.Some(true)); err != nil {
			t.Fatal(err)
		}
		for _, ext := range []string{".torrent", ".json"} {
			if err := os.WriteFile(filepath.Join(dir, "torrents", h.HexString()+ext), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := pc.Close(); err != nil {
		t.Fatal(err)
	}

	if err := Forget(dir, gone.HexString()); err != nil {
		t.Fatal(err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "torrents", "*"))
	if len(left) != 2 {
		t.Errorf("left %v; want only the kept download's two files", left)
	}
	pc, err = storage.NewBoltPieceCompletion(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	if c, _ := pc.Get(metainfo.PieceKey{InfoHash: gone, Index: 0}); c.Ok {
		t.Error("the forgotten download's pieces are still recorded")
	}
	if c, _ := pc.Get(metainfo.PieceKey{InfoHash: keep, Index: 0}); !c.Ok || !c.Complete {
		t.Error("the other download's pieces were lost")
	}
}

// scrub deletes the record of done pieces once no download is in it.
func TestScrubDeletesEmpty(t *testing.T) {
	dir := t.TempDir()
	pc, err := storage.NewBoltPieceCompletion(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := hashOf(3)
	if err := pc.Set(metainfo.PieceKey{InfoHash: h, Index: 0}, g.Some(true)); err != nil {
		t.Fatal(err)
	}
	if err := pc.(storage.PieceCompletionTorrentDeleter).DeleteTorrent(h); err != nil {
		t.Fatal(err)
	}
	pc.Close()
	scrub(dir)
	if _, err := os.Stat(filepath.Join(dir, boltFile)); !os.IsNotExist(err) {
		t.Errorf("the empty record is still there (%v)", err)
	}
}

// scrub keeps what is still recorded.
func TestScrubKeeps(t *testing.T) {
	dir := t.TempDir()
	pc, err := storage.NewBoltPieceCompletion(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := hashOf(4)
	if err := pc.Set(metainfo.PieceKey{InfoHash: h, Index: 7}, g.Some(true)); err != nil {
		t.Fatal(err)
	}
	pc.Close()
	scrub(dir)
	pc, err = storage.NewBoltPieceCompletion(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	if c, _ := pc.Get(metainfo.PieceKey{InfoHash: h, Index: 7}); !c.Ok || !c.Complete {
		t.Errorf("got %+v after scrub; want the piece still done", c)
	}
	if _, err := os.Stat(filepath.Join(dir, boltFile+".new")); !os.IsNotExist(err) {
		t.Error("scrub left its temporary file")
	}
}

// ForgetAll leaves nothing of any download in the state folder, and the
// rest of the folder alone.
func TestForgetAll(t *testing.T) {
	dir := t.TempDir()
	if err := ForgetAll(dir); err != nil {
		t.Fatalf("with nothing to forget: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "torrents"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"settings.json", boltFile, filepath.Join("torrents", "a.json")} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := ForgetAll(dir); err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(dir)
	if err != nil || len(left) != 1 || left[0].Name() != "settings.json" {
		t.Errorf("left %v, %v; want only settings.json", left, err)
	}
}
