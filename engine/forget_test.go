package engine

import (
	"encoding/json"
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
// no record, no done pieces. Another download's stay. So it is for what
// an earlier Veil left in the clear, and for what is encrypted already.
func TestForget(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		dir, key := t.TempDir(), NewKey()
		keep, gone := hashOf(1), hashOf(2)
		if err := os.MkdirAll(torrentsDir(dir), 0o700); err != nil {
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
				if err := os.WriteFile(filepath.Join(torrentsDir(dir), h.HexString()+ext), []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := pc.Close(); err != nil {
			t.Fatal(err)
		}
		if encrypted {
			if err := Encrypt(dir, key); err != nil {
				t.Fatal(err)
			}
		}
		if err := Forget(dir, key, gone.HexString(), false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, boltFile)); !os.IsNotExist(err) {
			t.Errorf("the old record of done pieces is still there (%v)", err)
		}
		v, err := openVault(dir, key)
		if err != nil {
			t.Fatal(err)
		}
		left, _ := os.ReadDir(torrentsDir(dir))
		if len(left) != 3 {
			t.Errorf("left %v; want the kept download's two files and the pieces", left)
		}
		if b, err := v.read(v.path(keep, metaExt)); err != nil || string(b) != "x" {
			t.Errorf("the kept metadata reads %q, %v", b, err)
		}
		if pc, err = v.pieces(); err != nil {
			t.Fatal(err)
		}
		if c, _ := pc.Get(metainfo.PieceKey{InfoHash: gone, Index: 0}); c.Ok {
			t.Error("the forgotten download's pieces are still recorded")
		}
		if c, _ := pc.Get(metainfo.PieceKey{InfoHash: keep, Index: 0}); !c.Ok || !c.Complete {
			t.Error("the other download's pieces were lost")
		}
		pc.Close()
	}
}

// Cut short after the encrypted copies were made, Encrypt finishes the
// job; a file renamed to another, or changed, doesn't open.
func TestEncryptAgain(t *testing.T) {
	dir, key, h := t.TempDir(), NewKey(), hashOf(5)
	old := filepath.Join(torrentsDir(dir), h.HexString()+".json")
	if err := os.MkdirAll(torrentsDir(dir), 0o700); err != nil {
		t.Fatal(err)
	}
	rec := []byte(`{"dir":"/films","magnet":"magnet:?x"}`)
	for range 2 {
		if err := os.WriteFile(old, rec, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Encrypt(dir, key); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(old); !os.IsNotExist(err) {
			t.Errorf("the file in the clear is still there (%v)", err)
		}
	}
	v, _ := openVault(dir, key)
	p := v.path(h, recordExt)
	b, err := v.read(p)
	var r record
	if err != nil || json.Unmarshal(b, &r) != nil || r.Dir != "/films" || r.Hash != h.HexString() {
		t.Fatalf("read %s, %v", b, err)
	}
	sealed, _ := os.ReadFile(p)
	other := v.path(hashOf(6), recordExt)
	_ = os.WriteFile(other, sealed, 0o600)
	if _, err := v.read(other); err == nil {
		t.Error("one download's record passed for another's")
	}
	sealed[len(sealed)-1] ^= 1
	_ = os.WriteFile(p, sealed, 0o600)
	if _, err := v.read(p); err == nil {
		t.Error("a changed record opened")
	}
	if err := Encrypt(dir, nil); err == nil {
		t.Error("encrypted without a key")
	}

	// With the key gone, what is in the clear stays to be encrypted.
	_ = os.WriteFile(old, rec, 0o600)
	if err := DropEncrypted(dir); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(torrentsDir(dir)); len(left) != 1 || left[0].Name() != filepath.Base(old) {
		t.Errorf("left %v", left)
	}
}

// scrub deletes the record of done pieces once no download is in it.
func TestScrubDeletesEmpty(t *testing.T) {
	dir := t.TempDir()
	pc, err := storage.NewBoltPieceCompletion(torrentsDir(dir))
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
	if _, err := os.Stat(filepath.Join(torrentsDir(dir), boltFile)); !os.IsNotExist(err) {
		t.Errorf("the empty record is still there (%v)", err)
	}
}

// scrub keeps what is still recorded.
func TestScrubKeeps(t *testing.T) {
	dir := t.TempDir()
	pc, err := storage.NewBoltPieceCompletion(torrentsDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	h := hashOf(4)
	if err := pc.Set(metainfo.PieceKey{InfoHash: h, Index: 7}, g.Some(true)); err != nil {
		t.Fatal(err)
	}
	pc.Close()
	scrub(dir)
	pc, err = storage.NewBoltPieceCompletion(torrentsDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	if c, _ := pc.Get(metainfo.PieceKey{InfoHash: h, Index: 7}); !c.Ok || !c.Complete {
		t.Errorf("got %+v after scrub; want the piece still done", c)
	}
	if _, err := os.Stat(filepath.Join(torrentsDir(dir), boltFile+".new")); !os.IsNotExist(err) {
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
