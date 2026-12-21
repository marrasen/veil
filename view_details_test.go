package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/gunimtest"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/engine"
)

// A download's files sort by a click on a column's title, and a long list
// scrolls with the wheel, also when the files come after the tab opened.
func TestDetailsFiles(t *testing.T) {
	w := gunimtest.New(t, geom.Sz(900, 600), widget.NewSurface())
	w.PaintWhenLooked(false)
	var v *detailsView
	gunim.RegisterView(w, "d", func(s DetailsState) *detailsView { v = newDetails(s.Hash); return v }, (*detailsView).show)
	var files []engine.File
	for i := range 80 {
		files = append(files, engine.File{Path: fmt.Sprintf("File %02d.mkv", i), Size: int64((i * 37 % 80) + 1), Done: int64(i % 3)})
	}
	st := DetailsState{Hash: "aa", Found: true, Status: engine.Status{Hash: "aa", Name: "Alpha"}}
	c := w.Client()
	_ = c.Mount(gunim.Root, "d", "d", st)
	run := func() {
		for range 40 {
			w.Frame(time.Second / 60)
		}
	}
	run()
	st.Files = files
	_ = c.Update("d", st)
	run()
	first := func() string { return v.files[v.order[0]].Path }
	click := func(name string) {
		t.Helper()
		n := find(w.Access().Root, name)
		if n == nil {
			t.Fatalf("no %q in the window", name)
		}
		w.Input(input.PointerDown{Pos: n.Bounds.Center(), Clicks: 1, Button: input.ButtonPrimary, Time: time.Now()})
		w.Input(input.PointerUp{Pos: n.Bounds.Center(), Button: input.ButtonPrimary, Time: time.Now()})
		run()
	}
	row := find(w.Access().Root, "File 03.mkv")
	if row == nil {
		t.Fatal("no file rows")
	}
	w.Input(input.Scroll{Pos: row.Bounds.Center(), Delta: geom.Pt(0, -200), Time: time.Now()})
	run()
	if v.table.Offset() == 0 {
		t.Error("the wheel doesn't scroll the files")
	}
	click("Size")
	if got := first(); got != "File 00.mkv" {
		t.Errorf("smallest first: %s", got)
	}
	click("Size")
	if f := v.files[v.order[0]]; f.Size != 80 {
		t.Errorf("largest first: %+v", f)
	}
	click("File")
	if got := first(); got != "File 00.mkv" {
		t.Errorf("by name: %s", got)
	}
	click("File")
	if got := first(); got != "File 79.mkv" {
		t.Errorf("by name, backwards: %s", got)
	}
	// The order stays as the download goes on.
	st.Files[0].Done = 1
	_ = c.Update("d", st)
	run()
	if got := first(); got != "File 79.mkv" {
		t.Errorf("after an update: %s", got)
	}
	gunimtest.Check(t, w)
}
