package main

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/access"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/gunimtest"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/settings"
)

// tableDownloads is one download in each state.
func tableDownloads() []engine.Status {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 12, 0, 0, 0, time.Local) }
	return []engine.Status{
		{Hash: "aa", Name: "Alpha", HaveInfo: true, Size: 300, Done: 150, DownRate: 5 << 20, UpRate: 1 << 20, Peers: 9, Health: engine.Health{Level: engine.HealthGood, Seeds: 3, Peers: 9, Reach: 1}, Dir: "/films", Added: day(3), Downloaded: 150, Uploaded: 15},
		{Hash: "bb", Name: "beta", HaveInfo: true, Size: 100, Done: 100, Completed: true, Peers: 2, Dir: "/shows", Added: day(1), Finished: day(2), Downloaded: 100, Uploaded: 400},
		{Hash: "cc", Name: "Gamma", HaveInfo: true, Size: 200, Done: 20, Paused: true, Dir: "/films", Added: day(2), Downloaded: 20},
		{Hash: "dd", Name: "delta", Dir: "/films"},
		{Hash: "ee", Name: "Epsilon", HaveInfo: true, Size: 50, Paused: true, Held: true, Programs: []string{"Epsilon.exe"}, Dir: "/shows", Added: day(4)},
	}
}

func tableItems() (out []tableItem) {
	for _, t := range tableDownloads() {
		out = append(out, tableItem{Status: t, Where: folderName(t.Dir, nil)})
	}
	return out
}

// Every column sorts both ways, and those without a value come last.
func TestSortDownloads(t *testing.T) {
	for _, c := range []struct {
		col  string
		desc bool
		want string
	}{
		{"", false, "aa bb dd ee cc"},
		{"name", true, "cc ee dd bb aa"},
		{"status", false, "ee aa dd cc bb"},
		{"size", false, "ee bb cc aa dd"},
		{"size", true, "aa cc bb ee dd"},
		{"down", true, "aa bb dd ee cc"},
		{"health", true, "aa bb dd ee cc"},
		{"added", false, "bb cc aa ee dd"},
		{"added", true, "ee aa cc bb dd"},
		{"finished", true, "bb aa dd ee cc"},
		{"left", false, "aa bb dd ee cc"},
		{"uploaded", true, "bb aa dd ee cc"},
		{"ratio", true, "bb aa cc dd ee"},
		{"folder", false, "aa dd cc bb ee"},
		{"gone", false, "aa bb dd ee cc"},
	} {
		items, got := tableItems(), ""
		slices.Reverse(items)
		sortItems(items, settings.Table{Sort: c.col, Desc: c.desc})
		for i, it := range items {
			if i > 0 {
				got += " "
			}
			got += it.Hash
		}
		if got != c.want {
			t.Errorf("by %q, desc %v: %s, want %s", c.col, c.desc, got, c.want)
		}
	}
}

// Each download is under one filter beside All.
func TestFilterDownloads(t *testing.T) {
	want := map[string]string{"aa": "Downloading", "bb": "Done", "cc": "Paused", "dd": "Downloading", "ee": "Stopped"}
	for _, it := range tableItems() {
		var in []string
		for _, f := range dlFilters[1:] {
			if f.has(it.state()) {
				in = append(in, f.title)
			}
		}
		if !slices.Equal(in, []string{want[it.Hash]}) {
			t.Errorf("%s is under %v, want %s", it.Name, in, want[it.Hash])
		}
	}
	a := tableItems()[0]
	for words, ok := range map[string]bool{"": true, "ALPH": true, "films alpha": true, "shows": false, "alpha beta": false} {
		if a.matches(words) != ok {
			t.Errorf("%q matches: %v", words, !ok)
		}
	}
}

func TestDay(t *testing.T) {
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.Local)
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-time.Hour), "Today 08:00"},
		{now.Add(-10 * time.Hour), "Yesterday 23:00"},
		{now.AddDate(0, 0, -2), "2026-12-17 09:00"},
	} {
		if got := day(c.at, now); got != c.want {
			t.Errorf("%v: %q, want %q", c.at, got, c.want)
		}
	}
}

// find returns the node under n whose name is name.
func find(n *access.Node, name string) *access.Node {
	if n == nil || n.Name == name {
		return n
	}
	for _, k := range n.Children {
		if f := find(k, name); f != nil {
			return f
		}
	}
	return nil
}

// The table in its window: a click on a title sorts, columns hide, the
// filters hold back rows, and the columns scroll sideways in a narrow one.
func TestTableInWindow(t *testing.T) {
	a := testApp()
	a.vpn, a.shown = PhaseDone, tableDownloads()
	a.cold = true // nothing is saved
	w := gunimtest.New(t, geom.Sz(1000, 700), widget.NewSurface())
	w.PaintWhenLooked(false)
	var v *downloadsView
	gunim.RegisterView(w, "downloads", func(s MainState) *downloadsView { v = newDownloads(); return v }, (*downloadsView).show)
	c := w.Client()
	_ = c.Mount(gunim.Root, "downloads", "downloads", a.mainState())
	run := func() {
		for range 60 {
			w.Frame(time.Second / 60)
		}
	}
	show := func() { _ = c.Update("downloads", a.mainState()); run() }
	rows := func() string {
		out := ""
		for _, k := range v.table.list.Keys() {
			out += string(k) + " "
		}
		return out
	}
	press := func(name string) {
		t.Helper()
		n := find(w.Access().Root, name)
		if n == nil {
			t.Fatalf("no %q in the window", name)
		}
		at := n.Bounds.Center()
		w.Input(input.PointerDown{Pos: at, Clicks: 1, Time: time.Now()})
		w.Input(input.PointerUp{Pos: at, Time: time.Now()})
		run()
	}
	show()
	if got := rows(); got != "aa bb dd ee cc " {
		t.Fatalf("by name: %s", got)
	}
	press("Size")
	if got := rows(); got != "aa cc bb ee dd " {
		t.Errorf("by size: %s", got)
	}
	press("Size")
	if got := rows(); got != "ee bb cc aa dd " {
		t.Errorf("by size, smallest first: %s", got)
	}
	// What the application says before it has heard doesn't undo it.
	show()
	if got := rows(); got != "ee bb cc aa dd " {
		t.Errorf("after an update: %s", got)
	}
	press("Paused 1")
	if got := rows(); got != "cc " {
		t.Errorf("paused: %s", got)
	}
	press("Stopped 1")
	if got := rows(); got != "ee " || !says(w.Access().Root, "Stopped: it contains a program") {
		t.Errorf("stopped: %s", got)
	}
	press(fmt.Sprintf("All %d", len(a.shown)))

	most := v.table.most()
	if most <= 0 {
		t.Fatal("all the columns fit in 1000")
	}
	a.s.Table = settings.Table{Hidden: []string{"down", "up", "left", "added", "finished", "downloaded", "uploaded", "ratio", "peers"}}
	show()
	if v.table.most() != 0 || v.table.shows(columnAt("down")) || !v.table.shows(columnAt("folder")) {
		t.Errorf("with columns hidden, %v wide in %v", v.table.wide, v.table.midW)
	}
	if got := rows(); got != "aa bb dd ee cc " {
		t.Errorf("as the application says: %s", got)
	}
	gunimtest.Check(t, w)
}

// Every column closes and opens with its graphs drawn all the way. A graph
// drawn with no width at all never ends, and takes all the memory.
func TestHideColumns(t *testing.T) {
	w := gunimtest.New(t, geom.Sz(1900, 500), widget.NewSurface())
	w.RegisterTheme(widget.Dark())
	var v *downloadsView
	gunim.RegisterView(w, "downloads", func(s MainState) *downloadsView {
		v = newDownloads()
		v.show(s, nil)
		return v
	}, (*downloadsView).show)
	s := MainState{VPN: PhaseDone, Torrents: tableDownloads(), Speeds: map[string]SpeedState{}}
	for _, t := range s.Torrents {
		s.Speeds[t.Hash] = SpeedState{Down: []float64{1e6, 2e6, 3e6}, Up: []float64{1e5, 2e5, 3e5}, Samples: 3}
	}
	c := w.Client()
	if err := c.Mount(gunim.Root, "d", "downloads", s); err != nil {
		t.Fatal(err)
	}
	run := func() {
		for range 60 {
			w.Frame(time.Second / 60)
		}
	}
	run()
	for i, col := range tableColumns {
		s.Table = settings.Table{Hidden: []string{col.id}}
		_ = c.Update("d", s)
		run()
		if v.table.shows(i) {
			t.Errorf("%s still shows", col.id)
		}
		s.Table = settings.Table{}
		_ = c.Update("d", s)
		run()
		if v.table.xs[i][1] < col.width-1 {
			t.Errorf("%s is %v wide again, not %v", col.id, v.table.xs[i][1], col.width)
		}
	}
}

// A click on a download marks it, and a double click or Enter opens it.
func TestClickMarksDownload(t *testing.T) {
	a := testApp()
	a.vpn, a.shown = PhaseDone, tableDownloads()
	a.cold = true
	w := gunimtest.New(t, geom.Sz(1000, 700), widget.NewSurface())
	w.PaintWhenLooked(false)
	var v *downloadsView
	gunim.RegisterView(w, "downloads", func(s MainState) *downloadsView { v = newDownloads(); return v }, (*downloadsView).show)
	c := w.Client()
	_ = c.Mount(gunim.Root, "downloads", "downloads", a.mainState())
	run := func() {
		for range 40 {
			w.Frame(time.Second / 60)
		}
	}
	run()
	opened := func() (out []string) {
		for {
			select {
			case e := <-c.Intents():
				if o, ok := e.Intent.(OpenDetails); ok {
					out = append(out, o.Hash)
				}
			default:
				return out
			}
		}
	}
	at := func(hash string) geom.Point {
		t.Helper()
		r, ok := widget.RowOf[*tableRow](v.table.list, widget.Key(hash))
		if !ok {
			t.Fatalf("no row for %s", hash)
		}
		n := find(w.Access().Root, r.Access().Name)
		if n == nil {
			t.Fatalf("row %s isn't in the window", hash)
		}
		// Left of the middle, on the name and not on a button.
		return geom.Pt(n.Bounds.Min.X+60, n.Bounds.Center().Y)
	}
	click := func(p geom.Point, clicks int) {
		w.Input(input.PointerDown{Pos: p, Clicks: clicks, Button: input.ButtonPrimary, Time: time.Now()})
		w.Input(input.PointerUp{Pos: p, Button: input.ButtonPrimary, Time: time.Now()})
		run()
	}
	click(at("bb"), 1)
	if got := opened(); len(got) != 0 || v.table.list.Selected() != "bb" {
		t.Errorf("a click opened %v and marked %q", got, v.table.list.Selected())
	}
	p := at("cc")
	click(p, 1)
	click(p, 2)
	if got := opened(); fmt.Sprint(got) != "[cc]" || v.table.list.Selected() != "cc" {
		t.Errorf("a double click opened %v and marked %q", got, v.table.list.Selected())
	}
	w.Input(input.KeyPress{Key: input.KeyEnter, Time: time.Now()})
	run()
	if got := opened(); fmt.Sprint(got) != "[cc]" {
		t.Errorf("Enter opened %v", got)
	}
}
