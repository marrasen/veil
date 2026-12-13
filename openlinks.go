package main

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"github.com/marrasen/veil/links"
)

// Magnet links and .torrent files handed to Veil by Windows, as when one
// is clicked in Mullvad Browser. They wait until the VPN is up.

// linkArgs picks the magnet links and .torrent files out of a command
// line, leaving the program's name and flags.
func linkArgs(args []string) []string {
	var out []string
	for _, a := range args {
		switch {
		case strings.HasPrefix(strings.ToLower(a), "magnet:"):
			out = append(out, a)
		case strings.EqualFold(filepath.Ext(a), ".torrent"):
			if fi, err := os.Stat(a); err == nil && fi.Mode().IsRegular() {
				out = append(out, a)
			}
		}
	}
	return out
}

// pendingLink is a link handed over that waits for the VPN: a magnet
// link, or Veil's copy of a .torrent file and the file it came from.
type pendingLink struct {
	link, original string
}

// takeLinks queues what was handed over. A .torrent file is copied at
// once: a browser deletes its own copy when it closes.
func (a *app) takeLinks(args []string) {
	for _, l := range linkArgs(args) {
		original := ""
		if !strings.HasPrefix(strings.ToLower(l), "magnet:") {
			b, err := os.ReadFile(l)
			if err != nil || len(b) > 16<<20 {
				a.notice = "Couldn't read " + filepath.Base(l)
				continue
			}
			dir := filepath.Join(a.stateDir, "incoming")
			_ = os.MkdirAll(dir, 0o700)
			var id [8]byte
			_, _ = rand.Read(id[:])
			p := filepath.Join(dir, hex.EncodeToString(id[:])+".torrent")
			if err := os.WriteFile(p, b, 0o600); err != nil {
				a.notice = err.Error()
				continue
			}
			original, l = l, p
		}
		a.pending = append(a.pending, pendingLink{link: l, original: original})
	}
	a.addPending()
}

// addPending adds what waits, once the engine runs.
func (a *app) addPending() {
	if len(a.pending) == 0 {
		return
	}
	if a.eng == nil {
		a.notice = plural(len(a.pending), "download waits", "downloads wait") + " for the VPN to connect."
		return
	}
	var bad []string
	for _, p := range a.pending {
		var err error
		if p.original == "" {
			err = a.eng.AddMagnet(p.link, a.s.Folder)
		} else {
			err = a.eng.AddFile(p.link, a.s.Folder)
			_ = os.Remove(p.link)
			if err == nil {
				a.dropTorrentFile(p.original)
			}
		}
		if err != nil {
			bad = append(bad, err.Error())
		}
	}
	a.pending = nil
	if len(bad) > 0 {
		a.notice = "Not added: " + strings.Join(bad, "; ")
	} else {
		a.notice = ""
	}
	a.refresh()
}

// The browser page's part: making Veil the program for them.

// LinksState is how Windows hands magnet links and .torrent files over.
type LinksState struct {
	Magnet, Torrent bool
	// Tried says Veil registered itself this run, so a link still going
	// elsewhere is the user's own choice in Windows.
	Tried   bool
	Problem string
}

func (a *app) linksState() LinksState {
	exe, err := os.Executable()
	if err != nil {
		return LinksState{Problem: err.Error()}
	}
	m, t := links.Status(exe)
	return LinksState{Magnet: m, Torrent: t, Tried: a.linksTried, Problem: a.linksProblem}
}

func (a *app) registerLinks() {
	a.linksTried, a.linksProblem = true, ""
	exe, err := os.Executable()
	if err == nil {
		err = links.Register(exe)
	}
	if err != nil {
		a.linksProblem = err.Error()
	}
}
