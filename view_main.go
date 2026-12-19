package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/theme"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/settings"
)

// mainView is the window after setup: the menu bar, the VPN's state, a
// field for magnet links, the downloads, and the status bar.
type mainView struct {
	*widget.Flex
	bar *widget.Menubar
	// picks are what each menu's items send, as last shown.
	picks   [][]gunim.Intent
	vpn     *widget.StatusSwitch
	exit    *widget.Label
	magnet  *widget.TextField
	list    *widget.List
	empty   *widget.Fold
	notice  *widget.Label
	status  *statusBar
	add     *widget.Button
	openBtn *widget.Button
	place   *widget.Button
	folders *widget.MenuButton
	// cur is the folder new downloads go to, and choices the folders
	// the menu lists, as last shown.
	cur     string
	choices []string
	// clip is the clipboard's text when last looked at, so a magnet link
	// on it is offered once.
	clip        string
	clipChecked bool
}

// CatchKey hears the window come to the front with nothing focused, and
// Handle with something focused: then Veil looks for a magnet link on
// the clipboard.
func (v *mainView) CatchKey(e input.Event, u *gunim.UI) bool {
	if _, ok := e.(input.WindowFocusGained); ok {
		v.checkClipboard(u)
	}
	return false
}

func (v *mainView) Handle(e input.Event, u *gunim.UI) bool {
	if _, ok := e.(input.WindowFocusGained); ok {
		v.checkClipboard(u)
	}
	return false
}

func (v *mainView) checkClipboard(u *gunim.UI) {
	text := strings.TrimSpace(u.Clipboard())
	if text == v.clip {
		return
	}
	v.clip = text
	if strings.HasPrefix(strings.ToLower(text), "magnet:?") && !strings.ContainsAny(text, " \n") {
		u.Send(v, ClipboardMagnet{URI: text})
	}
}

func registerMain(w *gunim.Window) {
	registerScreen(w, "main", depthMain, buildMain, (*mainView).show)
	gunim.RegisterView(w, "remove", buildRemove, nil)
}

func buildMain(MainState) *mainView {
	v := &mainView{}
	v.bar = widget.NewMenubar()
	v.bar.OnPick = func(menu, item int, _ *gunim.UI) gunim.Intent {
		if menu < len(v.picks) && item < len(v.picks[menu]) {
			return v.picks[menu][item]
		}
		return nil
	}
	shield := widget.NewIcon(icon.ShieldCheck, "")
	name := widget.NewLabel("Veil")
	name.Size = widget.HeadingSize
	v.vpn = widget.NewStatusSwitch("")
	v.vpn.OnChange = func(on bool, _ *gunim.UI) gunim.Intent { return SwitchVPN{On: on} }
	spacer := widget.NewSpacer()
	find := plain("Search", icon.Search, OpenSearch{})
	find.Tooltip = "Search for torrents"
	head := widget.Row(shield, name, spacer, find, v.vpn).Grow(spacer, 1)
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

	col := widget.Column(head, exitRow, addRow, v.notice, drop).Grow(drop, 1)
	col.Cross = widget.CrossStretch
	body := widget.NewPad(col)
	v.status = newStatusBar()
	v.Flex = widget.Column(v.bar, body, widget.NewDivider(), v.status).Grow(body, 1)
	v.Flex.Cross = widget.CrossStretch
	v.Flex.Gap = theme.Fixed[float32](0)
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
	if !v.clipChecked && s.WatchClipboard && u != nil {
		v.clipChecked = true
		v.checkClipboard(u)
	}

	v.notice.Text = s.Notice
	v.place.Label = s.Location
	v.showFolders(s)
	v.showMenus(s)
	v.status.show(s.Net, s.VPN)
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
}

// showMenus fills the menu bar. It leaves an open menu as it is, since
// a pick names its item by where it was when the menu opened.
func (v *mainView) showMenus(s MainState) {
	if v.bar.IsOpen() {
		return
	}
	pinItem := "Lock with a &PIN or password…"
	if s.HasLock {
		pinItem = "Change the &PIN or password…"
	}
	type entry struct {
		item widget.MenuItem
		send gunim.Intent
	}
	menus := []struct {
		title   string
		entries []entry
	}{
		{"&File", []entry{
			{widget.MenuItem{Label: "&Open .torrent file…", Icon: icon.FileUp}, ChooseTorrents{}},
			{widget.MenuItem{Label: "&Search for torrents…", Icon: icon.Search}, OpenSearch{}},
			{widget.MenuItem{Label: "&Add a download folder…", Icon: icon.FolderPlus}, AddFolder{}},
			{widget.MenuItem{Label: "&Lock Veil", Hint: lockHint(s.HasLock), Icon: icon.Lock, Disabled: !s.HasLock, Break: true}, LockVeil{}},
			{widget.MenuItem{Label: "&Close window", Hint: "Keeps downloading", Icon: icon.X}, CloseWindow{}},
			{widget.MenuItem{Label: "&Quit Veil", Hint: "Stops everything", Icon: icon.Power}, QuitVeil{}},
		}},
		{"&Settings", []entry{
			{widget.MenuItem{Label: "&Location…", Icon: icon.MapPin}, OpenServers{}},
			{widget.MenuItem{Label: "&Browser proxy and torrent links…", Icon: icon.Globe}, OpenBrowserSetup{}},
			{widget.MenuItem{Label: "Search s&ites…", Icon: icon.Search}, OpenSites{}},
			{widget.MenuItem{Label: "&Staging folder…", Hint: stagingHint(s.Staging), Icon: icon.FolderInput, Break: true}, ChooseStaging{}},
			{widget.MenuItem{Label: "Download straight to the &folder", Disabled: s.Staging == ""}, ClearStaging{}},
			{widget.MenuItem{Label: "&Delete .torrent files once added", Checked: !s.KeepTorrentFiles, Break: true}, KeepTorrents{On: !s.KeepTorrentFiles}},
			{widget.MenuItem{Label: "Offer magnet links on the &clipboard", Checked: s.WatchClipboard}, WatchClipboard{On: !s.WatchClipboard}},
			{widget.MenuItem{Label: pinItem, Icon: icon.LockKeyhole, Break: true}, AskSecret{Kind: askSetPIN}},
			{widget.MenuItem{Label: "&Turn off the PIN or password…", Icon: icon.LockOpen, Disabled: !s.HasLock}, AskSecret{Kind: askDropPIN}},
			{widget.MenuItem{Label: "Back &up settings…", Icon: icon.Archive, Break: true}, AskSecret{Kind: askBackup}},
			{widget.MenuItem{Label: "&Restore a backup…", Icon: icon.ArchiveRestore}, RestoreBackup{}},
			{widget.MenuItem{Label: "Mullvad account and &setup…", Icon: icon.Settings, Break: true}, SetUpAgain{}},
		}},
		{"&Help", []entry{
			{widget.MenuItem{Label: "Your &Mullvad account", Icon: icon.ExternalLink}, OpenMullvad{}},
			{widget.MenuItem{Label: "Veil on &GitHub", Icon: icon.ExternalLink}, OpenURL{URL: "https://github.com/marrasen/veil"}},
			{widget.MenuItem{Label: "Check for &updates…", Icon: icon.RefreshCw, Break: true}, CheckUpdates{}},
			{widget.MenuItem{Label: "&About Veil…", Icon: icon.Info}, ShowAboutVeil{}},
		}},
	}
	v.bar.Menus = v.bar.Menus[:0]
	v.picks = v.picks[:0]
	for _, m := range menus {
		bm := widget.BarMenu{Title: m.title}
		var sends []gunim.Intent
		for _, e := range m.entries {
			bm.Items = append(bm.Items, e.item)
			sends = append(sends, e.send)
		}
		v.bar.Menus = append(v.bar.Menus, bm)
		v.picks = append(v.picks, sends)
	}
}

func lockHint(has bool) string {
	if has {
		return "Downloads go on"
	}
	return "Set a PIN first"
}

// stagingHint names the staging folder, for its menu item.
func stagingHint(path string) string {
	if path == "" {
		return "Off"
	}
	return settings.FolderName(path)
}

// statusBar is the strip along the bottom: how the browser proxy and the
// torrent network stand.
type statusBar struct {
	*widget.Pad
	proxyIcon   *swapIcon
	proxy       *widget.Link
	proxyStats  *widget.Label
	proxyTip    *widget.Tooltip
	torrentIcon *swapIcon
	torrents    *widget.Label
	torStats    *widget.Label
	torTip      *widget.Tooltip
	says        string
}

func newStatusBar() *statusBar {
	b := &statusBar{}
	b.proxyIcon = newSwapIcon(icon.Globe, faintInk)
	b.proxy = widget.NewLink("")
	b.proxy.Size = smallText
	b.proxy.OnClick = widget.Sends(OpenBrowserSetup{})
	b.proxyStats = statusLabel()
	b.torrentIcon = newSwapIcon(icon.Share2, faintInk)
	b.torrents = widget.NewLabel("Torrents")
	b.torrents.Size, b.torrents.NoWrap = smallText, true
	b.torStats = statusLabel()
	split := &widget.Divider{Axis: widget.Vertical}
	spacer := widget.NewSpacer()
	b.proxyTip = widget.NewTooltip(b.proxyStats, "")
	b.torTip = widget.NewTooltip(b.torStats, "")
	row := widget.Row(b.proxyIcon, b.proxy, b.proxyTip, split, b.torrentIcon, b.torrents, b.torTip, spacer).Grow(spacer, 1)
	row.Align(split, widget.CrossStretch)
	b.Pad = widget.NewPad(row)
	b.Pad.Padding = theme.Fixed(geom.Insets{Top: 6, Right: 16, Bottom: 6, Left: 16})
	return b
}

func statusLabel() *widget.Label {
	l := widget.NewLabel("")
	l.Size, l.Color = smallText, faintInk
	l.Features = "tnum"
	l.NoWrap, l.MaxLines = true, 1
	return l
}

func (b *statusBar) show(n NetState, vpn Phase) {
	// New words fade in. The figures in them change every second, and don't.
	says := fmt.Sprint(n.Proxy == "", n.Torrents, vpn)
	b.proxyStats.Fades, b.torStats.Fades = says != b.says, says != b.says
	b.says = says
	switch {
	case n.Proxy == "":
		b.proxyIcon.set(icon.Globe, badInk)
		b.proxy.Text = "SOCKS5 off"
		b.proxyStats.Text = fmt.Sprintf("port %d is taken by another program", n.ProxyPort)
		b.proxyTip.Text = "The browser proxy couldn't start. Close the program using the port, then restart Veil."
	case vpn != PhaseDone:
		b.proxyIcon.set(icon.Globe, warnInk)
		b.proxy.Text = "SOCKS5 " + n.Proxy
		b.proxyStats.Text = "refuses connections until the VPN is on"
		b.proxyTip.Text = "While the VPN is off, a browser set to use Veil can't reach anything. Nothing goes out directly."
	default:
		b.proxyIcon.set(icon.Globe, goodInk)
		b.proxy.Text = "SOCKS5 " + n.Proxy
		b.proxyStats.Text = fmt.Sprintf("%d open · ↓ %s ↑ %s", n.ProxyOpen, rate(n.ProxyDown), rate(n.ProxyUp))
		b.proxyTip.Text = fmt.Sprintf("%s open through the VPN. Since Veil started: %s, %d refused, %s carried.",
			plural(n.ProxyOpen, "connection", "connections"), plural(int(n.ProxyServed), "request", "requests"), n.ProxyFailed, size(n.ProxyTotal))
	}
	switch {
	case !n.Torrents && vpn == PhaseWorking:
		b.torrentIcon.set(icon.Share2, warnInk)
		b.torStats.Text = "waiting for the VPN"
		b.torTip.Text = "The torrent engine starts once the VPN connects."
	case !n.Torrents:
		b.torrentIcon.set(icon.Share2, badInk)
		b.torStats.Text = "offline until the VPN is on"
		b.torTip.Text = "The torrent engine runs only through the VPN. Nothing is sent while it is off."
	default:
		ink := goodInk
		if n.DHTNodes == 0 && n.Peers == 0 {
			ink = warnInk
		}
		b.torrentIcon.set(icon.Share2, ink)
		b.torStats.Text = fmt.Sprintf("%s · %s · ↓ %s ↑ %s",
			plural(n.DHTNodes, "DHT node", "DHT nodes"), plural(n.Peers, "peer", "peers"), rate(n.Down), rate(n.Up))
		b.torTip.Text = fmt.Sprintf("Since the VPN connected: %s downloaded, %s uploaded. %s being tried.",
			size(n.DownTotal), size(n.UpTotal), plural(n.Connecting, "peer connection", "peer connections"))
	}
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
