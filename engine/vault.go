package engine

import (
	"bytes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	g "github.com/anacrolix/generics"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"go.etcd.io/bbolt"
	"golang.org/x/crypto/chacha20poly1305"
)

// What Veil keeps about the downloads is encrypted, with a key that is
// among the settings and so behind the user's PIN or password. A
// download's info hash is enough to look up what it is, so it is in the
// clear nowhere either: files, and entries in the record of done pieces,
// go by an alias only the key can make. Still to be seen are how many
// downloads there are, how big their metadata is and which of their
// piece numbers are done.

// The files of a download, in the torrents folder, by its alias: its
// record, and its metadata.
const (
	recordExt = ".record"
	metaExt   = ".meta"
)

// NewKey makes a key for New.
func NewKey() []byte {
	k := make([]byte, chacha20poly1305.KeySize)
	_, _ = rand.Read(k) // never fails
	return k
}

type vault struct {
	// dir is the folder it is all in.
	dir   string
	names []byte
	aead  cipher.AEAD
}

func openVault(stateDir string, key []byte) (*vault, error) {
	if len(key) != chacha20poly1305.KeySize {
		return nil, errors.New("the key for the list of downloads is missing or damaged")
	}
	aead, err := chacha20poly1305.NewX(mac(key, "veil downloads: files"))
	if err != nil {
		return nil, err
	}
	return &vault{dir: torrentsDir(stateDir), names: mac(key, "veil downloads: names"), aead: aead}, nil
}

func torrentsDir(stateDir string) string { return filepath.Join(stateDir, "torrents") }

func mac(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// alias is what h goes by on disk.
func (v *vault) alias(h metainfo.Hash) (a metainfo.Hash) {
	copy(a[:], mac(v.names, string(h[:])))
	return a
}

func (v *vault) path(h metainfo.Hash, ext string) string {
	return filepath.Join(v.dir, v.alias(h).HexString()+ext)
}

// write encrypts b into a file, whole or not at all. The file's name is
// vouched for too, so one can't pass for another.
func (v *vault) write(path string, b []byte) error {
	nonce := make([]byte, chacha20poly1305.NonceSizeX)
	_, _ = rand.Read(nonce) // never fails
	sealed := v.aead.Seal(nonce, nonce, b, []byte(filepath.Base(path)))
	tmp := path + ".tmp"
	err := os.WriteFile(tmp, sealed, 0o600)
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

func (v *vault) read(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) < chacha20poly1305.NonceSizeX {
		return nil, errors.New("damaged")
	}
	n := chacha20poly1305.NonceSizeX
	return v.aead.Open(nil, b[:n], b[n:], []byte(filepath.Base(path)))
}

func (v *vault) writeRecord(h metainfo.Hash, r record) error {
	r.Hash = h.HexString()
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return v.write(v.path(h, recordExt), b)
}

// forget deletes a download's files, an earlier Veil's included.
func (v *vault) forget(h metainfo.Hash) error {
	var err error
	for _, p := range []string{v.path(h, metaExt), v.path(h, recordExt),
		filepath.Join(v.dir, h.HexString()+".torrent"), filepath.Join(v.dir, h.HexString()+".json")} {
		err = errors.Join(err, remove(p))
	}
	return err
}

// remove deletes a file that may not be there.
func remove(p string) error {
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// aliased is a record of done pieces that knows downloads by alias.
type aliased struct {
	storage.PieceCompletion
	v *vault
}

func (a aliased) Get(k metainfo.PieceKey) (storage.Completion, error) {
	k.InfoHash = a.v.alias(k.InfoHash)
	return a.PieceCompletion.Get(k)
}

func (a aliased) Set(k metainfo.PieceKey, done g.Option[bool]) error {
	k.InfoHash = a.v.alias(k.InfoHash)
	return a.PieceCompletion.Set(k, done)
}

func (a aliased) Persistent() bool {
	p, ok := a.PieceCompletion.(storage.PieceCompletionPersistenter)
	return ok && p.Persistent()
}

func (a aliased) DeleteTorrent(h metainfo.Hash) error {
	if d, ok := a.PieceCompletion.(storage.PieceCompletionTorrentDeleter); ok {
		return d.DeleteTorrent(a.v.alias(h))
	}
	return nil
}

// pieces opens the record of done pieces.
func (v *vault) pieces() (storage.PieceCompletion, error) {
	pc, err := storage.NewBoltPieceCompletion(v.dir)
	if err != nil {
		return nil, err
	}
	return aliased{pc, v}, nil
}

// encryptMu keeps two engines starting from encrypting the same files.
var encryptMu sync.Mutex

// Encrypt encrypts with key what an earlier Veil kept in the clear about
// the downloads, if there is any. Each file in the clear goes only once
// its encrypted copy is in place, so it can be cut short and run again.
func Encrypt(stateDir string, key []byte) error {
	v, err := openVault(stateDir, key)
	if err != nil {
		return err
	}
	encryptMu.Lock()
	defer encryptMu.Unlock()
	if err := v.encryptOld(stateDir); err != nil {
		return fmt.Errorf("couldn't encrypt the list of downloads: %w", err)
	}
	return nil
}

func (v *vault) encryptOld(stateDir string) error {
	if err := os.MkdirAll(v.dir, 0o700); err != nil {
		return err
	}
	if err := v.encryptOldPieces(stateDir); err != nil {
		return err
	}
	files, err := os.ReadDir(v.dir)
	if err != nil {
		return err
	}
	seen := map[metainfo.Hash]bool{}
	for _, f := range files {
		ext := filepath.Ext(f.Name())
		var h metainfo.Hash
		if ext != ".json" && ext != ".torrent" || h.FromHexString(strings.TrimSuffix(f.Name(), ext)) != nil || seen[h] {
			continue
		}
		seen[h] = true
		if err := v.encryptOldDownload(h); err != nil {
			return err
		}
	}
	return nil
}

func (v *vault) encryptOldDownload(h metainfo.Hash) error {
	oldRecord := filepath.Join(v.dir, h.HexString()+".json")
	oldMeta := filepath.Join(v.dir, h.HexString()+".torrent")
	rec, err := os.ReadFile(oldRecord)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	meta, err := os.ReadFile(oldMeta)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// Without a record, or with a damaged one, the folder stays unset:
	// see resume.
	var r record
	if json.Unmarshal(rec, &r) != nil {
		r = record{}
	}
	if len(meta) > 0 {
		if err := v.write(v.path(h, metaExt), meta); err != nil {
			return err
		}
	}
	if len(meta) > 0 || r.Magnet != "" {
		if err := v.writeRecord(h, r); err != nil {
			return err
		}
	}
	return errors.Join(remove(oldMeta), remove(oldRecord))
}

// encryptOldPieces moves an earlier Veil's record of done pieces, which
// was in the state folder, into the torrents folder, by alias.
func (v *vault) encryptOldPieces(stateDir string) error {
	old := filepath.Join(stateDir, boltFile)
	_ = os.Remove(old + ".new")
	if _, err := os.Stat(old); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	to := filepath.Join(v.dir, boltFile)
	if _, err := os.Stat(to); err == nil {
		return remove(old)
	}
	src, err := bbolt.Open(old, 0o600, &bbolt.Options{Timeout: time.Second, ReadOnly: true})
	if errors.Is(err, bbolt.ErrTimeout) {
		return err
	}
	if err != nil {
		// Damaged. Without it the pieces are checked again.
		return remove(old)
	}
	tmp := to + ".new"
	_ = os.Remove(tmp)
	dst, err := bbolt.Open(tmp, 0o600, &bbolt.Options{Timeout: time.Second})
	if err != nil {
		src.Close()
		return err
	}
	err = src.View(func(from *bbolt.Tx) error {
		return dst.Update(func(tx *bbolt.Tx) error {
			in := from.Bucket(piecesBucket)
			if in == nil {
				return nil
			}
			out, err := tx.CreateBucketIfNotExists(piecesBucket)
			if err != nil {
				return err
			}
			return in.ForEach(func(name, val []byte) error {
				if val != nil || len(name) != metainfo.HashSize {
					return nil
				}
				a := v.alias(metainfo.Hash(name))
				b, err := out.CreateBucketIfNotExists(a[:])
				if err != nil {
					return err
				}
				return in.Bucket(name).ForEach(func(k, val []byte) error {
					return b.Put(bytes.Clone(k), bytes.Clone(val))
				})
			})
		})
	})
	src.Close()
	if cerr := dst.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, to)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return remove(old)
}

// DropEncrypted deletes what is encrypted about the downloads, for when
// its key is gone and nothing can read it. What an earlier Veil left in
// the clear stays, for Encrypt.
func DropEncrypted(stateDir string) error {
	files, err := os.ReadDir(torrentsDir(stateDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for _, f := range files {
		if ext := filepath.Ext(f.Name()); ext != ".json" && ext != ".torrent" {
			err = errors.Join(err, remove(filepath.Join(torrentsDir(stateDir), f.Name())))
		}
	}
	return err
}
