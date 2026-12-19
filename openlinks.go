package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/marrasen/veil/engine"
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
		case strings.EqualFold(filepath.Ext(a), ".torrent"), strings.EqualFold(filepath.Ext(a), shareExt):
			if fi, err := os.Stat(a); err == nil && fi.Mode().IsRegular() {
				out = append(out, a)
			}
		}
	}
	return out
}

// pendingLink is a download the user said yes to that waits for the
// VPN: a magnet link, or what a .torrent file holds and the file it came
// from, and the folder it goes to.
type pendingLink struct {
	link, original string
	torrent        []byte
	hash, dir      string
	// programs says the user was told it holds programs.
	programs bool
}

// takeLinks offers what was handed over.
func (a *app) takeLinks(args []string) {
	for _, l := range linkArgs(args) {
		if strings.HasPrefix(strings.ToLower(l), "magnet:") {
			a.offerMagnet(l)
		} else {
			a.offerFile(l)
		}
	}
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
		to := engine.Target{Dir: p.dir, Staging: a.s.Staging, Programs: p.programs}
		var err error
		if p.original == "" {
			err = a.eng.AddMagnet(p.link, to)
		} else {
			err = a.eng.AddTorrent(p.torrent, to)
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
