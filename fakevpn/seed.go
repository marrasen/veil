package fakevpn

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"

	"github.com/marrasen/veil/engine"
)

// SeedPort is the port the fake internet's seeder takes peers on.
const SeedPort = 6881

// SampleFile is one file of a sample download.
type SampleFile struct {
	Path string
	Size int64
}

// Sample is a download the fake internet shares.
type Sample struct {
	Name string
	Hash string
	// Magnet finds the seeder directly (x.pe), with no tracker or DHT.
	Magnet string
	// TorrentFile is a .torrent file for it, and Dir the folder the
	// seeder's copy of its files is in.
	TorrentFile string
	Dir         string
	eng         *engine.Engine
}

// Close stops sharing the sample.
func (s *Sample) Close() { s.eng.Close() }

// Seed makes a sample download of files filled from seed, in work, and
// shares it on the fake internet. The same name, files and seed make
// the same download, with the same hash, every time.
func (s *Server) Seed(work, name string, files []SampleFile, seed uint64) (*Sample, error) {
	dir := filepath.Join(work, "seed")
	root := filepath.Join(dir, name)
	src := rand.NewChaCha8([32]byte{byte(seed), byte(seed >> 8), byte(seed >> 16), byte(seed >> 24)})
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		out, err := os.Create(p)
		if err != nil {
			return nil, err
		}
		_, err = io.CopyN(out, src, f.Size)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, err
		}
	}
	info := metainfo.Info{PieceLength: 256 << 10}
	if err := info.BuildFromFilePath(root); err != nil {
		return nil, err
	}
	info.Name = name
	b, err := bencode.Marshal(info)
	if err != nil {
		return nil, err
	}
	mi := metainfo.MetaInfo{InfoBytes: b}
	tf := filepath.Join(work, name+".torrent")
	var torrent bytes.Buffer
	if err := mi.Write(&torrent); err != nil {
		return nil, err
	}
	if err := os.WriteFile(tf, torrent.Bytes(), 0o644); err != nil {
		return nil, err
	}
	eng, err := engine.New(s.side, filepath.Join(work, "seed-state"), engine.NewKey(), "", SeedPort)
	if err != nil {
		return nil, err
	}
	if err := eng.AddTorrent(torrent.Bytes(), engine.Target{Dir: dir, Programs: true}); err != nil {
		eng.Close()
		return nil, err
	}
	h := mi.HashInfoBytes().HexString()
	magnet := fmt.Sprintf("magnet:?xt=urn:btih:%s&dn=%s&x.pe=%s:%d", h, url.QueryEscape(name), ServerIP, SeedPort)
	return &Sample{Name: name, Hash: h, Magnet: magnet, TorrentFile: tf, Dir: dir, eng: eng}, nil
}
