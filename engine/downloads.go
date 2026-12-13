package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
)

// Close stops the client. Files stay where they are.
func (e *Engine) Close() {
	e.cl.Close()
	e.mu.Lock()
	for _, st := range e.stores {
		st.Close()
	}
	e.mu.Unlock()
	e.pc.Close()
	scrub(e.stateDir)
}

// sharedCompletion lets every folder's storage use one record of done
// pieces, which the engine closes itself.
type sharedCompletion struct{ storage.PieceCompletion }

func (sharedCompletion) Close() error { return nil }

func (s sharedCompletion) Persistent() bool {
	p, ok := s.PieceCompletion.(storage.PieceCompletionPersistenter)
	return ok && p.Persistent()
}

// storageFor is the storage that saves into dir.
func (e *Engine) storageFor(dir string) storage.ClientImpl {
	e.mu.Lock()
	defer e.mu.Unlock()
	key := strings.ToLower(filepath.Clean(dir))
	st, ok := e.stores[key]
	if !ok {
		st = storage.NewFileOpts(storage.NewFileClientOpts{ClientBaseDir: dir, PieceCompletion: sharedCompletion{e.pc}})
		e.stores[key] = st
	}
	return st
}

// AddMagnet starts a download from a magnet link, into dir.
func (e *Engine) AddMagnet(uri, dir string) error {
	uri = strings.TrimSpace(uri)
	if !strings.HasPrefix(uri, "magnet:") {
		return errors.New("that is not a magnet link")
	}
	spec, err := torrent.TorrentSpecFromMagnetUri(uri)
	if err != nil {
		return err
	}
	return e.add(spec, record{Dir: dir, Magnet: uri}, nil)
}

// AddFile starts a download from a .torrent file, into dir. Veil keeps
// its own copy of what the file holds, so the file itself is not needed
// afterwards.
func (e *Engine) AddFile(path, dir string) error {
	mi, err := metainfo.LoadFromFile(path)
	if err != nil {
		return err
	}
	spec, err := torrent.TorrentSpecFromMetaInfoErr(mi)
	if err != nil {
		return err
	}
	return e.add(spec, record{Dir: dir}, mi)
}

// add starts a download. mi, when not nil, is its metadata, kept at once
// so the download resumes on the next run.
func (e *Engine) add(spec *torrent.TorrentSpec, r record, mi *metainfo.MetaInfo) error {
	if r.Dir == "" {
		return errors.New("no folder to download into")
	}
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		return err
	}
	if t, ok := e.cl.Torrent(spec.InfoHash); ok {
		e.mu.Lock()
		old := e.records[t.InfoHash()]
		e.mu.Unlock()
		if !strings.EqualFold(filepath.Clean(old.Dir), filepath.Clean(r.Dir)) {
			return fmt.Errorf("%s is already downloading, into %s", t.Name(), old.Dir)
		}
		return nil
	}
	spec.Storage = e.storageFor(r.Dir)
	t, _, err := e.cl.AddTorrentSpec(spec)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.records[t.InfoHash()] = r
	if b, err := json.Marshal(r); err == nil {
		_ = os.WriteFile(e.recordPath(t.InfoHash()), b, 0o600)
	}
	if mi != nil {
		e.keepMeta(t.InfoHash(), mi)
	}
	e.mu.Unlock()
	e.start(t)
	return nil
}

// keepMeta saves a download's metadata, unless it is saved already. The
// caller holds e.mu, and has checked the download is still listed.
func (e *Engine) keepMeta(h metainfo.Hash, mi *metainfo.MetaInfo) {
	path := e.metaPath(h)
	if _, err := os.Stat(path); err == nil {
		return
	}
	f, err := os.Create(path)
	if err != nil {
		return
	}
	err = mi.Write(f)
	if f.Close() != nil || err != nil {
		_ = os.Remove(path)
	}
}

// start downloads everything once the torrent's metadata is in, and
// keeps the metadata so the download resumes on the next run.
func (e *Engine) start(t *torrent.Torrent) {
	go func() {
		select {
		case <-t.GotInfo():
		case <-t.Closed():
			return
		case <-e.cl.Closed():
			return
		}
		t.DownloadAll()
		mi := t.Metainfo()
		// Removed meanwhile, it leaves nothing behind.
		e.mu.Lock()
		defer e.mu.Unlock()
		if _, ok := e.records[t.InfoHash()]; ok {
			e.keepMeta(t.InfoHash(), &mi)
		}
	}()
}

func (e *Engine) metaPath(h metainfo.Hash) string {
	return filepath.Join(e.stateDir, "torrents", h.HexString()+".torrent")
}

func (e *Engine) recordPath(h metainfo.Hash) string {
	return filepath.Join(e.stateDir, "torrents", h.HexString()+".json")
}

// resume starts again the downloads of earlier runs.
func (e *Engine) resume() {
	seen := map[string]bool{}
	recs, _ := filepath.Glob(filepath.Join(e.stateDir, "torrents", "*.json"))
	for _, p := range recs {
		hex := strings.TrimSuffix(filepath.Base(p), ".json")
		seen[hex] = true
		b, err := os.ReadFile(p)
		var r record
		if err != nil || json.Unmarshal(b, &r) != nil || r.Dir == "" {
			continue
		}
		meta := filepath.Join(e.stateDir, "torrents", hex+".torrent")
		if mi, err := metainfo.LoadFromFile(meta); err == nil {
			if spec, err := torrent.TorrentSpecFromMetaInfoErr(mi); err == nil {
				_ = e.add(spec, r, nil)
			}
		} else if r.Magnet != "" {
			_ = e.AddMagnet(r.Magnet, r.Dir)
		}
	}
	// An earlier Veil kept only the metadata, and had one folder.
	metas, _ := filepath.Glob(filepath.Join(e.stateDir, "torrents", "*.torrent"))
	for _, p := range metas {
		if hex := strings.TrimSuffix(filepath.Base(p), ".torrent"); !seen[hex] && e.oldDir != "" {
			_ = e.AddFile(p, e.oldDir)
		}
	}
}

// Remove stops a download and forgets it: its metadata, the magnet link
// it came from, the folder it went to and its record of done pieces all
// go. Only what it downloaded stays, unless deleteFiles deletes that too.
func (e *Engine) Remove(hash string, deleteFiles bool) error {
	var h metainfo.Hash
	if err := h.FromHexString(hash); err != nil {
		return err
	}
	var name string
	t, ok := e.cl.Torrent(h)
	if ok {
		if t.Info() != nil {
			name = t.Name()
		}
		t.Drop()
	}
	e.mu.Lock()
	r := e.records[h]
	delete(e.last, h)
	delete(e.records, h)
	e.mu.Unlock()
	err := forgetFiles(e.stateDir, h)
	if d, ok := e.pc.(storage.PieceCompletionTorrentDeleter); ok {
		err = errors.Join(err, d.DeleteTorrent(h))
	}
	if deleteFiles && name != "" && r.Dir != "" && !strings.ContainsAny(name, `/\`) && name != "." && name != ".." {
		err = errors.Join(err, os.RemoveAll(filepath.Join(r.Dir, name)))
	}
	return err
}

// Forget removes what Veil keeps about a download while no engine runs,
// as Remove does: the downloaded files stay.
func Forget(stateDir, hash string) error {
	var h metainfo.Hash
	if err := h.FromHexString(hash); err != nil {
		return err
	}
	err := forgetFiles(stateDir, h)
	if pc, perr := storage.NewBoltPieceCompletion(stateDir); perr == nil {
		if d, ok := pc.(storage.PieceCompletionTorrentDeleter); ok {
			err = errors.Join(err, d.DeleteTorrent(h))
		}
		err = errors.Join(err, pc.Close())
	}
	scrub(stateDir)
	return err
}

// forgetFiles deletes a download's metadata and record.
func forgetFiles(stateDir string, h metainfo.Hash) error {
	var err error
	for _, ext := range []string{".torrent", ".json"} {
		p := filepath.Join(stateDir, "torrents", h.HexString()+ext)
		if rerr := os.Remove(p); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			err = errors.Join(err, rerr)
		}
	}
	return err
}
