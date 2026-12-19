package main

import (
	"image/color"
	"math"
	"slices"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/anim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/paint"
	"github.com/marrasen/gunim/theme"
	"github.com/marrasen/gunim/widget"
)

// How Veil moves: from one view to the next, and where an icon or a
// title changes into another.

// screenSlide is how far a view slides as it comes and goes.
var screenSlide = theme.Length("veil.screen.slide", 48)

// The order of the views that fill the window. A later one comes in from
// the right, and going back comes in from the left. The lock comes down
// over them all and lifts off again. What is in a tab moves as the dock
// moves it.
const (
	depthSetup = iota
	depthMain
	depthLock
)

// stage is a window's views: the one shown, and those on their way out.
type stage struct {
	cur  *screenMotion
	gone []*screenMotion
	// titles are the names of downloads, by hash, for a flyingTitle to
	// find where to set out from.
	titles map[string]*titleAt
	// beside, where set, says a download's row and its page show side by
	// side, so its name stands in both.
	beside func(hash string) bool
}

type stageKey struct{}

// theStage is the stage of f's window.
func theStage(f gunim.Frame) *stage {
	return gunim.Local(f, stageKey{}, func() *stage { return &stage{titles: map[string]*titleAt{}} })
}

// screenMotion is how one view comes and goes. The view going fades and
// slides out first, and the next comes in once it has all but gone, so
// their words never show over each other.
type screenMotion struct {
	anim.Group
	depth int
	shown *anim.Float
	// side is where it comes from, or goes to while leaving is set.
	side    geom.Point
	leaving bool
	// lastInk is how solid it was when last asked whether it has gone.
	lastInk float32
}

// screen holds one of the window's views.
type screen[N gunim.Node] struct {
	*screenMotion
	view N
}

// registerScreen registers a view that fills the window.
func registerScreen[S any, N gunim.Node](w *gunim.Window, name string, depth int, build func(S) N, show func(N, S, *gunim.UI)) {
	gunim.RegisterView(w, name, func(s S) *screen[N] {
		m := &screenMotion{depth: depth, shown: anim.NewFloat(0)}
		m.Add(m.shown)
		return &screen[N]{screenMotion: m, view: build(s)}
	}, func(sc *screen[N], s S, u *gunim.UI) { show(sc.view, s, u) })
}

// enter makes m the view shown.
func (st *stage) enter(m *screenMotion) {
	old := st.cur
	st.cur = m
	st.gone = slices.DeleteFunc(st.gone, func(g *screenMotion) bool { return g == m })
	back := m.leaving
	m.leaving = false
	if old == nil {
		// The first comes up into place as the window opens.
		m.side = geom.Pt(0, 1)
		return
	}
	var from geom.Point
	switch {
	case m.depth == depthLock:
		from = geom.Pt(0, -1)
	case old.depth == depthLock:
		from = geom.Pt(0, 1)
	case m.depth > old.depth:
		from = geom.Pt(1, 0)
	default:
		from = geom.Pt(-1, 0)
	}
	if !back {
		// One turned round on its way out comes back the way it went.
		m.side = from
	}
	if !old.shown.Active() && old.shown.Value() > 0.5 {
		old.side = from.Mul(-1)
	}
}

// leave starts m on its way out.
func (st *stage) leave(m *screenMotion) {
	m.leaving, m.lastInk = true, -1
	st.gone = append(st.gone, m)
}

// clear says those going have faded enough for the next to come in.
func (st *stage) clear(th *theme.Live) bool {
	ok := true
	for _, g := range st.gone {
		ink := g.ink()
		if ink > widget.PageHandover.Get(th) || ink > g.lastInk {
			ok = false
		}
		g.lastInk = ink
	}
	if ok {
		st.gone = nil
	}
	return ok
}

func (m *screenMotion) ink() float32 {
	t := min(max(m.shown.Value(), 0), 1)
	if m.leaving {
		// Fading sooner than it moves.
		t *= float32(math.Sqrt(float64(t)))
	}
	return t
}

// Transition implements [gunim.Transitioner].
func (s *screen[N]) Transition(p gunim.Presence, f gunim.Frame) bool {
	st := theStage(f)
	m := s.screenMotion
	if p == gunim.Exiting {
		if !m.leaving {
			st.leave(m)
		}
		m.shown.Animate(0, widget.PageTurn.Get(f.Theme))
		return !m.shown.Active()
	}
	if p == gunim.Entering && (st.cur != m || m.leaving) {
		st.enter(m)
	}
	if m.shown.Target() < 1 {
		if !st.clear(f.Theme) {
			return false
		}
		m.shown.Animate(1, widget.Settle.Get(f.Theme))
	}
	return !m.shown.Active()
}

// Children implements [gunim.Composite].
func (s *screen[N]) Children() []gunim.Node { return []gunim.Node{s.view} }

// Layout implements [gunim.Node].
func (s *screen[N]) Layout(c gunim.Constraints, f gunim.Frame, kids gunim.Children) geom.Size {
	k := kids.At(0)
	size := k.Layout(c)
	away := (1 - min(max(s.shown.Value(), 0), 1)) * screenSlide.Get(f.Theme)
	k.Place(geom.Pt(s.side.X*away, s.side.Y*away))
	return size
}

// Paint implements [gunim.Node].
func (s *screen[N]) Paint(p *paint.Painter, _ gunim.Frame, box geom.Size, kids gunim.Children) {
	if t := s.ink(); t < 0.999 {
		defer p.Layer(paint.LayerOpts{Bounds: geom.Rect{Max: box.Point()}, Opacity: t})()
	}
	kids.At(0).Paint(p)
}

// swapIcon is an icon that turns into another: the one before shrinks
// and fades out as the next grows in.
type swapIcon struct {
	anim.Group
	cur, was *widget.Icon
	in       *anim.Float
	laid     bool
}

func newSwapIcon(ic *icon.Icon, color inkToken) *swapIcon {
	s := &swapIcon{cur: widget.NewIcon(ic, ""), in: anim.NewFloat(1)}
	s.cur.Color = color
	s.Add(s.in)
	return s
}

// set shows ic in color, and reports whether that is a change.
func (s *swapIcon) set(ic *icon.Icon, color inkToken) bool {
	if s.cur.Icon == ic && s.cur.Color.Key() == color.Key() {
		return false
	}
	next := widget.NewIcon(ic, "")
	next.Color, next.Size = color, s.cur.Size
	if s.laid {
		s.was = s.cur
		s.in.Jump(0)
	}
	s.cur = next
	return true
}

// Step implements [gunim.Animator].
func (s *swapIcon) Step(dt time.Duration) bool {
	moving := s.Group.Step(dt)
	if s.cur.Step(dt) {
		moving = true
	}
	if s.was != nil && s.was.Step(dt) {
		moving = true
	}
	return moving
}

// Ornament implements [gunim.Ornament].
func (s *swapIcon) Ornament() {}

// Layout implements [gunim.Node].
func (s *swapIcon) Layout(c gunim.Constraints, f gunim.Frame, kids gunim.Children) geom.Size {
	s.laid = true
	s.in.Animate(1, widget.Settle.Get(f.Theme))
	if !s.in.Active() {
		s.was = nil
	}
	return s.cur.Layout(c, f, kids)
}

// Paint implements [gunim.Node].
func (s *swapIcon) Paint(p *paint.Painter, f gunim.Frame, box geom.Size, kids gunim.Children) {
	t := min(max(s.in.Value(), 0), 1)
	if s.was != nil {
		paintScaled(p, box, 1-t, func() { s.was.Paint(p, f, box, kids) })
		paintScaled(p, box, t, func() { s.cur.Paint(p, f, box, kids) })
		return
	}
	s.cur.Paint(p, f, box, kids)
}

// paintScaled draws at t of its strength, and a little smaller the
// fainter it is.
func paintScaled(p *paint.Painter, box geom.Size, t float32, draw func()) {
	r := geom.Rect{Max: box.Point()}
	defer p.Push(paint.Scale(0.6+0.4*t, r.Center()))()
	defer p.Layer(paint.LayerOpts{Bounds: r, Opacity: t})()
	draw()
}

// inkToken is a colour from the theme.
type inkToken = theme.Token[color.NRGBA]

// flyingTitle is a download's name, which flies between its row in the
// list and the heading of its page, growing or shrinking on the way. A
// [widget.Hero] does the same between two views that are both there for a
// moment; here one leaves in the very frame the next comes.
type flyingTitle struct {
	anim.Group
	hash  string
	label *widget.Label
	fly   *anim.Float
	// from is where the flight set out, and fromScale how large the words
	// were there next to their own size here.
	from      geom.Point
	fromScale float32
	leaving   bool
}

// titleAt is where a download's name shows in the window. Of two, only the
// owner's is drawn.
type titleAt struct {
	owner *flyingTitle
	at    geom.Point
	size  float32
	frame uint64
}

func newFlyingTitle(hash string, l *widget.Label) *flyingTitle {
	t := &flyingTitle{hash: hash, label: l, fly: anim.NewFloat(1)}
	t.Add(t.fly)
	return t
}

// Children implements [gunim.Composite].
func (t *flyingTitle) Children() []gunim.Node { return []gunim.Node{t.label} }

// Transition implements [gunim.Transitioner]. Leaving, it holds nothing up.
func (t *flyingTitle) Transition(p gunim.Presence, _ gunim.Frame) bool {
	t.leaving = p == gunim.Exiting
	return true
}

// Layout implements [gunim.Node].
func (t *flyingTitle) Layout(c gunim.Constraints, _ gunim.Frame, kids gunim.Children) geom.Size {
	k := kids.At(0)
	size := k.Layout(c)
	k.Place(geom.Point{})
	return size
}

// shown is where the words are drawn, and how large, when their own place
// is at home.
func (t *flyingTitle) shown(home geom.Point) (geom.Point, float32) {
	v := t.fly.Value()
	return geom.Pt(t.from.X+(home.X-t.from.X)*v, t.from.Y+(home.Y-t.from.Y)*v), t.fromScale + (1-t.fromScale)*v
}

// Paint implements [gunim.Node].
func (t *flyingTitle) Paint(p *paint.Painter, f gunim.Frame, box geom.Size, kids gunim.Children) {
	home, size := p.Transform().Apply(geom.Point{}), t.label.Size.Get(f.Theme)
	st := theStage(f)
	if st.beside != nil && st.beside(t.hash) {
		delete(st.titles, t.hash)
		t.fly.Jump(1)
		kids.At(0).Paint(p)
		return
	}
	titles := st.titles
	was := titles[t.hash]
	switch {
	case was == nil || was.frame+2 < f.Number():
		was = &titleAt{owner: t}
		titles[t.hash] = was
	case was.owner != t && t.leaving:
		return
	case was.owner != t:
		was.owner = t
		// A row scrolled out of sight is no place to fly to.
		clip, clipped := p.Clip().Bounds()
		if !clipped || clip.Contains(home.Add(box.Point().Mul(0.5))) {
			t.from, t.fromScale = was.at, was.size/size
			t.fly.Jump(0)
			t.fly.Animate(1, widget.HeroMotion.Get(f.Theme))
		}
	}
	at, scale := home, float32(1)
	if t.fly.Active() {
		at, scale = t.shown(home)
		// Above both views, which fade beneath it.
		p.Float(func(p *paint.Painter) {
			defer p.Push(paint.Translate(at))()
			defer p.Push(paint.Scale(scale, geom.Point{}))()
			kids.At(0).Paint(p)
		})
	} else {
		kids.At(0).Paint(p)
	}
	was.at, was.size, was.frame = at, size*scale, f.Number()
}
