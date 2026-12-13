package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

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

// Target is where a download goes: Dir, and Staging, when set, the
// folder it downloads in until it is complete. Then its files move to
// Dir.
type Target struct {
	Dir, Staging string
}

// AddMagnet starts a download from a magnet link.
func (e *Engine) AddMagnet(uri string, to Target) error {
	uri = strings.TrimSpace(uri)
	if !strings.HasPrefix(uri, "magnet:") {
		return errors.New("that is not a magnet link")
	}
	spec, err := torrent.TorrentSpecFromMagnetUri(uri)
	if err != nil {
		return err
	}
	return e.add(spec, newRecord(to, uri), nil)
}

// AddFile starts a download from a .torrent file. Veil keeps its own
// copy of what the file holds, so the file itself is not needed
// afterwards.
func (e *Engine) AddFile(path string, to Target) error {
	mi, err := metainfo.LoadFromFile(path)
	if err != nil {
		return err
	}
	spec, err := specFrom(mi)
	if err != nil {
		return err
	}
	return e.add(spec, newRecord(to, ""), mi)
}

// specFrom makes a download's spec from its metadata. The metadata the
// library hands back for a download that came from a magnet link carries
// an empty "piece layers" entry, which only a BitTorrent v2 download
// should have and the library then refuses; it is dropped here.
func specFrom(mi *metainfo.MetaInfo) (*torrent.TorrentSpec, error) {
	if len(mi.PieceLayers) == 0 {
		mi.PieceLayers = nil
	}
	return torrent.TorrentSpecFromMetaInfoErr(mi)
}

func newRecord(to Target, magnet string) record {
	r := record{Dir: to.Dir, Staging: to.Staging, Magnet: magnet}
	if r.Staging != "" && samePath(r.Staging, r.Dir) {
		r.Staging = ""
	}
	return r
}

func samePath(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }

// add starts a download. mi, when not nil, is its metadata, kept at once
// so the download resumes on the next run.
func (e *Engine) add(spec *torrent.TorrentSpec, r record, mi *metainfo.MetaInfo) error {
	if r.Dir == "" {
		return errors.New("no folder to download into")
	}
	if err := os.MkdirAll(r.where(), 0o755); err != nil {
		return err
	}
	e.mu.Lock()
	old, known := e.records[spec.InfoHash]
	e.mu.Unlock()
	if known {
		if !samePath(old.Dir, r.Dir) {
			return fmt.Errorf("that download is already in the list, going to %s", old.Dir)
		}
		return nil
	}
	e.mu.Lock()
	e.records[spec.InfoHash] = r
	e.writeRecord(spec.InfoHash)
	if mi != nil {
		e.keepMeta(spec.InfoHash, mi)
	}
	e.mu.Unlock()
	if err := e.run(spec, r); err != nil {
		e.mu.Lock()
		delete(e.records, spec.InfoHash)
		e.mu.Unlock()
		_ = forgetFiles(e.stateDir, spec.InfoHash)
		return err
	}
	return nil
}

// run puts a listed download in the client, saving where its record
// says it is now.
func (e *Engine) run(spec *torrent.TorrentSpec, r record) error {
	spec.Storage = e.storageFor(r.where())
	t, _, err := e.cl.AddTorrentSpec(spec)
	if err != nil {
		return err
	}
	if r.Paused {
		e.pause(t)
	}
	e.start(t)
	return nil
}

// writeRecord saves a download's record. The caller holds e.mu.
func (e *Engine) writeRecord(h metainfo.Hash) {
	r, ok := e.records[h]
	if !ok {
		return
	}
	if b, err := json.Marshal(r); err == nil {
		_ = os.WriteFile(e.recordPath(h), b, 0o600)
	}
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
// keeps the metadata so the download resumes on the next run. A download
// with a staging folder moves out of it once it is complete.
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
		if len(mi.PieceLayers) == 0 {
			mi.PieceLayers = nil
		}
		h := t.InfoHash()
		// Removed meanwhile, it leaves nothing behind.
		e.mu.Lock()
		r, ok := e.records[h]
		if ok {
			e.keepMeta(h, &mi)
		}
		e.mu.Unlock()
		if !ok || r.Staging == "" {
			return
		}
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for t.BytesCompleted() < t.Length() {
			select {
			case <-tick.C:
			case <-t.Closed():
				return
			case <-e.cl.Closed():
				return
			}
		}
		e.moveDone(t)
	}()
}

// moveDone moves a complete download's files from its staging folder to
// its folder, and goes on sharing it from there.
func (e *Engine) moveDone(t *torrent.Torrent) {
	h := t.InfoHash()
	e.mu.Lock()
	r, ok := e.records[h]
	if _, busy := e.moving[h]; !ok || busy || r.Staging == "" || !safeName(t.Name()) {
		e.mu.Unlock()
		return
	}
	st := e.statusOf(t)
	st.Moving = true
	e.moving[h] = st
	delete(e.problems, h)
	e.mu.Unlock()

	mi := t.Metainfo()
	name := t.Name()
	// The peers known now are told of again once it is back, so it goes
	// on sharing without waiting to find them.
	peers := t.KnownSwarm()
	t.Drop()
	err := moveTree(filepath.Join(r.Staging, name), filepath.Join(r.Dir, name))

	e.mu.Lock()
	delete(e.moving, h)
	// The client counts afresh for the download put back.
	delete(e.last, h)
	r, still := e.records[h]
	if still {
		if err != nil {
			e.problems[h] = "Couldn't move it to " + r.Dir + ": " + err.Error()
		} else {
			r.Staging = ""
			e.records[h] = r
			e.writeRecord(h)
		}
	}
	e.mu.Unlock()
	if !still {
		// Removed while it moved: its files stay wherever they got to.
		return
	}
	spec, serr := specFrom(&mi)
	if serr == nil {
		serr = e.run(spec, r)
	}
	if serr == nil {
		if t, ok := e.cl.Torrent(h); ok {
			t.AddPeers(peers)
		}
	}
	if serr != nil {
		e.mu.Lock()
		e.problems[h] = serr.Error()
		e.mu.Unlock()
	}
}

// moveTree moves a file or folder to dst, which must not exist yet.
// Across drives it copies, under a temporary name, then deletes src.
func moveTree(src, dst string) error {
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("%s is already there", dst)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	tmp := dst + ".veil-moving"
	_ = os.RemoveAll(tmp)
	if err := copyTree(src, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	return os.RemoveAll(src)
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyFile(p, to)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// SetPaused pauses a download, or lets it go on. Paused, it neither
// downloads nor shares, and stays paused on the next run.
func (e *Engine) SetPaused(hash string, paused bool) error {
	var h metainfo.Hash
	if err := h.FromHexString(hash); err != nil {
		return err
	}
	e.mu.Lock()
	r, ok := e.records[h]
	if ok {
		r.Paused = paused
		e.records[h] = r
		e.writeRecord(h)
		if st, moving := e.moving[h]; moving {
			st.Paused = paused
			e.moving[h] = st
		}
	}
	e.mu.Unlock()
	if t, ok := e.cl.Torrent(h); ok {
		if paused {
			e.pause(t)
		} else {
			e.unpause(t)
		}
	}
	return nil
}

func (e *Engine) pause(t *torrent.Torrent) {
	t.DisallowDataDownload()
	t.DisallowDataUpload()
	t.SetMaxEstablishedConns(0)
}

func (e *Engine) unpause(t *torrent.Torrent) {
	t.SetMaxEstablishedConns(e.conns)
	t.AllowDataDownload()
	t.AllowDataUpload()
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
			if spec, err := specFrom(mi); err == nil {
				_ = e.add(spec, r, nil)
			}
		} else if r.Magnet != "" {
			if spec, err := torrent.TorrentSpecFromMagnetUri(r.Magnet); err == nil {
				_ = e.add(spec, r, nil)
			}
		}
	}
	// An earlier Veil kept only the metadata, and had one folder.
	metas, _ := filepath.Glob(filepath.Join(e.stateDir, "torrents", "*.torrent"))
	for _, p := range metas {
		if hex := strings.TrimSuffix(filepath.Base(p), ".torrent"); !seen[hex] && e.oldDir != "" {
			_ = e.AddFile(p, Target{Dir: e.oldDir})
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
	delete(e.problems, h)
	e.mu.Unlock()
	err := forgetFiles(e.stateDir, h)
	if d, ok := e.pc.(storage.PieceCompletionTorrentDeleter); ok {
		err = errors.Join(err, d.DeleteTorrent(h))
	}
	if deleteFiles && safeName(name) && r.where() != "" {
		err = errors.Join(err, os.RemoveAll(filepath.Join(r.where(), name)))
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
