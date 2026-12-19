package main

import (
	"testing"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/gunimtest"
	"github.com/marrasen/gunim/paint"
	"github.com/marrasen/gunim/theme"
	"github.com/marrasen/gunim/widget"
)

// Going from view to view, the words of two are never read over each
// other, nothing is left of the one before, and it all takes well under a
// second, also when the user turns round halfway.
func TestScreensTakeTurns(t *testing.T) {
	w := gunimtest.New(t, geom.Sz(840, 760), widget.NewSurface())
	w.PaintWhenLooked(false)
	reg := func(name string, depth int) {
		registerScreen(w, name, depth, func(string) *widget.Label { return widget.NewLabel(name) }, func(*widget.Label, string, *gunim.UI) {})
	}
	reg("main", depthMain)
	reg("page", depthPage)
	reg("sub", depthSubpage)
	reg("lock", depthLock)
	var st *stage
	gunim.RegisterView(w, "probe", func(string) *probe {
		return &probe{func(f gunim.Frame) { st = theStage(f) }}
	}, func(*probe, string, *gunim.UI) {})
	c := w.Client()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	all := map[*screenMotion]bool{}
	frame := func() {
		t.Helper()
		w.Frame(time.Second / 60)
		if st == nil || st.cur == nil {
			return
		}
		all[st.cur] = true
		solid := 0
		for m := range all {
			if m.ink() > widget.PageHandover.Get(theme.NewLive(widget.Dark()))+0.01 {
				solid++
			}
		}
		if solid > 1 {
			t.Fatalf("%d views show at once", solid)
		}
	}
	must(c.Mount(gunim.Root, "probe", "probe", ""))
	must(c.Mount(gunim.Root, "main", "main", ""))
	for range 60 {
		frame()
	}
	at := "main"
	for _, step := range []struct {
		to     string
		side   geom.Point
		frames int
	}{
		{"page", geom.Pt(1, 0), 60}, {"main", geom.Pt(-1, 0), 60}, {"lock", geom.Pt(0, -1), 60}, {"main", geom.Pt(0, 1), 60},
		{"page", geom.Pt(1, 0), 4}, {"sub", geom.Pt(1, 0), 3}, {"main", geom.Pt(-1, 0), 2}, {"page", geom.Point{}, 60},
	} {
		must(c.Unmount(gunim.ID(at)))
		must(c.Mount(gunim.Root, gunim.ID(step.to), step.to, ""))
		at = step.to
		for range step.frames {
			frame()
		}
		if step.frames < 60 {
			continue
		}
		if st.cur.ink() < 0.999 || len(st.gone) > 0 {
			t.Errorf("%s: ink %v, %d still going", at, st.cur.ink(), len(st.gone))
		}
		if step.side != (geom.Point{}) && st.cur.side != step.side {
			t.Errorf("%s came from %v; want %v", at, st.cur.side, step.side)
		}
	}
	gunimtest.Check(t, w)
}

// probe looks at each frame.
type probe struct{ look func(gunim.Frame) }

func (p *probe) Layout(_ gunim.Constraints, f gunim.Frame, _ gunim.Children) geom.Size {
	p.look(f)
	return geom.Size{}
}

func (p *probe) Paint(*paint.Painter, gunim.Frame, geom.Size, gunim.Children) {}

// A download's name flies from its row to the heading of its page, and
// back, from where it was and at the size it had, with no jump on the
// way, and only one of the two is drawn.
func TestNameFlies(t *testing.T) {
	w := gunimtest.New(t, geom.Sz(840, 760), widget.NewSurface())
	w.PaintWhenLooked(false)
	const name = "Veil of Harbor 2024 1080p"
	var title *flyingTitle
	registerScreen(w, "main", depthMain, func(string) *widget.Flex {
		title = newFlyingTitle("aa", widget.NewLabel(name))
		r := widget.Row(title, widget.NewButton("Pause")).Grow(title, 1)
		r.Cross = widget.CrossCenter
		above := widget.NewSpacer()
		c := widget.Column(above, r).Grow(above, 1)
		c.Cross = widget.CrossStretch
		return c
	}, func(*widget.Flex, string, *gunim.UI) {})
	registerScreen(w, "details", depthPage, func(string) *widget.Flex {
		l := widget.NewLabel(name)
		l.Size = widget.HeadingSize
		title = newFlyingTitle("aa", l)
		return widget.Column(title)
	}, func(*widget.Flex, string, *gunim.UI) {})
	var st *stage
	gunim.RegisterView(w, "probe", func(string) *probe { return &probe{func(f gunim.Frame) { st = theStage(f) }} }, func(*probe, string, *gunim.UI) {})
	c := w.Client()
	_ = c.Mount(gunim.Root, "probe", "probe", "")
	_ = c.Mount(gunim.Root, "main", "main", "")
	for range 90 {
		w.Frame(time.Second / 60)
	}
	fly := func(from, to string, size float32) {
		t.Helper()
		was := *st.titles["aa"]
		old := was.owner
		_ = c.Unmount(gunim.ID(from))
		_ = c.Mount(gunim.Root, gunim.ID(to), to, "")
		flew := 0
		for range 90 {
			w.Frame(time.Second / 60)
			now := *st.titles["aa"]
			if now.owner != title && now.owner != old {
				t.Fatalf("to %s: a stranger owns the name", to)
			}
			if title.fly.Active() {
				flew++
			}
			// 760 pixels in some 25 frames or more.
			if d := now.at.Sub(was.at); max(d.X, -d.X) > 90 || max(d.Y, -d.Y) > 90 || max(now.size-was.size, was.size-now.size) > 2 {
				t.Errorf("to %s: it jumped from %v at %v to %v at %v", to, was.at, was.size, now.at, now.size)
			}
			was = now
		}
		if flew < 10 || title.fly.Active() || was.owner != title || was.size != size {
			t.Errorf("to %s: flew %d frames, and ended at %+v", to, flew, was)
		}
	}
	fly("main", "details", 22)
	fly("details", "main", 14)
	gunimtest.Check(t, w)
}
