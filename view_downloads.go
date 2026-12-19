package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/paint"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/settings"
)

// downloadsView is the downloads' tab: a field for magnet links, what to
// show, and the table of downloads.
type downloadsView struct {
	*widget.Flex
	magnet *widget.TextField
	table  *downloadTable
	menu   *widget.ContextMenu
	// picks are what the menu's items do.
	picks  []func(u *gunim.UI) gunim.Intent
	empty  *widget.Fold
	none   *widget.Label
	filter *widget.TextField
	kinds  *widget.Segmented
	tools  *widget.Fold
	cols   *widget.MenuButton
	// kind is the filter picked, of dlFilters, and counts how many
	// downloads each has. all are the downloads, filtered or not.
	kind   int
	counts []int
	all    []tableItem
	// seen is how the table showed when the application last said.
	seen    settings.Table
	started bool
	folders *widget.MenuButton
	// cur is the folder new downloads go to, and choices the folders
	// the menu lists, as last shown.
	cur     string
	choices []string
}

func newDownloads() *downloadsView {
	v := &downloadsView{}
	v.magnet = widget.NewTextField()
	v.magnet.Placeholder = "Paste a magnet link and press Enter"
	v.magnet.Icon = icon.Magnet
	v.magnet.Clearable = true
	v.magnet.OnCommit = func(text string, u *gunim.UI) gunim.Intent {
		if strings.TrimSpace(text) == "" {
			return nil
		}
		v.magnet.SetText("", u)
		return AddMagnet{URI: text}
	}
	add := widget.NewButton("Add")
	add.Kind = widget.ButtonPrimary
	add.OnClick = func(u *gunim.UI) gunim.Intent {
		text := v.magnet.Text()
		if strings.TrimSpace(text) == "" {
			return nil
		}
		v.magnet.SetText("", u)
		return AddMagnet{URI: text}
	}
	open := widget.NewIconButton(icon.FileUp, "Open .torrent files…")
	open.OnClick = widget.Sends(ChooseTorrents{})
	v.folders = widget.NewMenuButton("", nil)
	v.folders.Icon = icon.Folder
	v.folders.OnPick = func(i int, _ *gunim.UI) gunim.Intent {
		i-- // the caption
		switch {
		case i < len(v.choices):
			return PickFolder{Path: v.choices[i]}
		case i == len(v.choices):
			return AddFolder{}
		case i == len(v.choices)+1:
			return RevealTorrent{Dir: v.cur}
		default:
			return ForgetFolder{Path: v.cur}
		}
	}
	addRow := widget.Row(v.magnet, v.folders, add, open).Grow(v.magnet, 1)
	addRow.Cross = widget.CrossCenter

	v.table = newDownloadTable(func(how settings.Table, u *gunim.UI) { v.arrange(how, u) })
	v.table.list.OnActivate = func(k widget.Key, _ *gunim.UI) gunim.Intent { return OpenDetails{Hash: string(k)} }
	v.none = widget.NewLabel("")
	v.none.Color, v.none.Align, v.none.Fades = faintInk, 1, true
	v.empty = widget.NewFold(widget.NewPad(v.none), true)
	tableCol := widget.Column(v.empty, v.table).Grow(v.table, 1)
	tableCol.Cross, tableCol.PartGaps = widget.CrossStretch, true
	v.menu = widget.NewContextMenu(tableCol, nil)
	v.menu.Prepare = v.prepareMenu
	v.menu.OnPick = func(i int, u *gunim.UI) gunim.Intent {
		if i < len(v.picks) && v.picks[i] != nil {
			return v.picks[i](u)
		}
		return nil
	}

	v.filter = widget.NewTextField()
	v.filter.Placeholder, v.filter.Icon, v.filter.Clearable = "Filter by name or folder", icon.ListFilter, true
	v.filter.OnChange = func(_ string, u *gunim.UI) gunim.Intent { v.refill(u); return nil }
	v.kinds = widget.NewSegmented()
	v.kinds.Fit = true
	v.kinds.OnChange = func(i int, u *gunim.UI) gunim.Intent { v.kind = i; v.refill(u); return nil }
	v.cols = widget.NewMenuButton("", nil)
	v.cols.Icon, v.cols.Tooltip, v.cols.StayOpen = icon.Columns3, "Columns", true
	v.cols.OnPick = func(i int, u *gunim.UI) gunim.Intent {
		if i--; i >= 0 && i < len(tableColumns) { // the caption
			v.toggleColumn(tableColumns[i].id, u)
		}
		return nil
	}
	v.tools = widget.NewFold(&toolRow{kinds: v.kinds, filter: v.filter, cols: v.cols}, false)

	drop := widget.NewDropZone(v.menu)
	drop.Spot = func(d input.Drop, u *gunim.UI) (widget.DropSpot, bool) {
		b, ok := u.Bounds(drop)
		if len(d.Paths) == 0 || !ok {
			return widget.DropSpot{}, false
		}
		return widget.DropSpot{Key: "torrents", Rect: geom.Rect{Max: b.Size().Point()}, Radius: 10}, true
	}
	drop.OnDrop = func(_ widget.DropSpot, d input.Drop, _ *gunim.UI) gunim.Intent {
		return FilesDropped{Paths: d.Paths}
	}

	col := widget.Column(addRow, v.tools, drop).Grow(drop, 1)
	col.Cross, col.PartGaps = widget.CrossStretch, true
	pad := widget.NewPad(col)
	v.Flex = widget.Column(pad).Grow(pad, 1)
	v.Flex.Cross = widget.CrossStretch
	return v
}

func (v *downloadsView) show(s MainState, u *gunim.UI) {
	v.showFolders(s)
	if how := s.Table; !v.started || !sameTable(how, v.seen) {
		// What the user just picked here shows already: only a change the
		// application tells of counts.
		v.started, v.seen = true, how
		v.table.set(how, u)
		v.showColumns()
	}
	v.all = v.all[:0]
	for _, t := range s.Torrents {
		v.all = append(v.all, tableItem{Status: t, Speed: s.Speeds[t.Hash], Offline: s.VPN != PhaseDone, Where: folderName(t.Dir, s.Folders)})
	}
	v.refill(u)
}

func sameTable(a, b settings.Table) bool {
	return a.Sort == b.Sort && a.Desc == b.Desc && slices.Equal(a.Hidden, b.Hidden)
}

// refill shows the downloads the filter lets through, sorted.
func (v *downloadsView) refill(u *gunim.UI) {
	counts := make([]int, len(dlFilters))
	items := make([]tableItem, 0, len(v.all))
	for _, t := range v.all {
		st := t.state()
		for i, f := range dlFilters {
			if f.has(st) {
				counts[i]++
			}
		}
		if dlFilters[v.kind].has(st) && t.matches(v.filter.Text()) {
			items = append(items, t)
		}
	}
	if !slices.Equal(counts, v.counts) {
		v.counts = counts
		kinds := make([]widget.SegmentedItem, len(dlFilters))
		for i, f := range dlFilters {
			kinds[i] = widget.SegmentedItem{Key: widget.Key(f.title), Label: fmt.Sprintf("%s %d", f.title, counts[i])}
		}
		v.kinds.SetItems(kinds, u)
	}
	sortItems(items, v.table.how)
	v.tools.SetOpen(len(v.all) > 0, u)
	if len(items) == 0 {
		v.none.Text = "Nothing downloading yet. Paste a magnet link above, or drop .torrent files anywhere here."
		if len(v.all) > 0 {
			v.none.Text = "None of the downloads match the filter."
		}
	}
	v.empty.SetOpen(len(items) == 0, u)
	widget.Sync(v.table.list, u, items,
		func(t tableItem) widget.Key { return widget.Key(t.Hash) },
		func(t tableItem) *tableRow { return newTableRow(v.table, t) }, (*tableRow).set)
	if u != nil {
		u.Invalidate()
	}
}

// arrange shows the table as how says, and has it kept.
func (v *downloadsView) arrange(how settings.Table, u *gunim.UI) {
	v.table.set(how, u)
	v.showColumns()
	v.refill(u)
	u.Send(v.table, ArrangeTable{Table: how})
}

func (v *downloadsView) toggleColumn(id string, u *gunim.UI) {
	how := v.table.how
	how.Hidden = slices.Clone(how.Hidden)
	if i := slices.Index(how.Hidden, id); i >= 0 {
		how.Hidden = slices.Delete(how.Hidden, i, i+1)
	} else {
		how.Hidden = append(how.Hidden, id)
	}
	v.arrange(how, u)
}

// columnItems lists the columns, ticked where they show.
func (v *downloadsView) columnItems() []widget.MenuItem {
	items := []widget.MenuItem{{Label: "Columns", Caption: true}}
	for _, c := range tableColumns {
		items = append(items, widget.MenuItem{Label: c.title, Checked: !slices.Contains(v.table.how.Hidden, c.id)})
	}
	return items
}

func (v *downloadsView) showColumns() { v.cols.SetItems(v.columnItems()) }

// prepareMenu fills the menu for what the secondary button was pressed on:
// the titles, or a download.
func (v *downloadsView) prepareMenu(at geom.Point, u *gunim.UI) bool {
	in, ok := u.Bounds(v.menu)
	if !ok {
		return false
	}
	at = at.Add(in.Min)
	v.picks = v.picks[:0]
	if b, ok := u.Bounds(v.table.head); ok && b.Contains(at) {
		v.menu.SetItems(v.columnItems())
		v.picks = append(v.picks, nil)
		for _, c := range tableColumns {
			v.picks = append(v.picks, func(u *gunim.UI) gunim.Intent { v.toggleColumn(c.id, u); return nil })
		}
		return true
	}
	r := v.table.rowAt(at, u)
	if r == nil {
		return false
	}
	t := r.item
	var items []widget.MenuItem
	add := func(it widget.MenuItem, in gunim.Intent) {
		items = append(items, it)
		v.picks = append(v.picks, func(*gunim.UI) gunim.Intent { return in })
	}
	add(widget.MenuItem{Label: "Open details", Icon: icon.FileDown}, OpenDetails{Hash: t.Hash})
	switch {
	case t.Held:
		add(widget.MenuItem{Label: "Download it anyway", Icon: icon.Play}, PauseTorrent{Hash: t.Hash})
	case t.Paused:
		add(widget.MenuItem{Label: "Resume", Icon: icon.Play, Disabled: t.Moving}, PauseTorrent{Hash: t.Hash})
	default:
		add(widget.MenuItem{Label: "Pause", Icon: icon.Pause, Disabled: t.Moving}, PauseTorrent{Hash: t.Hash, On: true})
	}
	add(widget.MenuItem{Label: "Show in folder", Icon: icon.FolderOpen}, RevealTorrent{Path: t.Path, Dir: t.Dir})
	add(widget.MenuItem{Label: "Remove…", Icon: icon.Trash2, Danger: true, Break: true}, AskRemove{Hash: t.Hash, Name: t.Name})
	v.menu.SetItems(items)
	return true
}

// toolRow is the filters and the columns' menu: in one row, or in two where
// there is no room.
type toolRow struct {
	kinds  *widget.Segmented
	filter *widget.TextField
	cols   *widget.MenuButton
}

// Children implements [gunim.Composite].
func (r *toolRow) Children() []gunim.Node { return []gunim.Node{r.kinds, r.filter, r.cols} }

// Layout implements [gunim.Node].
func (r *toolRow) Layout(c gunim.Constraints, f gunim.Frame, kids gunim.Children) geom.Size {
	w, gap := c.Max.W, widget.Gap.Get(f.Theme)
	loose := gunim.Loose(geom.Sz(w, c.Max.H))
	kinds, filter, cols := kids.At(0), kids.At(1), kids.At(2)
	k, b := kinds.Layout(loose), cols.Layout(loose)
	x, y := k.W+gap, float32(0)
	if w-x-gap-b.W < 160 {
		x, y = 0, k.H+gap
	}
	room := max(w-x-gap-b.W, 0)
	t := filter.Layout(gunim.Constraints{Min: geom.Sz(room, 0), Max: geom.Sz(room, c.Max.H)})
	h := max(t.H, b.H)
	if y == 0 {
		h = max(h, k.H)
		kinds.Place(geom.Pt(0, (h-k.H)/2))
	} else {
		kinds.Place(geom.Point{})
	}
	filter.Place(geom.Pt(x, y+(h-t.H)/2))
	cols.Place(geom.Pt(w-b.W, y+(h-b.H)/2))
	return c.Constrain(geom.Sz(w, y+h))
}

// Paint implements [gunim.Node].
func (r *toolRow) Paint(p *paint.Painter, _ gunim.Frame, _ geom.Size, kids gunim.Children) {
	for k := range kids.All {
		k.Paint(p)
	}
}

// showFolders fills the folder menu: the folders to pick from, then
// adding, opening and forgetting one.
func (v *downloadsView) showFolders(s MainState) {
	v.cur, v.choices = s.Folder, v.choices[:0]
	name := ""
	var items []widget.MenuItem
	items = append(items, widget.MenuItem{Label: "Download to", Caption: true})
	for _, f := range s.Folders {
		v.choices = append(v.choices, f.Path)
		items = append(items, widget.MenuItem{Label: f.Name, Hint: f.Path, Checked: f.Path == s.Folder})
		if f.Path == s.Folder {
			name = f.Name
		}
	}
	items = append(items,
		widget.MenuItem{Label: "Add a folder…", Icon: icon.FolderPlus, Break: true},
		widget.MenuItem{Label: "Open “" + name + "”", Icon: icon.FolderOpen},
		widget.MenuItem{Label: "Remove “" + name + "” from the list", Icon: icon.FolderMinus, Disabled: len(s.Folders) < 2},
	)
	v.folders.SetItems(items)
	v.folders.Label = name
}

// describeKind tells apart the kinds of words describe gives.
func describeKind(t engine.Status) string {
	return fmt.Sprint(t.Problem, t.Held, t.Moving, t.Paused, t.HaveInfo, t.Completed)
}

func describe(t engine.Status) string {
	switch {
	case t.Problem != "":
		return t.Problem
	case t.Held:
		return heldSays(t.Programs)
	case t.Moving:
		return "Complete · moving to " + t.Dir + "…"
	case t.Paused && !t.HaveInfo:
		return "Paused · waiting for the torrent's details"
	case t.Paused:
		return fmt.Sprintf("Paused · %.0f%% · %s of %s", t.Progress()*100, size(t.Done), size(t.Size))
	}
	peers := plural(t.Peers, "peer", "peers")
	if !t.HaveInfo {
		return "Finding the torrent's details from other peers… · " + peers
	}
	if t.Completed {
		s := "Done · " + size(t.Size)
		if t.UpRate >= 1024 {
			s += " · sharing ↑ " + rate(t.UpRate)
		}
		return s + " · " + peers
	}
	s := fmt.Sprintf("%.0f%% · %s of %s · ↓ %s", t.Progress()*100, size(t.Done), size(t.Size), rate(t.DownRate))
	if t.UpRate >= 1024 {
		s += " ↑ " + rate(t.UpRate)
	}
	if t.DownRate > 1024 {
		left := float64(t.Size-t.Done) / t.DownRate
		s += " · " + eta(left) + " left"
	}
	s += " · " + peers
	if word := healthWord(t.Health.Level); word != "" && t.Health.Level != engine.HealthChecking {
		s += " · health: " + strings.ToLower(word)
	}
	return s
}

// heldSays is why Veil stopped a download with programs in it.
func heldSays(programs []string) string {
	what := "a program, “" + programs[0] + "”"
	if len(programs) > 1 {
		what = fmt.Sprintf("%d programs, such as “%s”", len(programs), programs[0])
	}
	return "Stopped: it contains " + what + ". Films and shows never do, so it is likely malware. Don't open it. Remove it, unless you meant to download a program."
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func size(b int64) string {
	f := float64(b)
	switch {
	case f >= 1<<30:
		return fmt.Sprintf("%.2f GB", f/(1<<30))
	case f >= 1<<20:
		return fmt.Sprintf("%.1f MB", f/(1<<20))
	case f >= 1<<10:
		return fmt.Sprintf("%.0f kB", f/(1<<10))
	}
	return fmt.Sprintf("%d B", b)
}

func rate(r float64) string { return size(int64(r)) + "/s" }

func eta(sec float64) string {
	switch {
	case sec < 90:
		return "under 2 min"
	case sec < 3600:
		return fmt.Sprintf("%.0f min", sec/60)
	case sec < 48*3600:
		return fmt.Sprintf("%.1f h", sec/3600)
	}
	return fmt.Sprintf("%.0f days", sec/86400)
}

// buildRemove asks before a download goes, and whether its files do too.
func buildRemove(s RemoveState) *widget.Dialog {
	d := widget.NewDialog(fmt.Sprintf("Remove “%s”?", s.Name))
	body := widget.NewLabel("Veil stops downloading and sharing it, and forgets it: its torrent file, magnet link and progress records are deleted.")
	body.LineHeight = 20
	files := widget.NewCheckbox("Also delete the downloaded files")
	files.Detail = "They are deleted for good, not moved to the Recycle Bin. Without this they stay in your folder."
	col := widget.Column(body, files)
	col.Cross = widget.CrossStretch
	d.Body = col
	d.Danger = true
	d.SetButtons("Remove", "Keep")
	d.OnAccept = func(*gunim.UI) gunim.Intent { return ConfirmRemove{Hash: s.Hash, Files: files.Checked()} }
	d.OnDismiss = widget.Sends(CancelRemove{})
	return d
}
