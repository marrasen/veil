package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/access"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/gunimtest"
	"github.com/marrasen/gunim/widget"
	"github.com/marrasen/gunim/widget/dock"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/search"
	"github.com/marrasen/veil/settings"
)

// testApp is an app with no window, its tabs as Veil starts with them.
func testApp() *app {
	a := newApp()
	a.view = "main"
	a.s = settings.Settings{Folders: []settings.Folder{{Name: "d", Path: "/d"}}, Folder: "/d"}
	a.shown = []engine.Status{
		{Hash: "aa", Name: "Veil of Harbor 2024 1080p", HaveInfo: true, Size: 100, Done: 50, Dir: "/d"},
		{Hash: "bb", Name: "Another download", HaveInfo: true, Size: 100, Done: 10, Dir: "/d"},
	}
	return a
}

// Every search has a tab of its own, with its own words and results.
func TestSearchesKeepApart(t *testing.T) {
	a := testApp()
	a.s.Sites = []search.Source{{Name: "x"}}
	a.handle(OpenSearch{})
	one := a.lastTab
	a.handle(OpenSearch{})
	if a.lastTab != one || len(a.finds) != 1 {
		t.Fatalf("an empty search wasn't used: %v", a.tabs.Items())
	}
	a.handle(StartSearch{Tab: one, Words: "first"})
	a.handle(OpenSearch{})
	two := a.lastTab
	a.handle(StartSearch{Tab: two, Words: "second"})
	if one == two || a.finds[one].words != "first" || a.finds[two].words != "second" {
		t.Fatalf("%q says %q and %q %q", one, a.finds[one].words, two, a.finds[two].words)
	}
	if got := a.tabs.Items(); !slices.Equal(got, []string{tabDownloads, one, two}) {
		t.Errorf("the tabs are %v", got)
	}
	// Closed, nothing of a search stays.
	a.handle(dock.Close{ID: two})
	if a.finds[two] != nil || !a.tabs.Shows(one) {
		t.Errorf("after closing: %v, showing %v", a.finds, a.tabs.Shown(0))
	}
	a.forgetSearches()
	if len(a.finds) != 0 || !slices.Equal(a.tabs.Items(), []string{tabDownloads}) {
		t.Errorf("after forgetting: %v, tabs %v", a.finds, a.tabs.Items())
	}
}

// A download opens in one tab however often it is clicked. The tab goes with
// the download, and the downloads' own never closes.
func TestDetailsTab(t *testing.T) {
	a := testApp()
	id := detailsPrefix + "aa"
	a.handle(OpenDetails{Hash: "aa"})
	a.handle(dock.Show{ID: tabDownloads})
	a.handle(OpenDetails{Hash: "aa"})
	if got := a.tabs.Items(); !slices.Equal(got, []string{tabDownloads, id}) || !a.tabs.Shows(id) {
		t.Fatalf("the tabs are %v, showing %v", got, a.tabs.Shown(0))
	}
	a.closeTab(id)
	a.handle(dock.Close{ID: tabDownloads})
	if got := a.tabs.Items(); !slices.Equal(got, []string{tabDownloads}) || !a.tabs.Shows(tabDownloads) {
		t.Errorf("the tabs are %v, showing %v", got, a.tabs.Shown(0))
	}
}

// says reports whether a node under n has a name that starts with name.
func says(n *access.Node, name string) bool {
	return n != nil && (strings.HasPrefix(n.Name, name) || slices.ContainsFunc(n.Children, func(k *access.Node) bool { return says(k, name) }))
}

// The window shows what the application says through every way its tabs can
// go: opened, hidden and changed meanwhile, side by side, and closed.
func TestWindowShowsTabs(t *testing.T) {
	a := testApp()
	w := gunimtest.New(t, geom.Sz(960, 700), widget.NewSurface())
	w.PaintWhenLooked(false)
	registerMain(w, 0)
	var st *stage
	gunim.RegisterView(w, "probe", func(string) *probe { return &probe{func(f gunim.Frame) { st = theStage(f) }} }, func(*probe, string, *gunim.UI) {})
	c := w.Client()
	_ = c.Mount(gunim.Root, "probe", "probe", "")
	_ = c.Mount(gunim.Root, "main", "main", a.mainState())
	run := func(n int) {
		for range n {
			w.Frame(time.Second / 60)
		}
	}
	show := func() {
		_ = c.Update("main", a.mainState())
		run(60)
	}
	has := func(name string, want bool) {
		t.Helper()
		if ok := says(w.Access().Root, name); ok != want {
			t.Errorf("%q shows: %v, want %v", name, ok, want)
		}
	}
	run(60)
	has("Another download", true)

	// The name flies to its tab.
	a.handle(OpenDetails{Hash: "aa"})
	_ = c.Update("main", a.mainState())
	run(4)
	if at := st.titles["aa"]; at == nil || !at.owner.fly.Active() {
		t.Error("the name doesn't fly to its tab")
	}
	run(60)
	has("Another download", false)
	has("Downloads", true)

	// While it is hidden, the list loses a download and gains another.
	a.shown = []engine.Status{a.shown[0], {Hash: "cc", Name: "Third download", HaveInfo: true, Size: 100}}
	show()
	a.handle(dock.Show{ID: tabDownloads})
	a.tabsMoved()
	show()
	has("Another download", false)
	has("Third download", true)

	// Clicked again, a download whose tab is open behind comes to the front,
	// and so does any other tab asked for again.
	a.handle(OpenDetails{Hash: "aa"})
	show()
	has("Third download", false)
	has("Pause", true)
	a.openTab(tabDownloads)
	show()
	has("Third download", true)

	// Side by side, the name stands still in both.
	a.handle(dock.Move{ID: detailsPrefix + "aa", To: dock.Target{At: tabDownloads, Side: dock.Right}})
	show()
	if len(a.tabs.Shown(0)) != 2 {
		t.Fatalf("showing %v", a.tabs.Shown(0))
	}
	if st.titles["aa"] != nil {
		t.Error("the name flies between two that both show")
	}
	has("Third download", true)
	has("Pause", true)

	for _, in := range []gunim.Intent{OpenSearch{}, OpenServers{}, OpenBrowserSetup{}, OpenSites{}} {
		if _, ok := in.(OpenServers); ok {
			a.openTab(tabServers) // without asking Mullvad for its servers
		} else {
			a.handle(in)
		}
		show()
	}
	has("Recommend 4K copies first", true)
	for _, id := range a.tabs.Items() {
		a.closeTab(id)
		show()
	}
	has("Third download", true)
	gunimtest.Check(t, w)
}
