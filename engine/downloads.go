package engine

import (
	"bytes"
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
	e.mu.Lock()
	for _, t := range e.cl.Torrents() {
		if _, moving := e.moving[t.InfoHash()]; !moving {
			e.count(t)
			e.noteFinished(t)
		}
	}
	e.saveCounts()
	e.mu.Unlock()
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
	// Programs says the user knows it holds programs and wants it.
	Programs bool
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

// AddTorrent starts a download from what a .torrent file holds. Veil
// keeps its own copy, so the file itself is not needed afterwards.
func (e *Engine) AddTorrent(b []byte, to Target) error {
	mi, err := metainfo.Load(bytes.NewReader(b))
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
	r := record{Dir: to.Dir, Staging: to.Staging, Magnet: magnet, Programs: to.Programs, Added: time.Now()}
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
		_ = e.vault.forget(spec.InfoHash)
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
	if r, ok := e.records[h]; ok {
		_ = e.vault.writeRecord(h, r)
	}
}

// keepMeta saves a download's metadata, unless it is saved already. The
// caller holds e.mu, and has checked the download is still listed.
func (e *Engine) keepMeta(h metainfo.Hash, mi *metainfo.MetaInfo) {
	path := e.vault.path(h, metaExt)
	if _, err := os.Stat(path); err == nil {
		return
	}
	var b bytes.Buffer
	if mi.Write(&b) == nil {
		_ = e.vault.write(path, b.Bytes())
	}
}

// start downloads everything once the torrent's metadata is in, and
// keeps the metadata so the download resumes on the next run. A download
// with a staging folder moves out of it once it is complete. One that
// holds programs is paused until the user lets it go on.
func (e *Engine) start(t *torrent.Torrent) {
	go func() {
		select {
		case <-t.GotInfo():
		case <-t.Closed():
			return
		case <-e.cl.Closed():
			return
		}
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
			e.programs[h] = ProgramsIn(t.Info())
			if len(e.programs[h]) > 0 && !r.Programs && !r.Paused {
				r.Paused = true
				e.records[h] = r
				e.writeRecord(h)
				e.pause(t)
			}
		}
		e.mu.Unlock()
		t.DownloadAll()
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
	e.count(t)
	e.noteFinished(t)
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
	e.count(t)
	delete(e.last, h)
	delete(e.counted, h)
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
		if !paused && len(e.programs[h]) > 0 {
			r.Programs = true
		}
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
			t.AddPeers(linkPeers(r.Magnet))
		}
	}
	return nil
}

// linkPeers are the peers a magnet link names. One tried just as its
// download was paused was turned away and forgotten, so they are told of
// again as it goes on.
func linkPeers(magnet string) (out []torrent.PeerInfo) {
	if magnet == "" {
		return nil
	}
	spec, err := torrent.TorrentSpecFromMagnetUri(magnet)
	if err != nil {
		return nil
	}
	for _, a := range spec.PeerAddrs {
		out = append(out, torrent.PeerInfo{Addr: torrent.StringAddr(a), Source: torrent.PeerSourceDirect, Trusted: true})
	}
	return out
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

// resume starts again the downloads of earlier runs.
func (e *Engine) resume() {
	recs, _ := filepath.Glob(filepath.Join(e.vault.dir, "*"+recordExt))
	for _, p := range recs {
		b, err := e.vault.read(p)
		var r record
		var h metainfo.Hash
		if err != nil || json.Unmarshal(b, &r) != nil || h.FromHexString(r.Hash) != nil {
			continue
		}
		if r.Dir == "" {
			// An earlier Veil had one folder, and kept only the metadata.
			r.Dir = e.oldDir
		}
		if b, err := e.vault.read(e.vault.path(h, metaExt)); err == nil {
			if mi, err := metainfo.Load(bytes.NewReader(b)); err == nil {
				if spec, err := specFrom(mi); err == nil {
					_ = e.add(spec, r, nil)
					continue
				}
			}
		}
		if r.Magnet != "" {
			if spec, err := torrent.TorrentSpecFromMagnetUri(r.Magnet); err == nil {
				_ = e.add(spec, r, nil)
			}
		}
	}
}

// ErrMoving says a download's files can't be deleted while they move out
// of the staging folder.
var ErrMoving = errors.New("its files are being moved right now. Try again once that is done")

// Remove stops a download and forgets it: its metadata, the magnet link
// it came from, the folder it went to and its record of done pieces all
// go. Only what it downloaded stays, unless files deletes that too.
func (e *Engine) Remove(hash string, files bool) error {
	var h metainfo.Hash
	if err := h.FromHexString(hash); err != nil {
		return err
	}
	e.mu.Lock()
	if _, moving := e.moving[h]; moving && files {
		e.mu.Unlock()
		return ErrMoving
	}
	// Unlisted, it can't start to move.
	r := e.records[h]
	delete(e.last, h)
	delete(e.counted, h)
	delete(e.unsaved, h)
	delete(e.lacking, h)
	delete(e.records, h)
	delete(e.problems, h)
	delete(e.programs, h)
	e.mu.Unlock()
	var info *metainfo.Info
	if t, ok := e.cl.Torrent(h); ok {
		info = t.Info()
		t.Drop()
	}
	err := e.vault.forget(h)
	if d, ok := e.pc.(storage.PieceCompletionTorrentDeleter); ok {
		err = errors.Join(err, d.DeleteTorrent(h))
	}
	if files && info != nil && r.where() != "" {
		err = errors.Join(err, deleteFiles(r.where(), info))
	}
	return err
}

// Forget removes what Veil keeps about a download while no engine runs,
// as Remove does. key is the one New takes.
func Forget(stateDir string, key []byte, hash string, files bool) error {
	var h metainfo.Hash
	if err := h.FromHexString(hash); err != nil {
		return err
	}
	v, err := openVault(stateDir, key)
	if err != nil {
		return err
	}
	err = Encrypt(stateDir, key)
	if files {
		err = errors.Join(err, v.deleteFiles(h))
	}
	err = errors.Join(err, v.forget(h))
	if pc, perr := v.pieces(); perr == nil {
		if d, ok := pc.(storage.PieceCompletionTorrentDeleter); ok {
			err = errors.Join(err, d.DeleteTorrent(h))
		}
		err = errors.Join(err, pc.Close())
	}
	scrub(stateDir)
	return err
}

// deleteFiles deletes what a download has downloaded, going by its
// record and metadata. Without metadata nothing was downloaded yet.
func (v *vault) deleteFiles(h metainfo.Hash) error {
	b, err := v.read(v.path(h, metaExt))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	var r record
	var info metainfo.Info
	if err == nil {
		var mi *metainfo.MetaInfo
		if mi, err = metainfo.Load(bytes.NewReader(b)); err == nil {
			info, err = mi.UnmarshalInfo()
		}
	}
	if err == nil {
		if b, err = v.read(v.path(h, recordExt)); err == nil {
			err = json.Unmarshal(b, &r)
		}
	}
	if err != nil || r.where() == "" {
		return errors.New("Veil couldn't tell which files it downloaded, so they are still there")
	}
	return deleteFiles(r.where(), &info)
}
