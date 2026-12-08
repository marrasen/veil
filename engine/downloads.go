package engine

import (
	"encoding/json"
	"errors"
	"fmt"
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
	return e.add(spec, record{Dir: dir, Magnet: uri})
}

// AddFile starts a download from a .torrent file, into dir.
func (e *Engine) AddFile(path, dir string) error {
	mi, err := metainfo.LoadFromFile(path)
	if err != nil {
		return err
	}
	spec, err := torrent.TorrentSpecFromMetaInfoErr(mi)
	if err != nil {
		return err
	}
	return e.add(spec, record{Dir: dir})
}

func (e *Engine) add(spec *torrent.TorrentSpec, r record) error {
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
	e.mu.Unlock()
	if b, err := json.Marshal(r); err == nil {
		_ = os.WriteFile(e.recordPath(t.InfoHash()), b, 0o600)
	}
	e.start(t)
	return nil
}

// start downloads everything once the torrent's metadata is in, and
// keeps the metadata so the download resumes on the next run.
func (e *Engine) start(t *torrent.Torrent) {
	go func() {
		select {
		case <-t.GotInfo():
		case <-e.cl.Closed():
			return
		}
		t.DownloadAll()
		path := e.metaPath(t.InfoHash())
		if _, err := os.Stat(path); err == nil {
			return
		}
		mi := t.Metainfo()
		if f, err := os.Create(path); err == nil {
			_ = mi.Write(f)
			f.Close()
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
				_ = e.add(spec, r)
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

// Remove stops a download and forgets it. With deleteFiles it also
// deletes what it downloaded.
func (e *Engine) Remove(hash string, deleteFiles bool) error {
	var h metainfo.Hash
	if err := h.FromHexString(hash); err != nil {
		return err
	}
	t, ok := e.cl.Torrent(h)
	if !ok {
		return nil
	}
	var name string
	if t.Info() != nil {
		name = t.Name()
	}
	t.Drop()
	_ = os.Remove(e.metaPath(h))
	_ = os.Remove(e.recordPath(h))
	e.mu.Lock()
	r := e.records[h]
	delete(e.last, h)
	delete(e.records, h)
	e.mu.Unlock()
	if deleteFiles && name != "" && r.Dir != "" && !strings.ContainsAny(name, `/\`) && name != "." && name != ".." {
		return os.RemoveAll(filepath.Join(r.Dir, name))
	}
	return nil
}
