package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/engine"
)

// downloadsView is the downloads' tab: a field for magnet links, and the
// downloads.
type downloadsView struct {
	*widget.Flex
	magnet  *widget.TextField
	list    *widget.List
	empty   *widget.Fold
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

	v.list = widget.NewList()
	v.list.OnActivate = func(k widget.Key, _ *gunim.UI) gunim.Intent { return OpenDetails{Hash: string(k)} }
	emptyText := widget.NewLabel("Nothing downloading yet. Paste a magnet link above, or drop .torrent files anywhere here.")
	emptyText.Color = faintInk
	emptyText.Align = 1
	v.empty = widget.NewFold(widget.NewPad(emptyText), true)
	listCol := widget.Column(v.empty, v.list)
	listCol.Cross = widget.CrossStretch
	listCol.PartGaps = true
	scroll := widget.NewScroll(listCol)

	drop := widget.NewDropZone(scroll)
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

	col := widget.Column(addRow, drop).Grow(drop, 1)
	col.Cross = widget.CrossStretch
	pad := widget.NewPad(col)
	v.Flex = widget.Column(pad).Grow(pad, 1)
	v.Flex.Cross = widget.CrossStretch
	return v
}

func (v *downloadsView) show(s MainState, u *gunim.UI) {
	v.showFolders(s)
	v.empty.SetOpen(len(s.Torrents) == 0, u)
	widget.Sync(v.list, u, s.Torrents,
		func(t engine.Status) widget.Key { return widget.Key(t.Hash) },
		newTorrentRow, (*torrentRow).set)
	u.Invalidate()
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

// torrentRow is one download in the list.
type torrentRow struct {
	*widget.Card
	name   *widget.Label
	stats  *widget.Label
	says   string
	tick   *widget.Icon
	tickF  *widget.Fold
	done   bool
	bar    *widget.ProgressBar
	pause  *widget.IconButton
	paused bool
	// path is the download's file or folder, and dir the folder it
	// goes in.
	path, dir string
}

func newTorrentRow(t engine.Status) *torrentRow {
	r := &torrentRow{name: widget.NewLabel(""), stats: widget.NewLabel(""), bar: widget.NewProgressBar()}
	r.name.MaxLines = 1
	r.stats.Size, r.stats.Color = smallText, faintInk
	r.stats.Features = "tnum"
	reveal := widget.NewIconButton(icon.FolderOpen, "Show in folder")
	reveal.OnClick = func(*gunim.UI) gunim.Intent { return RevealTorrent{Path: r.path, Dir: r.dir} }
	remove := widget.NewIconButton(icon.Trash2, "Remove")
	remove.OnClick = func(*gunim.UI) gunim.Intent { return AskRemove{Hash: t.Hash, Name: r.name.Text} }
	r.pause = widget.NewIconButton(icon.Pause, "Pause")
	r.pause.OnClick = func(*gunim.UI) gunim.Intent { return PauseTorrent{Hash: t.Hash, On: !r.paused} }
	r.tick = widget.NewIcon(icon.CircleCheck, "Complete")
	r.tick.Color = goodInk
	r.tickF = hFold(r.tick, false)
	title := newFlyingTitle(t.Hash, r.name)
	top := widget.Row(r.tickF, title, r.pause, reveal, remove).Grow(title, 1)
	top.Cross, top.PartGaps = widget.CrossCenter, true
	col := widget.Column(top, r.bar, r.stats)
	col.Cross = widget.CrossStretch
	r.Card = widget.NewCard(col)
	r.set(t, nil)
	return r
}

func (r *torrentRow) set(t engine.Status, u *gunim.UI) {
	r.name.Text = t.Name
	r.path, r.dir = t.Path, t.Dir
	r.bar.Indeterminate = !t.HaveInfo && !t.Paused
	r.bar.SetValue(float32(t.Progress()), u)
	r.stats.Text = describe(t)
	// New words fade in. The figures in them change every second, and don't.
	r.stats.Fades = r.says != describeKind(t)
	r.says = describeKind(t)
	if t.Completed && !r.done && u != nil {
		r.tick.DrawOn(500 * time.Millisecond)
	}
	r.done = t.Completed
	r.tickF.SetOpen(t.Completed && !t.Held, u)
	r.stats.Color = faintInk
	if t.Problem != "" || t.Held {
		r.stats.Color = badInk
	}
	r.paused = t.Paused
	r.pause.Icon, r.pause.Tooltip = icon.Pause, "Pause"
	if t.Paused {
		r.pause.Icon, r.pause.Tooltip = icon.Play, "Resume"
	}
	if t.Held {
		r.pause.Tooltip = "Download it anyway"
	}
	r.pause.Disabled = t.Moving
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
		s += " · " + eta(left)
	}
	return s + " · " + peers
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
		return "under 2 min left"
	case sec < 3600:
		return fmt.Sprintf("%.0f min left", sec/60)
	case sec < 48*3600:
		return fmt.Sprintf("%.1f h left", sec/3600)
	}
	return fmt.Sprintf("%.0f days left", sec/86400)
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
