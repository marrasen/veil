package main

import (
	"fmt"
	"strings"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/engine"
)

// mainView is the window after setup: the VPN's state, a field for
// magnet links, and the downloads.
type mainView struct {
	*widget.Flex
	vpn     *widget.StatusSwitch
	exit    *widget.Label
	magnet  *widget.TextField
	list    *widget.List
	empty   *widget.Fold
	notice  *widget.Label
	folder  *widget.Link
	proxy   *widget.Link
	add     *widget.Button
	openBtn *widget.Button
	place   *widget.Button
	folders *widget.MenuButton
	// cur is the folder new downloads go to, and choices the folders
	// the menu lists, as last shown.
	cur     string
	choices []string
}

func registerMain(w *gunim.Window) {
	gunim.RegisterView(w, "main", buildMain, (*mainView).show)
	gunim.RegisterView(w, "remove", buildRemove, nil)
}

func buildMain(MainState) *mainView {
	v := &mainView{}
	shield := widget.NewIcon(icon.ShieldCheck, "")
	name := widget.NewLabel("Veil")
	name.Size = widget.HeadingSize
	v.vpn = widget.NewStatusSwitch("")
	v.vpn.OnChange = func(on bool, _ *gunim.UI) gunim.Intent { return SwitchVPN{On: on} }
	spacer := widget.NewSpacer()
	head := widget.Row(shield, name, spacer, v.vpn).Grow(spacer, 1)
	head.Cross = widget.CrossCenter

	v.exit = widget.NewLabel("")
	v.exit.Size, v.exit.Color, v.exit.Fades = smallText, faintInk, true
	v.place = widget.NewButton("")
	v.place.Icon, v.place.Ghost, v.place.Small, v.place.Chevron = icon.MapPin, true, true, true
	v.place.OnClick = widget.Sends(OpenServers{})
	spacer0 := widget.NewSpacer()
	exitRow := widget.Row(v.exit, spacer0, v.place).Grow(v.exit, 1)
	exitRow.Cross = widget.CrossCenter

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
	v.add = widget.NewButton("Add")
	v.add.Kind = widget.ButtonPrimary
	v.add.OnClick = func(u *gunim.UI) gunim.Intent {
		text := v.magnet.Text()
		if strings.TrimSpace(text) == "" {
			return nil
		}
		v.magnet.SetText("", u)
		return AddMagnet{URI: text}
	}
	v.openBtn = plain("Open .torrent…", icon.FileUp, ChooseTorrents{})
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
	addRow := widget.Row(v.magnet, v.folders, v.add, v.openBtn).Grow(v.magnet, 1)
	addRow.Cross = widget.CrossCenter

	v.notice = widget.NewLabel("")
	v.notice.Size, v.notice.Fades = smallText, true

	v.list = widget.NewList()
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

	v.folder = widget.NewLink("")
	v.folder.OnClick = func(*gunim.UI) gunim.Intent { return RevealTorrent{Dir: v.cur} }
	again := widget.NewButton("Set up again")
	again.Ghost, again.Small = true, true
	again.OnClick = widget.Sends(SetUpAgain{})
	folderIcon := widget.NewIcon(icon.FolderOpen, "")
	spacer2 := widget.NewSpacer()
	v.proxy = widget.NewLink("")
	v.proxy.OnClick = widget.Sends(OpenBrowserSetup{})
	globe := widget.NewIcon(icon.Globe, "")
	foot := widget.Row(folderIcon, v.folder, spacer2, globe, v.proxy, again).Grow(spacer2, 1)
	foot.Cross = widget.CrossCenter

	col := widget.Column(head, exitRow, addRow, v.notice, drop, foot).Grow(drop, 1)
	col.Cross = widget.CrossStretch
	v.Flex = widget.Column(widget.NewPad(col))
	v.Flex.Cross = widget.CrossStretch
	v.Flex.Grow(v.Flex.Children()[0], 1)
	return v
}

func (v *mainView) show(s MainState, u *gunim.UI) {
	switch s.VPN {
	case PhaseDone:
		v.vpn.Label, v.vpn.Ink = "Protected", goodInk
		v.vpn.SetChecked(true, u)
		v.vpn.SetBusy(false, u)
	case PhaseWorking:
		v.vpn.Label, v.vpn.Ink = "Connecting", faintInk
		v.vpn.SetChecked(true, u)
		v.vpn.SetBusy(true, u)
	default:
		v.vpn.Label, v.vpn.Ink = "Off: nothing is sent", badInk
		v.vpn.SetChecked(false, u)
		v.vpn.SetBusy(false, u)
	}
	switch {
	case s.Problem != "":
		v.exit.Text, v.exit.Color = s.Problem, badInk
	case s.VPN == PhaseDone:
		v.exit.Text, v.exit.Color = s.Exit, faintInk
	case s.VPN == PhaseWorking:
		v.exit.Text, v.exit.Color = "Starting the VPN connection…", faintInk
	default:
		v.exit.Text, v.exit.Color = "Veil is offline. Turn the switch on to connect.", faintInk
	}
	connected := s.VPN == PhaseDone
	v.magnet.Disabled, v.add.Disabled, v.openBtn.Disabled = !connected, !connected, !connected

	v.notice.Text = s.Notice
	v.place.Label = s.Location
	v.showFolders(s)
	if s.Proxy != "" {
		v.proxy.Text = "Browse through Veil…"
	} else {
		v.proxy.Text = "Browser proxy off"
	}
	v.empty.SetOpen(len(s.Torrents) == 0, u)
	widget.Sync(v.list, u, s.Torrents,
		func(t engine.Status) widget.Key { return widget.Key(t.Hash) },
		newTorrentRow, (*torrentRow).set)
	u.Invalidate()
}

// showFolders fills the folder menu: the folders to pick from, then
// adding, opening and forgetting one.
func (v *mainView) showFolders(s MainState) {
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
	v.folder.Text = s.Folder
}

// torrentRow is one download in the list.
type torrentRow struct {
	*widget.Card
	name  *widget.Label
	stats *widget.Label
	bar   *widget.ProgressBar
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
	top := widget.Row(r.name, reveal, remove).Grow(r.name, 1)
	top.Cross = widget.CrossCenter
	col := widget.Column(top, r.bar, r.stats)
	col.Cross = widget.CrossStretch
	r.Card = widget.NewCard(col)
	r.set(t, nil)
	return r
}

func (r *torrentRow) set(t engine.Status, u *gunim.UI) {
	r.name.Text = t.Name
	r.path, r.dir = t.Path, t.Dir
	r.bar.Indeterminate = !t.HaveInfo
	r.bar.SetValue(float32(t.Progress()), u)
	r.stats.Text = describe(t)
}

func describe(t engine.Status) string {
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

// buildRemove asks before a download goes. The files stay.
func buildRemove(s RemoveState) *widget.Dialog {
	d := widget.NewDialog(fmt.Sprintf("Remove “%s”?", s.Name))
	body := widget.NewLabel("Veil stops downloading and sharing it. What's already downloaded stays in your folder.")
	body.LineHeight = 20
	d.Body = body
	d.Danger = true
	d.SetButtons("Remove", "Keep")
	d.OnAccept = widget.Sends(ConfirmRemove{Hash: s.Hash})
	d.OnDismiss = widget.Sends(CancelRemove{})
	return d
}
