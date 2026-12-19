package engine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"

	"github.com/marrasen/veil/programs"
)

// ProgramsIn names the programs among a torrent's files.
func ProgramsIn(info *metainfo.Info) []string {
	var out []string
	for _, f := range info.UpvertedFiles() {
		name := info.BestName()
		if p := f.BestPath(); len(p) > 0 {
			name = p[len(p)-1]
		}
		if programs.Is(name) {
			out = append(out, name)
		}
	}
	return out
}

// partExt is what the torrent library adds to the name of a file that
// isn't complete.
const partExt = ".part"

// deleteFiles deletes a download's own files in dir, and the folders that
// leaves empty. Anything else in those folders stays: a torrent may have
// the name of a folder the user had already.
func deleteFiles(dir string, info *metainfo.Info) error {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	// Windows refuses to delete a file that is open, as one may be for a
	// moment after the download stops.
	deadline := time.Now().Add(2 * time.Second)
	remove := func(p string) error {
		for {
			err := root.Remove(p)
			if err == nil || errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if time.Now().After(deadline) {
				return err
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	failed, folders := 0, map[string]bool{}
	for _, f := range info.UpvertedFiles() {
		var parts []string
		if n := info.BestName(); n != metainfo.NoName {
			parts = append(parts, n)
		}
		// The same path the library saved it at.
		p, perr := storage.ToSafeFilePath(append(parts, f.BestPath()...)...)
		if perr != nil || p == "." || !filepath.IsLocal(p) {
			continue
		}
		// In this order: the library may be taking partExt off right now.
		for _, p := range []string{p + partExt, p} {
			if rerr := remove(p); rerr != nil {
				failed++
				if err == nil {
					err = rerr
				}
			}
		}
		for d := filepath.Dir(p); d != "."; d = filepath.Dir(d) {
			folders[d] = true
		}
	}
	// The deepest first. One that isn't empty refuses.
	var order []string
	for d := range folders {
		order = append(order, d)
	}
	slices.SortFunc(order, func(a, b string) int { return len(b) - len(a) })
	for _, d := range order {
		_ = root.Remove(d)
	}
	if failed > 0 {
		return fmt.Errorf("%d of its files couldn't be deleted from %s (%w)", failed, dir, err)
	}
	return nil
}
