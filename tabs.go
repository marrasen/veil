package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/widget"
	"github.com/marrasen/gunim/widget/dock"
)

// Tabs: what Veil shows stands in tabs, which the user splits, moves about
// and drags out to windows of their own. This is the application's half:
// which tabs there are and where. Nothing of it is saved.

// The tabs there is one of. A search's is named "search-" and a number,
// and a download's details "details-" and its hash.
const (
	tabDownloads = "downloads"
	tabServers   = "servers"
	tabBrowser   = "browser"
	tabSites     = "sites"
	tabNotes     = "notes"

	searchPrefix  = "search-"
	detailsPrefix = "details-"
)

// Tab is a tab, and what it shows where it is in front of its group.
type Tab struct {
	ID, Title string
	// Badge is a word or two after the title, and Tone its colour.
	Badge string
	Tone  Phase
	// Paused and Held are how a download stands, for its tab's icon.
	Paused, Held, Done bool
	// Music says a search looks for music.
	Music bool

	Search  *SearchState
	Details *DetailsState
	Servers *ServersState
	Browser *BrowserState
	Sites   *SitesState
	Notes   *NotesState
}

// sideWindow is a window the user dragged tabs out to.
type sideWindow struct {
	w *gunim.Window
	c gunim.Client
}

type (
	// CloseNotice takes the notice away.
	CloseNotice struct{}
)

func init() {
	gunim.RegisterType[CloseNotice]("veil.closenotice")
}

func newTabs() dock.Layout { return dock.NewLayout(true, tabDownloads) }

// tabKind is what sort of tab id is.
func tabKind(id string) string {
	for _, p := range []string{searchPrefix, detailsPrefix} {
		if strings.HasPrefix(id, p) {
			return p
		}
	}
	return id
}

// openTab brings tab id to the front, making it where there is none: beside
// the tabs of its kind, or else beside the one used last.
func (a *app) openTab(id string) {
	a.notice = ""
	if win, ok := a.tabs.Show(id); ok {
		if s := a.sides[win]; s != nil {
			s.c.ToFront()
		}
		a.tabsMoved()
	} else {
		a.addTab(id)
	}
	a.lastTab = id
	a.front++
}

// addTab puts a new tab beside those of its kind, or the one used last.
func (a *app) addTab(id string) {
	to, beside := dock.Target{Index: -1}, ""
	for _, it := range a.tabs.Items() {
		if tabKind(it) == tabKind(id) {
			beside = it
		}
	}
	if beside == "" && a.tabs.Node(a.lastTab) != nil {
		beside = a.lastTab
	}
	if beside == "" {
		beside = tabDownloads
	}
	if g := a.tabs.GroupOf(beside); g != nil {
		i := slices.IndexFunc(g.Kids, func(n *dock.Node) bool { return n.ID == beside })
		a.opener[id] = g.Front
		to = dock.Target{At: g.ID, Index: i + 1}
	}
	if !a.tabs.Add(id, to) {
		a.tabs.Add(id, dock.Target{Index: -1})
	}
	a.tabsMoved()
}

// tabsMoved says the windows' tabs are to be shown again.
func (a *app) tabsMoved() { a.tabsRev++ }

// closeTab closes tab id, and what it did ends with it. The tab it was
// opened from comes back to the front.
func (a *app) closeTab(id string) {
	if id == tabDownloads || a.tabs.Node(id) == nil {
		return
	}
	back, shown := a.opener[id], a.tabs.Shows(id)
	g := a.tabs.GroupOf(id)
	a.tabs.Remove(id)
	if shown && g != nil && back != "" {
		if now := a.tabs.GroupOf(back); now != nil && now.ID == g.ID {
			a.tabs.Show(back)
		}
	}
	a.tabGone(id)
	a.tabsMoved()
}

// tabGone forgets what tab id, closed, was about.
func (a *app) tabGone(id string) {
	delete(a.opener, id)
	if f := a.finds[id]; f != nil {
		f.end("")
		delete(a.finds, id)
	}
	if id == tabServers {
		a.serverFilter = ""
	}
}

// moveTabs carries out what the user asked of the tabs in a window.
func (a *app) moveTabs(c dock.Change) {
	switch c := c.(type) {
	case dock.Show:
		a.tabs.Show(c.ID)
		a.lastTab = c.ID
	case dock.Close:
		a.closeTab(c.ID)
	case dock.New:
		id := a.newSearch()
		to := dock.Target{At: c.Group, Win: c.Win, Index: -1}
		if g := a.tabs.Node(c.Group); g != nil {
			a.opener[id] = g.Front
		}
		a.tabs.Add(id, to)
		a.lastTab = id
		a.front++
		a.tabsMoved()
	case dock.Detach:
		a.detachTab(c)
	default:
		a.tabs.Apply(c)
		a.tabsMoved()
	}
}

// detachTab gives a tab dragged out of every window one of its own.
func (a *app) detachTab(c dock.Detach) {
	defer a.tabsMoved()
	parent := a.w
	if s := a.sides[c.From]; s != nil {
		parent = s.w
	}
	next := a.tabs.Clone()
	win, ok := next.ToWindow(c.ID, nil)
	if !ok || !a.hasWindow() {
		return
	}
	size := geom.Sz(max(c.Size.W, 420), max(c.Size.H, 320))
	w, err := a.newWindow(win, gunim.WindowOptions{Parent: parent, Anchor: c.At, Size: size})
	if err != nil {
		a.notice = "Couldn't open a window: " + err.Error()
		return
	}
	a.tabs = next
	s := &sideWindow{w: w, c: w.Client()}
	a.sides[win] = s
	a.lastTab = c.ID
	if err := s.c.Mount(gunim.Root, "main", "main", a.mainState()); err != nil {
		a.notice = err.Error()
	}
	go func() {
		for ev := range s.c.Intents() {
			a.post(func(a *app) {
				if a.sides[win] == s && !a.locked {
					a.at = s.c
					a.handle(ev.Intent)
				}
			})
		}
		a.post(func(a *app) {
			if a.sides[win] == s {
				a.sideClosed(win)
			}
		})
	}()
}

// sideClosed closes the tabs of a window the user closed. The downloads go
// back to the main window.
func (a *app) sideClosed(win int) {
	c := a.sides[win].c
	delete(a.sides, win)
	for _, id := range a.tabs.CloseWindow(win) {
		if id == tabDownloads {
			a.tabs.Add(id, dock.Target{})
			continue
		}
		a.tabGone(id)
	}
	a.tabsMoved()
	a.dialogsClosed(c)
	a.publish()
}

// gatherTabs puts every tab back in the main window and closes the others.
func (a *app) gatherTabs() {
	if len(a.sides) == 0 {
		return
	}
	front := ""
	if w := a.tabs.Window(0); w != nil && w.Root != nil {
		if shown := a.tabs.Shown(0); len(shown) > 0 {
			front = shown[0]
		}
	}
	for win, s := range a.sides {
		delete(a.sides, win)
		for _, id := range a.tabs.CloseWindow(win) {
			a.tabs.Add(id, dock.Target{Index: -1})
		}
		s.c.Close()
		a.dialogsClosed(s.c)
	}
	if front != "" {
		a.tabs.Show(front)
	}
	a.at = a.c
	a.tabsMoved()
}

// closeEmpty closes the windows whose last tab went.
func (a *app) closeEmpty() {
	for win, s := range a.sides {
		if a.tabs.Window(win) == nil {
			delete(a.sides, win)
			s.c.Close()
			a.dialogsClosed(s.c)
		}
	}
}

// tabStates are the tabs, those that show with what they show.
func (a *app) tabStates() []Tab {
	var out []Tab
	for _, id := range a.tabs.Items() {
		t, shown := Tab{ID: id}, a.tabs.Shows(id)
		switch kind := tabKind(id); kind {
		case tabDownloads:
			t.Title = "Downloads"
			n := 0
			for _, d := range a.shown {
				if !d.Completed && !d.Paused {
					n++
				}
			}
			if n > 0 {
				t.Badge = strconv.Itoa(n)
			}
		case tabServers:
			t.Title = "Location"
			if shown {
				s := a.serversState()
				t.Servers = &s
			}
		case tabBrowser:
			t.Title = "Browser and links"
			if shown {
				s := a.browserState()
				t.Browser = &s
			}
		case tabSites:
			t.Title = "Search sites"
			if shown {
				t.Sites = &SitesState{Sites: slices.Clone(a.s.Sites), Prefer4K: a.s.Prefer4K, PreferMP3: a.s.PreferMP3}
			}
		case tabNotes:
			t.Title = "Notes"
			if n := a.openNotes(); n > 0 {
				t.Badge = strconv.Itoa(n)
			}
			if shown {
				s := a.notesState()
				t.Notes = &s
			}
		case searchPrefix:
			f := a.finds[id]
			if f == nil {
				continue
			}
			t.Title, t.Music = f.words, f.music
			switch {
			case f.words == "":
				t.Title = "New search"
			case f.running > 0:
				t.Badge, t.Tone = "…", PhaseWorking
			case f.says != "":
				t.Badge, t.Tone = "!", PhaseFailed
			default:
				t.Badge = strconv.Itoa(len(f.ranked.Works))
			}
			if shown {
				if f.state == nil {
					s := a.searchState(id)
					f.state = &s
				}
				t.Search = f.state
			}
		case detailsPrefix:
			hash := strings.TrimPrefix(id, kind)
			t.Title = "Download"
			for _, d := range a.shown {
				if d.Hash != hash {
					continue
				}
				t.Title, t.Paused, t.Held, t.Done = d.Name, d.Paused, d.Held, d.Completed
				if !d.Completed && d.HaveInfo && !d.Held {
					t.Badge = fmt.Sprintf("%.0f%%", d.Progress()*100)
				}
			}
			if shown {
				s := a.detailsState(hash)
				t.Details = &s
			}
		}
		out = append(out, t)
	}
	return out
}

// Dialogs open over the window they were asked for in.

// in is the window the user last did something in.
func (a *app) in() gunim.Client {
	for _, s := range a.sides {
		if s.c == a.at {
			return a.at
		}
	}
	return a.c
}

func (a *app) openDialog(id gunim.ID, view string, state any) {
	c := a.in()
	a.dialogs[id] = c
	_ = c.Mount(gunim.Root, id, view, state)
	_ = c.Focus(id)
}

// dropDialogs takes every dialog away.
func (a *app) dropDialogs() {
	for id, c := range a.dialogs {
		_ = c.Unmount(id)
	}
	clear(a.dialogs)
	a.offerShown, a.asked, a.importing = 0, AskState{}, ImportState{}
	a.noting = NoteDialog{}
	a.endEdit()
}

// dialogsClosed forgets the dialogs that closed with window c. An unanswered
// download is offered again, in the main window.
func (a *app) dialogsClosed(c gunim.Client) {
	for id, in := range a.dialogs {
		if in != c {
			continue
		}
		delete(a.dialogs, id)
		switch {
		case a.offerShown != 0 && id == offerID(a.offerShown):
			a.offerShown = 0
		case a.asked.ID != 0 && id == askID(a.asked.ID):
			a.asked = AskState{}
		case a.importing.ID != 0 && id == importID(a.importing.ID):
			a.importing = ImportState{}
		case a.editing.ID != 0 && id == siteID(a.editing.ID):
			a.endEdit()
		case a.noting.ID != 0 && id == noteID(a.noting.ID):
			a.noting = NoteDialog{}
		}
	}
	if a.hasWindow() {
		a.showOffer()
	}
}

// newWindow opens a window that shows the tabs of window win.
func (a *app) newWindow(win int, o gunim.WindowOptions) (*gunim.Window, error) {
	o.Title, o.Root, o.Icons = "Veil", widget.NewSurface(), markIcons(PhaseDone)
	o.MinSize = geom.Sz(360, 260)
	w, err := a.ga.NewWindow(o)
	if err != nil {
		return nil, err
	}
	w.RegisterTheme(widget.Dark())
	registerMain(w, win)
	registerAdd(w)
	registerAsk(w)
	registerImport(w)
	registerSite(w)
	registerNote(w)
	return w, nil
}
