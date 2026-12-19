package engine

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"go.etcd.io/bbolt"
)

// boltFile is where the torrent library keeps which pieces are done, in
// the torrents folder, and piecesBucket the bucket it keeps them in.
const boltFile = ".torrent.bolt.db"

var piecesBucket = []byte("completion")

// scrubMu keeps two scrubs, from an engine starting and from a download
// forgotten meanwhile, from sharing the temporary file.
var scrubMu sync.Mutex

// scrub rewrites the record of done pieces so that downloads removed
// from it leave nothing in the file, not even in its free pages. With no
// download left in it, the file goes. It runs while no engine holds the
// file open.
func scrub(stateDir string) {
	scrubMu.Lock()
	defer scrubMu.Unlock()
	p := filepath.Join(torrentsDir(stateDir), boltFile)
	if _, err := os.Stat(p); err != nil {
		return
	}
	src, err := bbolt.Open(p, 0o600, &bbolt.Options{Timeout: time.Second, ReadOnly: true})
	if err != nil {
		return
	}
	empty := true
	_ = src.View(func(tx *bbolt.Tx) error {
		if b := tx.Bucket(piecesBucket); b != nil {
			k, _ := b.Cursor().First()
			empty = k == nil
		}
		return nil
	})
	if empty {
		src.Close()
		_ = os.Remove(p)
		return
	}
	tmp := p + ".new"
	_ = os.Remove(tmp)
	dst, err := bbolt.Open(tmp, 0o600, &bbolt.Options{Timeout: time.Second})
	if err != nil {
		src.Close()
		return
	}
	err = bbolt.Compact(dst, src, 1<<20)
	src.Close()
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return
	}
	_ = os.Rename(tmp, p)
}

// ForgetAll removes what Veil keeps about every download, while no
// engine runs. The downloaded files stay.
func ForgetAll(stateDir string) error {
	scrubMu.Lock()
	defer scrubMu.Unlock()
	err := os.RemoveAll(torrentsDir(stateDir))
	// An earlier Veil kept the record of done pieces beside that folder.
	for _, p := range []string{boltFile, boltFile + ".new"} {
		err = errors.Join(err, remove(filepath.Join(stateDir, p)))
	}
	return err
}
