package main

import (
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/marrasen/veil/procnet"
	"github.com/marrasen/veil/proxy"
)

// The program Veil helps set up.
const mullvadBrowserExe = "mullvadbrowser.exe"

// BrowserApp is one program seen using the browser proxy.
type BrowserApp struct {
	Exe, Name string
	// Requests counts every connection asked for, and Failed the ones
	// that couldn't be made.
	Requests, Failed int
	// NamesProxied says the program lets the proxy look names up, which
	// is what "Proxy DNS when using SOCKS v5" does. It is judged on the
	// latest requests, so ticking the box shows within a page or two.
	NamesProxied bool
	Last         time.Time
}

// BrowserState is what the browser page shows.
type BrowserState struct {
	Proxy string
	VPN   Phase
	Apps  []BrowserApp
	Now   time.Time
	Links LinksState
}

// browserLog collects which programs use the proxy. The proxy's
// goroutines write it, and serve's tick reads it.
type browserLog struct {
	mu   sync.Mutex
	apps map[string]*appLog
}

type appLog struct {
	BrowserApp
	// recent holds whether each of the latest requests came by name.
	recent []bool
}

const recentRequests = 20

func (l *browserLog) observe(r proxy.Request) {
	exe, err := procnet.Owner(r.Client)
	if err != nil || exe == "" {
		exe = "unknown"
	}
	key := strings.ToLower(exe)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.apps == nil {
		l.apps = map[string]*appLog{}
	}
	a := l.apps[key]
	if a == nil {
		a = &appLog{BrowserApp: BrowserApp{Exe: exe, Name: friendlyName(key)}}
		l.apps[key] = a
	}
	a.Requests++
	if r.Err != nil {
		a.Failed++
	}
	a.Last = time.Now()
	a.recent = append(a.recent, r.ByName)
	if len(a.recent) > recentRequests {
		a.recent = a.recent[len(a.recent)-recentRequests:]
	}
	byName := 0
	for _, b := range a.recent {
		if b {
			byName++
		}
	}
	// A page may link to an address given as a number, so allow a few.
	a.NamesProxied = byName*2 >= len(a.recent)
}

// snapshot lists the programs, Mullvad Browser first, then the most
// recent.
func (l *browserLog) snapshot() []BrowserApp {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []BrowserApp
	for _, a := range l.apps {
		out = append(out, a.BrowserApp)
	}
	slices.SortFunc(out, func(x, y BrowserApp) int {
		xm, ym := strings.EqualFold(x.Exe, mullvadBrowserExe), strings.EqualFold(y.Exe, mullvadBrowserExe)
		switch {
		case xm && !ym:
			return -1
		case ym && !xm:
			return 1
		}
		return y.Last.Compare(x.Last)
	})
	return out
}

func friendlyName(exe string) string {
	switch exe {
	case mullvadBrowserExe:
		return "Mullvad Browser"
	case "firefox.exe":
		return "Firefox or Tor Browser"
	case "chrome.exe":
		return "Chrome"
	case "msedge.exe":
		return "Edge"
	case "brave.exe":
		return "Brave"
	case "librewolf.exe":
		return "LibreWolf"
	case "unknown":
		return "A program Veil couldn't identify"
	}
	return exe
}
