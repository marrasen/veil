package main

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/access"
	"github.com/marrasen/gunim/anim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/paint"
	"github.com/marrasen/gunim/text"
	"github.com/marrasen/gunim/theme"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/settings"
)

// The table of downloads. gunim's own tables hold text only; the rows here
// are nodes in a list, so they hold graphs, bars and buttons, and glide as
// they are sorted and filtered. The name stays in view at the left and the
// buttons at the right, and the columns between them scroll sideways where
// there is no room for them all.

// The table's measures.
const (
	rowHeight   = 44
	headHeight  = 30
	cellPad     = 8
	nameLeft    = 38 // past the status icon
	actionsWide = 112
	graphWide   = 52
	graphHigh   = 22
	sideBarHigh = 12
)

// speedSpan is how many seconds a row's graphs show.
const speedSpan = 60

// SpeedState is a download's latest speeds, newest last, and Samples how
// many were ever taken.
type SpeedState struct {
	Down, Up []float64
	Samples  int
}

// tableItem is what a row shows.
type tableItem struct {
	engine.Status
	Speed SpeedState
	// Offline says the VPN is off. Where is the folder's name.
	Offline bool
	Where   string
}

// The states a download is in, in the order they sort.
type dlState int

const (
	dlStopped dlState = iota
	dlProblem
	dlMoving
	dlRunning
	dlFinding
	dlWaiting
	dlPaused
	dlDone
)

func (t *tableItem) state() dlState {
	switch {
	case t.Held:
		return dlStopped
	case t.Problem != "":
		return dlProblem
	case t.Moving:
		return dlMoving
	case t.Completed:
		return dlDone
	case t.Paused:
		return dlPaused
	case t.Offline:
		return dlWaiting
	case !t.HaveInfo:
		return dlFinding
	}
	return dlRunning
}

// look is the state's icon and colour, and what it says.
func (t *tableItem) look() (ic *icon.Icon, ink inkToken, says string) {
	percent := fmt.Sprintf(" %.0f%%", t.Progress()*100)
	if !t.HaveInfo {
		percent = ""
	}
	switch t.state() {
	case dlStopped:
		return icon.ShieldAlert, badInk, "Stopped"
	case dlProblem:
		return icon.TriangleAlert, badInk, "Couldn't move"
	case dlMoving:
		return icon.FolderInput, widget.Accent, "Moving"
	case dlDone:
		switch {
		case t.Paused:
			return icon.CircleCheck, goodInk, "Done, paused"
		case t.UpRate >= 1024:
			return icon.CircleCheck, goodInk, "Sharing"
		}
		return icon.CircleCheck, goodInk, "Done"
	case dlPaused:
		return icon.CirclePause, faintInk, "Paused" + percent
	case dlWaiting:
		return icon.Hourglass, faintInk, "Waiting" + percent
	case dlFinding:
		return icon.CircleDashed, warnInk, "Finding details"
	}
	return icon.CircleArrowDown, widget.Accent, "Getting" + percent
}

// secondsLeft is how long is left at today's speed, and false where that
// can't be said.
func (t *tableItem) secondsLeft() (float64, bool) {
	if t.state() != dlRunning || t.DownRate <= 1024 {
		return 0, false
	}
	return float64(t.Size-t.Done) / t.DownRate, true
}

// tableColumn is a column of the table.
type tableColumn struct {
	id, title string
	width     float32
	// end lines it up at the right, as numbers are. desc sorts it with the
	// largest first as its title is first clicked.
	end, desc bool
	cmp       func(a, b *tableItem) int
	// known says whether a row has a value in the column: those without
	// come last, whichever way it is sorted.
	known func(t *tableItem) bool
	// says is the cell's text, for a cell of text.
	says func(t *tableItem) string
}

// by compares rows by one value.
func by[T cmp.Ordered](of func(t *tableItem) T) func(a, b *tableItem) int {
	return func(a, b *tableItem) int { return cmp.Compare(of(a), of(b)) }
}

const colName = "name"

var nameColumn = tableColumn{id: colName, title: "Name", cmp: by(func(t *tableItem) string { return strings.ToLower(t.Name) })}

// tableColumns are the columns after the name, in order.
var tableColumns = []tableColumn{
	{id: "status", title: "Status", width: 128, cmp: func(a, b *tableItem) int {
		return cmp.Or(cmp.Compare(a.state(), b.state()), cmp.Compare(a.Progress(), b.Progress()))
	}},
	{id: "size", title: "Size", width: 80, end: true, desc: true,
		cmp: by(func(t *tableItem) int64 { return t.Size }), known: func(t *tableItem) bool { return t.HaveInfo },
		says: func(t *tableItem) string { return size(t.Size) }},
	{id: "health", title: "Health", width: 104, desc: true,
		cmp: func(a, b *tableItem) int {
			return cmp.Or(cmp.Compare(a.Health.Level, b.Health.Level), cmp.Compare(a.Health.Seeds, b.Health.Seeds))
		},
		known: func(t *tableItem) bool { return t.health() > engine.HealthChecking }},
	{id: "down", title: "Download speed", width: 144, end: true, desc: true,
		cmp: by(func(t *tableItem) float64 { return t.DownRate })},
	{id: "up", title: "Upload speed", width: 144, end: true, desc: true,
		cmp: by(func(t *tableItem) float64 { return t.UpRate })},
	{id: "left", title: "Time left", width: 92, end: true,
		cmp:   by(func(t *tableItem) float64 { s, _ := t.secondsLeft(); return s }),
		known: func(t *tableItem) bool { _, ok := t.secondsLeft(); return ok },
		says:  func(t *tableItem) string { s, _ := t.secondsLeft(); return eta(s) }},
	{id: "added", title: "Added", width: 136, desc: true,
		cmp: func(a, b *tableItem) int { return a.Added.Compare(b.Added) }, known: func(t *tableItem) bool { return !t.Added.IsZero() },
		says: func(t *tableItem) string { return day(t.Added, time.Now()) }},
	{id: "finished", title: "Completed", width: 136, desc: true,
		cmp: func(a, b *tableItem) int { return a.Finished.Compare(b.Finished) }, known: func(t *tableItem) bool { return !t.Finished.IsZero() },
		says: func(t *tableItem) string { return day(t.Finished, time.Now()) }},
	{id: "downloaded", title: "Downloaded", width: 92, end: true, desc: true,
		cmp: by(func(t *tableItem) int64 { return t.Downloaded }), says: func(t *tableItem) string { return size(t.Downloaded) }},
	{id: "uploaded", title: "Uploaded", width: 92, end: true, desc: true,
		cmp: by(func(t *tableItem) int64 { return t.Uploaded }), says: func(t *tableItem) string { return size(t.Uploaded) }},
	{id: "ratio", title: "Ratio", width: 68, end: true, desc: true,
		cmp: by(func(t *tableItem) float64 { return t.Ratio() }), known: func(t *tableItem) bool { return t.Downloaded > 0 },
		says: func(t *tableItem) string { return fmt.Sprintf("%.2f", t.Ratio()) }},
	{id: "peers", title: "Peers", width: 68, end: true, desc: true,
		cmp: by(func(t *tableItem) int { return t.Peers }), says: func(t *tableItem) string { return fmt.Sprint(t.Peers) }},
	{id: "folder", title: "Folder", width: 140, cmp: by(func(t *tableItem) string { return strings.ToLower(t.Where) }),
		says: func(t *tableItem) string { return t.Where }},
}

// columnAt is the place of column id, or -1 for the name.
func columnAt(id string) int {
	return slices.IndexFunc(tableColumns, func(c tableColumn) bool { return c.id == id })
}

// cell is what the column says of t.
func (c *tableColumn) cell(t *tableItem) string {
	if c.known != nil && !c.known(t) {
		return "–"
	}
	return c.says(t)
}

// day is a date and time in few words.
func day(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	switch {
	case !t.Before(today) && t.Before(today.AddDate(0, 0, 1)):
		return "Today " + t.Format("15:04")
	case !t.Before(today.AddDate(0, 0, -1)) && t.Before(today):
		return "Yesterday " + t.Format("15:04")
	}
	return t.Format("2006-01-02 15:04")
}

// sortItems sorts by a column. Rows alike in it go by name.
func sortItems(items []tableItem, how settings.Table) {
	col := &nameColumn
	if i := columnAt(how.Sort); i >= 0 {
		col = &tableColumns[i]
	}
	slices.SortStableFunc(items, func(a, b tableItem) int {
		if col.known != nil {
			if ka, kb := col.known(&a), col.known(&b); ka != kb {
				if ka {
					return -1
				}
				return 1
			}
		}
		c := col.cmp(&a, &b)
		if how.Desc {
			c = -c
		}
		return cmp.Or(c, nameColumn.cmp(&a, &b), strings.Compare(a.Hash, b.Hash))
	})
}

// A dlFilter is a choice of which downloads show.
type dlFilter struct {
	title string
	has   func(s dlState) bool
}

var dlFilters = []dlFilter{
	{"All", func(dlState) bool { return true }},
	{"Downloading", func(s dlState) bool { return s == dlRunning || s == dlFinding || s == dlWaiting || s == dlMoving }},
	{"Paused", func(s dlState) bool { return s == dlPaused }},
	{"Done", func(s dlState) bool { return s == dlDone }},
	{"Stopped", func(s dlState) bool { return s == dlStopped || s == dlProblem }},
}

// matches says whether a download's name or folder has every word.
func (t *tableItem) matches(words string) bool {
	in := strings.ToLower(t.Name + "\n" + t.Where + "\n" + t.Dir)
	for _, w := range strings.Fields(strings.ToLower(words)) {
		if !strings.Contains(in, w) {
			return false
		}
	}
	return true
}

// folderName is what a download's folder is called.
func folderName(dir string, folders []settings.Folder) string {
	for _, f := range folders {
		if f.Path == dir && f.Name != "" && f.Name != f.Path {
			return f.Name
		}
	}
	if b := filepath.Base(dir); b != "." && b != string(filepath.Separator) {
		return b
	}
	return dir
}

// downloadTable is the titles, the rows under them, and a bar to scroll the
// columns sideways with.
type downloadTable struct {
	anim.Group
	head   *tableHead
	list   *widget.List
	scroll *widget.Scroll
	side   *sideBar
	how    settings.Table
	// clicked says the list's next activation is a single click on a row,
	// which marks it, and not Enter, which opens it.
	clicked bool
	// open is how far each column is there, from hidden to whole.
	open []*anim.Float
	// left is how far the columns are scrolled, and barIn how far the bar
	// has come in.
	left, barIn *anim.Float
	laid        bool

	// From the last layout: where the columns after the name start, the
	// room they have and the room they want, and each one's place in it.
	midX, midW, wide float32
	xs               [][2]float32
}

func newDownloadTable(onSort func(how settings.Table, u *gunim.UI)) *downloadTable {
	t := &downloadTable{list: widget.NewList(), left: anim.NewFloat(0), barIn: anim.NewFloat(0)}
	t.head = newTableHead(t, onSort)
	t.scroll = widget.NewScroll(t.list)
	t.side = &sideBar{t: t, lit: anim.NewFloat(0)}
	t.side.Add(t.side.lit)
	t.Add(t.left, t.barIn)
	for range tableColumns {
		o := anim.NewFloat(1)
		t.open = append(t.open, o)
		t.Add(o)
	}
	t.xs = make([][2]float32, len(tableColumns))
	return t
}

// set shows the table sorted and with the columns as how says.
func (t *downloadTable) set(how settings.Table, u *gunim.UI) {
	t.how = how
	for i, c := range tableColumns {
		to := float32(1)
		if slices.Contains(how.Hidden, c.id) {
			to = 0
		}
		if t.laid && u != nil {
			t.open[i].Animate(to, widget.Quick.Get(u.Theme()))
		} else {
			t.open[i].Jump(to)
		}
	}
}

// Children implements [gunim.Composite].
func (t *downloadTable) Children() []gunim.Node { return []gunim.Node{t.head, t.scroll, t.side} }

// Layout implements [gunim.Node].
func (t *downloadTable) Layout(c gunim.Constraints, f gunim.Frame, kids gunim.Children) geom.Size {
	own := c.Max
	t.wide = 0
	for i, col := range tableColumns {
		w := col.width * min(max(t.open[i].Value(), 0), 1)
		t.xs[i] = [2]float32{t.wide, w}
		t.wide += w
	}
	room := max(own.W-nameLeft-actionsWide, 0)
	name := min(max(room-t.wide, room*0.3, 170), room)
	t.midX, t.midW = nameLeft+name, room-name
	if most := t.most(); t.left.Target() > most {
		t.left.Jump(most)
	}
	bar := float32(0)
	if t.most() > 0.5 && t.midW > 0 {
		bar = 1
	}
	if t.laid {
		t.barIn.Animate(bar, widget.Quick.Get(f.Theme))
	} else {
		t.barIn.Jump(bar)
	}
	t.laid = true
	low := sideBarHigh * min(max(t.barIn.Value(), 0), 1)
	kids.At(0).Layout(gunim.Tight(geom.Sz(own.W, headHeight)))
	kids.At(0).Place(geom.Point{})
	kids.At(1).Layout(gunim.Tight(geom.Sz(own.W, max(own.H-headHeight-low, 0))))
	kids.At(1).Place(geom.Pt(0, headHeight))
	kids.At(2).Layout(gunim.Tight(geom.Sz(t.midW, low)))
	kids.At(2).Place(geom.Pt(t.midX, own.H-low))
	return own
}

// Paint implements [gunim.Node].
func (t *downloadTable) Paint(p *paint.Painter, _ gunim.Frame, _ geom.Size, kids gunim.Children) {
	for k := range kids.All {
		k.Paint(p)
	}
}

// most is how far the columns can scroll.
func (t *downloadTable) most() float32 { return max(t.wide-t.midW, 0) }

// x is where column i stands in the table.
func (t *downloadTable) x(i int) float32 { return t.midX + t.xs[i][0] - t.left.Value() }

// shows says whether any of column i is in view.
func (t *downloadTable) shows(i int) bool {
	x := t.x(i)
	return t.xs[i][1] > 0.5 && x < t.midX+t.midW && x+t.xs[i][1] > t.midX
}

// clip confines drawing to where the columns show, h tall.
func (t *downloadTable) clip(p *paint.Painter, h float32) func() {
	return p.Layer(paint.LayerOpts{Bounds: geom.Rc(t.midX, 0, t.midW, h), Opacity: 1, Clip: true})
}

// scrollTo scrolls the columns, and reports whether they move.
func (t *downloadTable) scrollTo(x float32, glide bool, u *gunim.UI) bool {
	x = min(max(x, 0), t.most())
	if x == t.left.Target() {
		return false
	}
	if glide {
		t.left.Animate(x, widget.Quick.Get(u.Theme()))
	} else {
		t.left.Jump(x)
	}
	u.Invalidate()
	return true
}

// wheel scrolls sideways for a sideways wheel, or one turned with Shift
// held. It leaves the rest to the rows.
func (t *downloadTable) wheel(e input.Scroll, u *gunim.UI) bool {
	dx, dy := e.Delta.X, e.Delta.Y
	if e.Mods.Has(input.ModShift) && dx == 0 {
		dx, dy = dy, 0
	}
	if dx == 0 || t.most() == 0 {
		return false
	}
	t.scrollTo(t.left.Target()-dx, !e.Touch, u)
	return dy == 0
}

// ScrollsAlong implements [gunim.WheelScroller].
func (t *downloadTable) ScrollsAlong(delta geom.Point) bool { return delta.X != 0 && t.most() > 0 }

// Handle implements [gunim.Handler]: Left and Right scroll the columns.
func (t *downloadTable) Handle(e input.Event, u *gunim.UI) bool {
	switch e := e.(type) {
	case input.Scroll:
		return t.wheel(e, u)
	case input.KeyPress:
		switch {
		case e.Mods.Has(input.ModControl), e.Mods.Has(input.ModAlt):
		case e.Key == input.KeyLeft:
			return t.scrollTo(t.left.Target()-80, true, u)
		case e.Key == input.KeyRight:
			return t.scrollTo(t.left.Target()+80, true, u)
		}
	}
	return false
}

// rowAt is the download whose row is at pos in the window.
func (t *downloadTable) rowAt(pos geom.Point, u *gunim.UI) *tableRow {
	if in, ok := u.Bounds(t.scroll); !ok || !in.Contains(pos) {
		return nil
	}
	for _, k := range t.list.Keys() {
		if r, ok := widget.RowOf[*tableRow](t.list, k); ok {
			if b, ok := u.Bounds(r); ok && b.Contains(pos) {
				return r
			}
		}
	}
	return nil
}

// sideBar scrolls the columns sideways, where they don't all fit.
type sideBar struct {
	anim.Group
	t    *downloadTable
	lit  *anim.Float
	held bool
	// grab is where the press was, and from how far the columns were
	// scrolled then.
	grab, from float32
}

// thumb is where the bar's thumb starts in a bar w wide, and its width.
func (s *sideBar) thumb(w float32) (x, wide float32) {
	t := s.t
	if t.wide <= 0 || t.most() <= 0 {
		return 0, w
	}
	wide = min(max(w*t.midW/t.wide, 28), w)
	return (w - wide) * t.left.Value() / t.most(), wide
}

// Layout implements [gunim.Node].
func (s *sideBar) Layout(c gunim.Constraints, _ gunim.Frame, _ gunim.Children) geom.Size {
	return c.Max
}

// Paint implements [gunim.Node].
func (s *sideBar) Paint(p *paint.Painter, f gunim.Frame, box geom.Size, _ gunim.Children) {
	in := min(max(s.t.barIn.Value(), 0), 1)
	if in < 0.01 || box.W <= 0 {
		return
	}
	x, w := s.thumb(box.W)
	lit := min(max(s.lit.Value(), 0), 1)
	h := 4 + 3*lit
	ink := widget.Ink.Get(f.Theme)
	ink.A = uint8((0x38 + 0x38*lit) * in)
	p.RRect(geom.Rc(x, box.H-h-2, w, h), h/2, paint.Solid(ink))
}

// Handle implements [gunim.Handler]: a drag of the thumb, or a press beside
// it, which brings it there.
func (s *sideBar) Handle(e input.Event, u *gunim.UI) bool {
	b, ok := u.Bounds(s)
	if !ok {
		return false
	}
	width := b.Size().W
	x, w := s.thumb(width)
	light := func() {
		to := float32(0)
		if s.held {
			to = 1
		}
		s.lit.Animate(to, widget.Quick.Get(u.Theme()))
		u.Invalidate()
	}
	switch e := e.(type) {
	case input.PointerEnter:
		s.lit.Animate(1, widget.Quick.Get(u.Theme()))
		u.Invalidate()
		return false
	case input.PointerLeave:
		light()
		return false
	case input.PointerDown:
		if e.Button != input.ButtonPrimary {
			return false
		}
		if width > w && (e.Pos.X < x || e.Pos.X > x+w) {
			s.t.scrollTo((e.Pos.X-w/2)/(width-w)*s.t.most(), true, u)
		}
		s.held, s.grab, s.from = true, e.Pos.X, s.t.left.Target()
		light()
		return true
	case input.PointerMove:
		if !s.held || width <= w {
			return false
		}
		s.t.scrollTo(s.from+(e.Pos.X-s.grab)/(width-w)*s.t.most(), false, u)
		return true
	case input.PointerUp:
		if !s.held {
			return false
		}
		s.held = false
		light()
		return true
	}
	return false
}

// tableHead is the columns' titles. A click on one sorts by it, and again
// the other way round.
type tableHead struct {
	anim.Group
	t      *downloadTable
	onSort func(how settings.Table, u *gunim.UI)
	click  widget.Clicker
	// The name's title and arrow come first, then each column's. lit is how
	// far each arrow shows.
	titles []*widget.Label
	arrows []*swapIcon
	lit    []*anim.Float
}

func newTableHead(t *downloadTable, onSort func(how settings.Table, u *gunim.UI)) *tableHead {
	h := &tableHead{t: t, onSort: onSort}
	for i := range len(tableColumns) + 1 {
		l := widget.NewLabel(h.column(i).title)
		l.Size, l.Color, l.MaxLines, l.Fades = smallText, faintInk, 1, true
		a := newSwapIcon(icon.ChevronUp, widget.Accent)
		a.cur.Size = smallText
		lit := anim.NewFloat(0)
		h.Add(lit)
		h.titles, h.arrows, h.lit = append(h.titles, l), append(h.arrows, a), append(h.lit, lit)
	}
	return h
}

// column is the column of title i.
func (h *tableHead) column(i int) *tableColumn {
	if i == 0 {
		return &nameColumn
	}
	return &tableColumns[i-1]
}

// sorted says whether the rows are sorted by title i's column.
func (h *tableHead) sorted(i int) bool { return columnAt(h.t.how.Sort) == i-1 }

// Children implements [gunim.Composite].
func (h *tableHead) Children() []gunim.Node {
	var out []gunim.Node
	for i := range h.titles {
		out = append(out, h.titles[i], h.arrows[i])
	}
	return out
}

// place is title i's left edge and width.
func (h *tableHead) place(i int) (x, w float32) {
	if i == 0 {
		return nameLeft - cellPad, h.t.midX - nameLeft + cellPad
	}
	return h.t.x(i - 1), h.t.xs[i-1][1]
}

// Layout implements [gunim.Node].
func (h *tableHead) Layout(c gunim.Constraints, f gunim.Frame, kids gunim.Children) geom.Size {
	for i := range h.titles {
		to, ink, ic := float32(0), faintInk, icon.ChevronUp
		if h.sorted(i) {
			to, ink = 1, widget.Ink
			if h.t.how.Desc {
				ic = icon.ChevronDown
			}
			h.arrows[i].set(ic, widget.Accent)
		}
		h.titles[i].Color = ink
		h.lit[i].Animate(to, widget.Quick.Get(f.Theme))
		x, w := h.place(i)
		title, arrow := kids.At(2*i), kids.At(2*i+1)
		a := arrow.Layout(gunim.Loose(geom.Sz(16, headHeight)))
		// The arrow's room is there as far as it shows.
		room := (a.W + 3) * min(max(h.lit[i].Value(), 0), 1)
		s := title.Layout(gunim.Loose(geom.Sz(max(w-2*cellPad-room, 0), headHeight)))
		at := x + cellPad
		if h.column(i).end {
			at = x + w - cellPad - room - s.W
		}
		title.Place(geom.Pt(at, (headHeight-s.H)/2))
		arrow.Place(geom.Pt(at+s.W+3, (headHeight-a.H)/2))
	}
	return c.Max
}

// Paint implements [gunim.Node].
func (h *tableHead) Paint(p *paint.Painter, f gunim.Frame, box geom.Size, kids gunim.Children) {
	draw := func(i int) {
		kids.At(2 * i).Paint(p)
		if lit := min(max(h.lit[i].Value(), 0), 1); lit > 0.01 {
			defer p.Layer(paint.LayerOpts{Bounds: geom.Rect{Max: box.Point()}, Opacity: lit})()
			kids.At(2*i + 1).Paint(p)
		}
	}
	draw(0)
	func() {
		defer h.t.clip(p, box.H)()
		for i := range tableColumns {
			if h.t.shows(i) {
				draw(i + 1)
			}
		}
	}()
	rule := widget.Ink.Get(f.Theme)
	rule.A = 0x17
	p.RRect(geom.Rc(0, box.H-1, box.W, 1), 0, paint.Solid(rule))
}

// at is the title at p, or -1.
func (h *tableHead) at(p geom.Point) int {
	t := h.t
	switch {
	case p.Y < 0 || p.Y >= headHeight || p.X < 0:
		return -1
	case p.X < t.midX:
		return 0
	case p.X >= t.midX+t.midW:
		return -1
	}
	for i := range tableColumns {
		if x := t.x(i); p.X >= x && p.X < x+t.xs[i][1] {
			return i + 1
		}
	}
	return -1
}

// Handle implements [gunim.Handler].
func (h *tableHead) Handle(e input.Event, u *gunim.UI) bool {
	switch e := e.(type) {
	case input.Scroll:
		return h.t.wheel(e, u)
	case input.PointerDown:
		i := h.at(e.Pos)
		if i < 0 || e.Button != input.ButtonPrimary {
			return false
		}
		h.click.Press(e, i)
		return true
	case input.PointerUp:
		if i := h.at(e.Pos); h.click.Release(e, i) {
			h.sort(i, u)
		}
		return true
	}
	return false
}

// sort sorts by title i's column, the other way round where it is already.
func (h *tableHead) sort(i int, u *gunim.UI) {
	how, col := h.t.how, h.column(i)
	if h.sorted(i) {
		how.Desc = !how.Desc
	} else {
		how.Desc = col.desc
	}
	how.Sort = col.id
	h.onSort(how, u)
}

// Access implements [gunim.Accessible].
func (h *tableHead) Access() access.Info {
	info := access.Info{Role: access.RoleRow, Name: "Column titles", Leaf: true}
	for i := range h.titles {
		x, w := h.place(i)
		part := access.Info{Role: access.RoleColumnHeader, Name: h.column(i).title,
			Bounds: geom.Rc(x, 0, w, headHeight), Actions: []string{access.ActionPress}}
		if h.sorted(i) {
			part.Description = "sorted, smallest first"
			if h.t.how.Desc {
				part.Description = "sorted, largest first"
			}
		}
		info.Parts = append(info.Parts, part)
	}
	return info
}

// AccessAct implements [gunim.AccessActor].
func (h *tableHead) AccessAct(r access.Request, u *gunim.UI) bool {
	if r.Action != access.ActionPress || r.Part < 0 || r.Part >= len(h.titles) {
		return false
	}
	h.sort(r.Part, u)
	return true
}

// tableRow is one download in the table.
type tableRow struct {
	t    *downloadTable
	item tableItem

	mark   *swapIcon
	name   *widget.Label
	title  *widget.Tooltip
	where  *widget.Tooltip
	pause  *widget.IconButton
	reveal *widget.IconButton
	remove *widget.IconButton
	// note says more under the row, as why a download was stopped.
	note  *widget.Label
	noteF *widget.Fold

	status   *widget.Label
	bar      *widget.ProgressBar
	down, up *speedCell
	health   *healthCell
	healthT  *widget.Tooltip
	// cells are the columns' nodes, and texts those that are only text.
	cells []gunim.Node
	texts map[int]*widget.Label
	// samples counts the speeds the graphs have been given.
	samples int
}

// The row's children before its columns' cells.
const (
	kidMark = iota
	kidTitle
	kidPause
	kidReveal
	kidRemove
	kidNote
	kidCells
)

func newTableRow(t *downloadTable, it tableItem) *tableRow {
	r := &tableRow{t: t, name: widget.NewLabel(""), status: widget.NewLabel(""), bar: widget.NewProgressBar(),
		note: widget.NewLabel(""), texts: map[int]*widget.Label{}, down: newSpeedCell(widget.Accent), up: newSpeedCell(goodInk)}
	ic, ink, _ := it.look()
	r.mark = newSwapIcon(ic, ink)
	r.name.MaxLines = 1
	r.title = widget.NewTooltip(newFlyingTitle(it.Hash, r.name), "")
	r.pause = widget.NewIconButton(icon.Pause, "Pause")
	r.pause.OnClick = func(*gunim.UI) gunim.Intent { return PauseTorrent{Hash: r.item.Hash, On: !r.item.Paused} }
	r.reveal = widget.NewIconButton(icon.FolderOpen, "Show in folder")
	r.reveal.OnClick = func(*gunim.UI) gunim.Intent { return RevealTorrent{Path: r.item.Path, Dir: r.item.Dir} }
	r.remove = widget.NewIconButton(icon.Trash2, "Remove")
	r.remove.OnClick = func(*gunim.UI) gunim.Intent { return AskRemove{Hash: r.item.Hash, Name: r.item.Name} }
	r.note.Size, r.note.Color = smallText, badInk
	r.noteF = widget.NewFold(inset(r.note, 0, cellPad, 10, 0), false)
	r.status.Size, r.status.Features, r.status.MaxLines = smallText, "tnum", 1
	for i, c := range tableColumns {
		switch c.id {
		case "status":
			col := widget.Column(r.status, r.bar)
			col.Cross, col.Gap = widget.CrossStretch, theme.Fixed[float32](5)
			r.cells = append(r.cells, col)
		case "health":
			r.health = newHealthCell()
			r.healthT = widget.NewTooltip(r.health, "")
			r.cells = append(r.cells, r.healthT)
		case "down":
			r.cells = append(r.cells, r.down)
		case "up":
			r.cells = append(r.cells, r.up)
		default:
			l := widget.NewLabel("")
			l.Size, l.Features, l.MaxLines = smallText, "tnum", 1
			r.texts[i] = l
			if c.id == "folder" {
				r.where = widget.NewTooltip(l, "")
				r.cells = append(r.cells, r.where)
				continue
			}
			r.cells = append(r.cells, l)
		}
	}
	r.set(it, nil)
	return r
}

func (r *tableRow) set(it tableItem, u *gunim.UI) {
	r.item = it
	r.name.Text, r.title.Text, r.where.Text = it.Name, it.Name, it.Dir
	ic, ink, says := it.look()
	if r.mark.set(ic, ink) && u != nil && it.Completed {
		r.mark.cur.DrawOn(500 * time.Millisecond)
	}
	r.status.Text = says
	r.bar.Indeterminate = it.state() == dlFinding
	r.bar.Fill = ink
	r.bar.SetValue(float32(it.Progress()), u)
	for i, l := range r.texts {
		l.Text, l.Color = tableColumns[i].cell(&it), widget.Ink
		if l.Text == "–" {
			l.Color = faintInk
		}
	}
	r.showSpeeds(it)
	r.health.set(it.health(), u)
	r.healthT.Text = healthSays(it.health(), it.Health)

	note := it.Problem
	if it.Held {
		note = heldSays(it.Programs)
	}
	if note != "" {
		r.note.Text = note
	}
	r.noteF.SetOpen(note != "", u)

	r.pause.Icon, r.pause.Tooltip = icon.Pause, "Pause"
	if it.Paused {
		r.pause.Icon, r.pause.Tooltip = icon.Play, "Resume"
	}
	if it.Held {
		r.pause.Tooltip = "Download it anyway"
	}
	r.pause.Disabled = it.Moving
}

func (r *tableRow) showSpeeds(it tableItem) {
	r.down.set(it.DownRate)
	r.up.set(it.UpRate)
	s := it.Speed
	if s.Samples == r.samples {
		return
	}
	if r.samples == 0 || s.Samples > r.samples+5 || s.Samples < r.samples {
		// Shown for the first time, or again after a while.
		r.down.graph.Fill(s.Down)
		r.up.graph.Fill(s.Up)
	} else {
		for i := max(len(s.Down)-(s.Samples-r.samples), 0); i < len(s.Down); i++ {
			r.down.graph.Add(s.Down[i])
			r.up.graph.Add(s.Up[i])
		}
	}
	r.samples = s.Samples
}

// Children implements [gunim.Composite].
func (r *tableRow) Children() []gunim.Node {
	return append([]gunim.Node{r.mark, r.title, r.pause, r.reveal, r.remove, r.noteF}, r.cells...)
}

// Layout implements [gunim.Node].
func (r *tableRow) Layout(c gunim.Constraints, _ gunim.Frame, kids gunim.Children) geom.Size {
	t, w := r.t, c.Max.W
	mid := func(k gunim.Child, x float32, s geom.Size) { k.Place(geom.Pt(x, (rowHeight-s.H)/2)) }
	mark := kids.At(kidMark)
	s := mark.Layout(gunim.Loose(geom.Sz(nameLeft, rowHeight)))
	mid(mark, (nameLeft-s.W)/2, s)
	name := kids.At(kidTitle)
	mid(name, nameLeft, name.Layout(gunim.Loose(geom.Sz(max(t.midX-nameLeft-cellPad, 0), rowHeight))))
	x := w - cellPad
	for i := kidRemove; i >= kidPause; i-- {
		b := kids.At(i)
		s := b.Layout(gunim.Loose(geom.Sz(actionsWide, rowHeight)))
		x -= s.W
		mid(b, x, s)
	}
	for i, col := range tableColumns {
		k := kids.At(kidCells + i)
		room := max(t.xs[i][1]-2*cellPad, 0)
		at := t.x(i) + cellPad
		if _, text := r.texts[i]; text {
			s := k.Layout(gunim.Loose(geom.Sz(room, rowHeight)))
			if col.end {
				at += room - s.W
			}
			mid(k, at, s)
			continue
		}
		mid(k, at, k.Layout(gunim.Constraints{Min: geom.Sz(room, 0), Max: geom.Sz(room, rowHeight)}))
	}
	note := kids.At(kidNote)
	high := note.Layout(gunim.Loose(geom.Sz(max(w-nameLeft, 0), c.Max.H))).H
	note.Place(geom.Pt(nameLeft, rowHeight))
	return c.Constrain(geom.Sz(w, rowHeight+high))
}

// Paint implements [gunim.Node].
func (r *tableRow) Paint(p *paint.Painter, _ gunim.Frame, _ geom.Size, kids gunim.Children) {
	func() {
		defer r.t.clip(p, rowHeight)()
		for i := range tableColumns {
			if !r.t.shows(i) {
				continue
			}
			k := kids.At(kidCells + i)
			if open := r.t.open[i].Value(); open < 0.99 {
				done := p.Layer(paint.LayerOpts{Bounds: geom.Rc(r.t.x(i), 0, r.t.xs[i][1], rowHeight), Opacity: max(open, 0), Clip: true})
				k.Paint(p)
				done()
				continue
			}
			k.Paint(p)
		}
	}()
	for i := range kidCells {
		kids.At(i).Paint(p)
	}
}

// Handle implements [gunim.Handler].
// A click marks the row and a double click opens it: the list hears the
// first click, and the row takes the second.
func (r *tableRow) Handle(e input.Event, u *gunim.UI) bool {
	switch e := e.(type) {
	case input.Scroll:
		return r.t.wheel(e, u)
	case input.PointerDown:
		if e.Button != input.ButtonPrimary {
			return false
		}
		if e.Clicks >= 2 {
			r.t.clicked = false
			u.Send(r.t, OpenDetails{Hash: r.item.Hash})
			return true
		}
		r.t.clicked = true
	}
	return false
}

// activate marks the row k clicked, and opens it for Enter.
func (t *downloadTable) activate(k widget.Key, u *gunim.UI) gunim.Intent {
	if t.clicked {
		t.clicked = false
		t.list.SetSelected(k, u)
		return nil
	}
	return OpenDetails{Hash: string(k)}
}

// Access implements [gunim.Accessible].
func (r *tableRow) Access() access.Info {
	return access.Info{Role: access.RoleRow, Name: r.item.Name + ", " + describe(r.item.Status)}
}

// speedCell is a speed, with a graph of its last minute.
type speedCell struct {
	graph speedGraph
	says  *widget.Label
}

func newSpeedCell(ink inkToken) *speedCell {
	c := &speedCell{graph: newSpeedGraph(speedSpan), says: widget.NewLabel("")}
	c.graph.Compact, c.graph.Ink = true, ink
	// Less than this draws low, so a trickle doesn't look like a rush.
	c.graph.Floor = 64 << 10
	c.says.Size, c.says.Features, c.says.MaxLines = smallText, "tnum", 1
	c.says.Align = text.AlignEnd
	return c
}

func (c *speedCell) set(speed float64) {
	on := speed >= 1
	c.graph.SetRunning(on)
	c.says.Text, c.says.Color = "–", faintInk
	if on {
		c.says.Text, c.says.Color = rate(speed), widget.Ink
	}
}

// Children implements [gunim.Composite].
func (c *speedCell) Children() []gunim.Node { return []gunim.Node{c.graph, c.says} }

// Layout implements [gunim.Node].
func (c *speedCell) Layout(cs gunim.Constraints, _ gunim.Frame, kids gunim.Children) geom.Size {
	w := cs.Max.W
	g := min(graphWide, w)
	kids.At(0).Layout(gunim.Tight(geom.Sz(g, graphHigh)))
	kids.At(0).Place(geom.Point{})
	s := kids.At(1).Layout(gunim.Loose(geom.Sz(max(w-g-6, 0), graphHigh)))
	kids.At(1).Place(geom.Pt(w-s.W, (graphHigh-s.H)/2))
	return geom.Sz(w, graphHigh)
}

// Paint implements [gunim.Node].
func (c *speedCell) Paint(p *paint.Painter, _ gunim.Frame, _ geom.Size, kids gunim.Children) {
	kids.At(0).Paint(p)
	kids.At(1).Paint(p)
}
