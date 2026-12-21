package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/programs"
	"github.com/marrasen/veil/settings"
)

// The details page: one download's speed over time and its files.

// historyLen is how many seconds of speed the details page keeps.
const historyLen = 180

// speedLog is a download's speeds, a sample a second, newest last.
type speedLog struct {
	down, up []float64
	// n counts every sample taken, so a page can tell which are new.
	n int
}

func (l *speedLog) add(down, up float64) {
	l.down = append(l.down, down)
	l.up = append(l.up, up)
	if len(l.down) > historyLen {
		l.down = l.down[len(l.down)-historyLen:]
		l.up = l.up[len(l.up)-historyLen:]
	}
	l.n++
}

// DetailsState is what the details page shows.
type DetailsState struct {
	Hash   string
	Found  bool
	Status engine.Status
	Files  []engine.File
	// Down and Up are the speeds, newest last, and Samples how many were
	// ever taken.
	Down, Up []float64
	Samples  int
}

type (
	OpenDetails  struct{ Hash string }
	PauseTorrent struct {
		Hash string
		On   bool
	}
	// ArrangeTable sorts the list of downloads, and shows and hides its
	// columns.
	ArrangeTable struct{ Table settings.Table }
)

func init() {
	gunim.RegisterType[DetailsState]("veil.details")
	gunim.RegisterType[OpenDetails]("veil.opendetails")
	gunim.RegisterType[PauseTorrent]("veil.pause")
	gunim.RegisterType[ArrangeTable]("veil.arrange")
}

// detailsState is how download hash stands.
func (a *app) detailsState(hash string) DetailsState {
	s := DetailsState{Hash: hash}
	for _, t := range a.shown {
		if t.Hash == hash {
			s.Found, s.Status = true, t
		}
	}
	if a.eng != nil {
		s.Files = a.eng.Files(hash)
	}
	if l := a.history[hash]; l != nil {
		s.Down, s.Up, s.Samples = append([]float64(nil), l.down...), append([]float64(nil), l.up...), l.n
	}
	return s
}

type detailsView struct {
	*widget.Flex
	hash   string
	name   *widget.Label
	status *widget.Label
	where  *widget.Link
	pause  *widget.Button
	remove *widget.Button
	downG  speedGraph
	upG    speedGraph
	table  *widget.Table
	files  []engine.File
	// order is the files' places in files, as the table shows them, sorted
	// by column sortBy (-1 for as the torrent lists them), the other way
	// round with desc.
	order   []int
	sortBy  int
	desc    bool
	samples int
	paused  bool
	// says is the kind of words the status says.
	says string
	// path is the download's file or folder, and dir where it goes.
	path, dir string
}

func newDetails(hash string) *detailsView {
	v := &detailsView{hash: hash, sortBy: -1}
	v.pause = widget.NewButton("Pause")
	v.pause.Icon = icon.Pause
	v.pause.OnClick = func(*gunim.UI) gunim.Intent { return PauseTorrent{Hash: v.hash, On: !v.paused} }
	v.remove = widget.NewButton("Remove")
	v.remove.Icon, v.remove.Ghost = icon.Trash2, true
	v.remove.OnClick = func(*gunim.UI) gunim.Intent { return AskRemove{Hash: v.hash, Name: v.name.Text} }
	v.name = widget.NewLabel("")
	v.name.Size, v.name.MaxLines = widget.HeadingSize, 2
	title := newFlyingTitle(hash, v.name)
	head := widget.Row(title, v.pause, v.remove).Grow(title, 1)
	head.Cross = widget.CrossCenter
	v.status = widget.NewLabel("")
	v.status.Size, v.status.Color, v.status.Features = smallText, faintInk, "tnum"
	folder := widget.NewIcon(icon.FolderOpen, "")
	v.where = widget.NewLink("")
	v.where.Size = smallText
	v.where.OnClick = func(*gunim.UI) gunim.Intent { return RevealTorrent{Path: v.path, Dir: v.dir} }
	whereRow := widget.Row(folder, v.where)

	v.downG = newSpeedGraph(historyLen)
	v.downG.Label = func(x float64) string { return "↓ " + rate(x) }
	v.upG = newSpeedGraph(historyLen)
	v.upG.Label = func(x float64) string { return "↑ " + rate(x) }
	v.upG.Ink = goodInk
	v.downG.SetRunning(true)
	v.upG.SetRunning(true)
	graphs := widget.Row(captioned("Download", v.downG), captioned("Upload", v.upG))
	graphs.Cross = widget.CrossStart
	graphs.Grow(graphs.Children()[0], 1).Grow(graphs.Children()[1], 1)

	v.table = widget.NewTable(
		widget.TableColumn{Title: "File"},
		widget.TableColumn{Title: "Size", Width: 96, End: true},
		widget.TableColumn{Title: "Done", Width: 72, End: true},
	)
	v.table.Row = func(k widget.Key) widget.TableRow {
		i, err := strconv.Atoi(string(k))
		if err != nil || i < 0 || i >= len(v.files) {
			return widget.TableRow{}
		}
		f := v.files[i]
		pct := "0%"
		if f.Size > 0 {
			pct = fmt.Sprintf("%.0f%%", float64(f.Done)*100/float64(f.Size))
		}
		return widget.TableRow{Cells: []string{f.Path, size(f.Size), pct}, Icon: fileIcon(f.Path)}
	}
	v.table.OnSort = func(col int, desc bool, u *gunim.UI) gunim.Intent {
		v.sortBy, v.desc = col, desc
		v.sortFiles(u)
		return nil
	}
	empty := widget.NewLabel("The file list comes once other peers send the torrent's details.")
	empty.Color, empty.Align = faintInk, 1
	v.table.Empty = empty
	filesCol := captioned("Files", v.table)
	filesCol.Grow(v.table, 1)

	col := widget.Column(head, v.status, whereRow, graphs, filesCol).Grow(filesCol, 1)
	col.Cross = widget.CrossStretch
	pad := widget.NewPad(col)
	v.Flex = widget.Column(pad).Grow(pad, 1)
	v.Flex.Cross = widget.CrossStretch
	return v
}

// captioned puts a small caption over n.
func captioned(caption string, n gunim.Node) *widget.Flex {
	l := widget.NewLabel(caption)
	l.Size, l.Color = smallText, faintInk
	c := widget.Column(l, n)
	c.Cross = widget.CrossStretch
	return c
}

func (v *detailsView) show(s DetailsState, u *gunim.UI) {
	v.hash = s.Hash
	t := s.Status
	v.status.Color = faintInk
	v.paused = t.Paused
	if !s.Found {
		v.name.Text = "This download is no longer in the list"
		v.status.Text = ""
	} else {
		v.name.Text = t.Name
		v.status.Text = describe(t)
		v.status.Fades = v.says != describeKind(t)
		v.says = describeKind(t)
		if t.Held {
			v.status.Color = badInk
		}
	}
	v.pause.Disabled, v.remove.Disabled = !s.Found || t.Moving, !s.Found
	v.pause.Label, v.pause.Icon = "Pause", icon.Pause
	if t.Paused {
		v.pause.Label, v.pause.Icon = "Resume", icon.Play
	}
	if t.Held {
		v.pause.Label = "Download anyway"
	}
	v.path, v.dir = t.Path, t.Dir
	v.where.Text = t.Dir
	if t.Path != "" {
		v.where.Text = t.Path
	}
	if v.samples == 0 || s.Samples > v.samples+5 {
		// Shown for the first time, or again after a while.
		v.downG.Fill(s.Down)
		v.upG.Fill(s.Up)
		v.samples = s.Samples
	}
	// The samples since the page last showed slide in.
	if s.Samples > v.samples && len(s.Down) > 0 {
		k := min(s.Samples-v.samples, len(s.Down))
		for i := len(s.Down) - k; i < len(s.Down); i++ {
			v.downG.Add(s.Down[i])
			v.upG.Add(s.Up[i])
		}
		v.samples = s.Samples
	}
	v.files = s.Files
	v.sortFiles(u)
	if u != nil {
		u.Invalidate()
	}
}

// sortFiles puts the table's rows in the order asked for, and tells the
// table only when it changes.
func (v *detailsView) sortFiles(u *gunim.UI) {
	order := make([]int, len(v.files))
	for i := range order {
		order[i] = i
	}
	done := func(f engine.File) float64 {
		if f.Size <= 0 {
			return 0
		}
		return float64(f.Done) / float64(f.Size)
	}
	slices.SortStableFunc(order, func(a, b int) int {
		fa, fb := v.files[a], v.files[b]
		c := 0
		switch v.sortBy {
		case 0:
			c = strings.Compare(strings.ToLower(fa.Path), strings.ToLower(fb.Path))
		case 1:
			c = cmp.Compare(fa.Size, fb.Size)
		case 2:
			c = cmp.Compare(done(fa), done(fb))
		}
		if v.desc {
			c = -c
		}
		return c
	})
	if slices.Equal(order, v.order) {
		return
	}
	v.order = order
	keys := make([]widget.Key, len(order))
	for i, at := range order {
		keys[i] = widget.Key(strconv.Itoa(at))
	}
	v.table.SetKeys(keys, u)
}

// fileIcon marks the programs among a download's files.
func fileIcon(path string) *icon.Icon {
	if programs.Is(path) {
		return icon.TriangleAlert
	}
	return icon.File
}
