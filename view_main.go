package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/theme"
	"github.com/marrasen/gunim/widget"
	"github.com/marrasen/gunim/widget/dock"

	"github.com/marrasen/veil/settings"
)

// mainView is a window after setup: the tabs, and in the main window what
// is always there round them, which is the menu bar, the VPN's state and
// the status bar. Windows dragged out have the tabs alone.
type mainView struct {
	*widget.Flex
	bar *widget.Menubar
	// picks are what each menu's items send, as last shown.
	picks   [][]gunim.Intent
	mark    *mark
	vpn     *widget.StatusSwitch
	exit    *widget.Label
	place   *widget.Button
	notice  *widget.Label
	noticeF *widget.Fold
	status  *statusBar

	dock  *dock.Dock
	panes map[string]gunim.Node
	// state is the last the application sent, and tabs its tabs by name.
	// stale are those with something newer than their pane shows: one
	// behind another is brought up to date as it comes to the front.
	state      MainState
	tabs       map[string]Tab
	stale      map[string]bool
	rev, front int
	// clip is the clipboard's text when last looked at, so a magnet link
	// on it is offered once.
	clip        string
	clipChecked bool
}

// CatchKey hears the window come to the front with nothing focused, and
// Handle with something focused: then Veil looks for a magnet link on
// the clipboard.
func (v *mainView) CatchKey(e input.Event, u *gunim.UI) bool {
	switch e := e.(type) {
	case input.WindowFocusGained:
		v.checkClipboard(u)
	case input.KeyPress:
		if e.Mods != input.ModControl {
			return false
		}
		switch e.Key {
		case input.KeyT:
			u.Send(v, OpenSearch{})
			return true
		case input.KeyW:
			if id := v.dock.Active(); id != "" && id != tabDownloads {
				u.Send(v, dock.Close{ID: id})
			}
			return true
		}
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

// registerMain registers the view of window win of the tabs, 0 for the main
// one.
func registerMain(w *gunim.Window, win int) {
	registerScreen(w, "main", depthMain, func(MainState) *mainView { return newMain(win) }, (*mainView).show)
	gunim.RegisterView(w, "remove", buildRemove, nil)
}

func newMain(win int) *mainView {
	v := &mainView{panes: map[string]gunim.Node{}, tabs: map[string]Tab{}, stale: map[string]bool{}, rev: -1}
	v.notice = widget.NewLabel("")
	v.notice.Size, v.notice.Fades = smallText, true
	ok := widget.NewIconButton(icon.X, "Hide this")
	ok.OnClick = widget.Sends(CloseNotice{})
	noticeRow := widget.Row(v.notice, ok).Grow(v.notice, 1)
	noticeRow.Cross = widget.CrossCenter
	v.noticeF = widget.NewFold(inset(noticeRow, 0, 8, 4, 16), false)

	v.dock = dock.NewDock(win)
	v.dock.Content = v.pane
	v.dock.Face = v.face
	v.dock.Plus, v.dock.Keys, v.dock.Maximize = true, true, true
	v.dock.OnChange = func(c dock.Change, u *gunim.UI) gunim.Intent {
		v.freshen(u)
		return c
	}
	v.dock.OnMax = func(_ string, u *gunim.UI) gunim.Intent {
		v.freshen(u)
		return nil
	}
	tabs := inset(v.dock, 4, 8, 8, 8)
	if win != 0 {
		v.Flex = widget.Column(v.noticeF, tabs)
	} else {
		v.status = newStatusBar()
		v.Flex = widget.Column(v.menus(), v.head(), v.noticeF, tabs, widget.NewDivider(), v.status)
	}
	v.Flex.Grow(tabs, 1)
	v.Flex.Cross = widget.CrossStretch
	v.Flex.Gap = theme.Fixed[float32](0)
	return v
}

func (v *mainView) menus() gunim.Node {
	v.bar = widget.NewMenubar()
	v.bar.OnPick = func(menu, item int, _ *gunim.UI) gunim.Intent {
		if menu < len(v.picks) && item < len(v.picks[menu]) {
			return v.picks[menu][item]
		}
		return nil
	}
	return v.bar
}

// head is the row under the menu bar: Veil's mark, which shows how the VPN
// stands, where the internet sees you, and the switch.
func (v *mainView) head() gunim.Node {
	v.mark = newMark()
	v.mark.Size = 40
	name := widget.NewLabel("Veil")
	// Cut short in a narrow window, rather than a letter to a line.
	name.Size, name.MaxLines = widget.HeadingSize, 1
	v.exit = widget.NewLabel("")
	v.exit.Size, v.exit.Color, v.exit.Fades, v.exit.MaxLines = smallText, faintInk, true, 2
	words := widget.Column(name, v.exit)
	words.Cross, words.Gap = widget.CrossStretch, theme.Fixed[float32](1)
	v.place = widget.NewButton("")
	v.place.Icon, v.place.Ghost, v.place.Small = icon.MapPin, true, true
	v.place.Tooltip = "Choose another location"
	v.place.OnClick = widget.Sends(OpenServers{})
	find := plain("Search", icon.Search, OpenSearch{})
	find.Tooltip = "Search for torrents in a new tab"
	notes := widget.NewIconButton(icon.ListTodo, "Notes: what to look for later")
	notes.OnClick = widget.Sends(OpenNotes{})
	v.vpn = widget.NewStatusSwitch("")
	v.vpn.OnChange = func(on bool, _ *gunim.UI) gunim.Intent { return SwitchVPN{On: on} }
	row := widget.Row(v.mark, words, v.place, find, notes, v.vpn).Grow(words, 1)
	row.Cross = widget.CrossCenter
	return inset(row, 10, 16, 6, 14)
}

// inset is n with room round it.
func inset(n gunim.Node, top, right, bottom, left float32) *widget.Pad {
	p := widget.NewPad(n)
	p.Padding = theme.Fixed(geom.Insets{Top: top, Right: right, Bottom: bottom, Left: left})
	return p
}

// pane makes what tab id shows.
func (v *mainView) pane(id string) gunim.Node {
	if n := v.panes[id]; n != nil {
		return n
	}
	var n gunim.Node
	switch kind := tabKind(id); kind {
	case tabDownloads:
		n = newDownloads()
	case tabServers:
		n = newServers()
	case tabBrowser:
		n = newBrowser()
	case tabSites:
		n = newSites()
	case tabNotes:
		n = newNotes()
	case searchPrefix:
		n = newSearchView(id)
	case detailsPrefix:
		n = newDetails(strings.TrimPrefix(id, kind))
	default:
		return nil
	}
	v.panes[id] = n
	v.stale[id] = true
	return n
}

// face is how a tab looks.
func (v *mainView) face(n *dock.Node) dock.Face {
	t := v.tabs[n.ID]
	f := dock.Face{Title: t.Title, Badge: t.Badge, Closable: n.ID != tabDownloads}
	switch t.Tone {
	case PhaseFailed:
		f.BadgeInk = &warnInk
	case PhaseWorking:
		f.BadgeInk = &faintInk
	}
	switch tabKind(n.ID) {
	case tabDownloads:
		f.Icon = icon.Download
	case tabServers:
		f.Icon = icon.MapPin
	case tabBrowser:
		f.Icon = icon.Globe
	case tabSites:
		f.Icon = icon.ListChecks
	case tabNotes:
		f.Icon = icon.ListTodo
	case searchPrefix:
		f.Icon = icon.Search
		if t.Music {
			f.Icon = icon.Music
		}
	case detailsPrefix:
		switch {
		case t.Held:
			f.Icon = icon.TriangleAlert
		case t.Done:
			f.Icon = icon.CircleCheck
		case t.Paused:
			f.Icon = icon.Pause
		default:
			f.Icon = icon.FileDown
		}
	}
	return f
}

// freshen brings the panes in front up to date.
func (v *mainView) freshen(u *gunim.UI) {
	for _, id := range v.dock.Shown() {
		n := v.pane(id)
		if n == nil || !v.stale[id] {
			continue
		}
		// A list takes new rows only once it is in the window.
		u.Insert(v.dock, n)
		v.stale[id] = !v.fill(n, v.tabs[id], u)
	}
}

// fill shows t in its pane, and reports whether t says what to show: a tab
// just picked doesn't until the application has heard of it.
func (v *mainView) fill(n gunim.Node, t Tab, u *gunim.UI) bool {
	switch n := n.(type) {
	case *downloadsView:
		n.show(v.state, u)
		return true
	case *searchView:
		if t.Search != nil && t.Search != n.cur {
			n.cur = t.Search
			n.show(*t.Search, u)
		}
		return t.Search != nil
	case *detailsView:
		if t.Details != nil {
			n.show(*t.Details, u)
		}
		return t.Details != nil
	case *serversView:
		if t.Servers != nil {
			n.show(*t.Servers, u)
		}
		return t.Servers != nil
	case *browserView:
		if t.Browser != nil {
			n.show(*t.Browser, u)
		}
		return t.Browser != nil
	case *sitesView:
		if t.Sites != nil {
			n.show(*t.Sites, u)
		}
		return t.Sites != nil
	case *notesView:
		if t.Notes != nil {
			n.show(*t.Notes, u)
		}
		return t.Notes != nil
	}
	return true
}

func (v *mainView) show(s MainState, u *gunim.UI) {
	v.state = s
	if v.bar != nil {
		v.showHead(s, u)
		v.showMenus(s)
		v.status.show(s.Net, s.VPN)
		if !v.clipChecked && s.WatchClipboard {
			v.clipChecked = true
			v.checkClipboard(u)
		}
	}
	if s.Notice != "" {
		// Otherwise the words stay while the fold shuts over them.
		v.notice.Text = s.Notice
	}
	v.noticeF.SetOpen(s.Notice != "", u)

	looks := len(s.Tabs) != len(v.tabs)
	next := make(map[string]Tab, len(s.Tabs))
	for _, t := range s.Tabs {
		was := v.tabs[t.ID]
		looks = looks || was.Title != t.Title || was.Badge != t.Badge || was.Tone != t.Tone ||
			was.Paused != t.Paused || was.Held != t.Held || was.Done != t.Done || was.Music != t.Music
		if t.Search == nil {
			// Behind another tab, it keeps what it last said.
			t.Search = was.Search
		}
		next[t.ID] = t
		v.stale[t.ID] = true
	}
	v.tabs = next
	switch {
	case s.Rev != v.rev:
		v.rev = s.Rev
		v.dock.SetLayout(s.Layout, u)
	case looks:
		v.dock.Refresh(u)
	}
	for id := range v.panes {
		if win, ok := s.Layout.Where(id); !ok || win != v.dock.Win() {
			delete(v.panes, id)
			delete(v.stale, id)
		}
	}
	if s.Front != v.front {
		v.front = s.Front
		if slices.Contains(v.dock.Shown(), s.FrontTab) {
			v.dock.SetActive(s.FrontTab, u)
		}
	}
	v.freshen(u)
	u.Invalidate()
}

func (v *mainView) showHead(s MainState, u *gunim.UI) {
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
	v.mark.set(s.VPN, u)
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
	v.place.Label = s.Location
}

// Layout implements [gunim.Node].
func (v *mainView) Layout(c gunim.Constraints, f gunim.Frame, kids gunim.Children) geom.Size {
	theStage(f).beside = func(hash string) bool {
		shown := v.dock.Shown()
		return slices.Contains(shown, tabDownloads) && slices.Contains(shown, detailsPrefix+hash)
	}
	return v.Flex.Layout(c, f, kids)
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
			{widget.MenuItem{Label: "New &search", Hint: "Ctrl+T", Icon: icon.Search}, OpenSearch{}},
			{widget.MenuItem{Label: "&Notes", Icon: icon.ListTodo}, OpenNotes{}},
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
