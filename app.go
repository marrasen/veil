package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/driver"
	"github.com/marrasen/gunim/single"
	"github.com/marrasen/gunim/widget/dock"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/links"
	"github.com/marrasen/veil/mullvad"
	"github.com/marrasen/veil/proxy"
	"github.com/marrasen/veil/search"
	"github.com/marrasen/veil/settings"
	"github.com/marrasen/veil/tunnel"
)

// devStep, when 0 or more, opens the wizard on that step, and devView on
// that view ("browser" or "servers"), for screenshots.
var (
	devStep = -1
	devView string
	// startInTray starts with no window, once Veil is set up.
	startInTray bool
)

// app is the application half. Only serve's goroutine touches it; work
// done elsewhere comes back as a func on events. It outlives the window:
// closed, Veil keeps downloading, and the tray icon opens a new one.
type app struct {
	ctx    context.Context
	quit   context.CancelFunc
	ga     *gunim.App
	events chan func(*app)

	// c is the open window's client, or the zero Client while Veil runs
	// in the tray; view names the view it shows.
	// "main" is the one with the tabs.
	c    gunim.Client
	w    *gunim.Window
	view string
	// tabs is where the tabs stand, over every window, and sides are the
	// windows beside the main one. tabsRev goes up as the tabs move, so a
	// window shows them again, and front as one is brought to the front.
	// opener is the tab each was opened from, and lastTab the one used
	// last.
	tabs           dock.Layout
	sides          map[int]*sideWindow
	tabsRev, front int
	opener         map[string]string
	lastTab        string
	// at is the window the user last did something in, and dialogs where
	// each dialog opened.
	at      gunim.Client
	dialogs map[gunim.ID]gunim.Client

	s settings.Settings
	// lock is what the settings are encrypted with, or nil with no PIN
	// or password set. While locked, the window shows only the lock
	// page. cold says Veil has not been unlocked since it started: s
	// isn't the user's settings then, and is never saved.
	lock         *settings.Lock
	locked, cold bool
	// unlocking, lockSays and lockTries are how the lock page stands.
	unlocking bool
	lockSays  string
	lockTries int
	// asked is the open dialog that asks for a PIN or password, or has
	// no ID, and askSeq numbers them.
	asked  AskState
	askSeq int
	// restored is the account number from a restored backup, until Veil
	// has logged in to it. wiped says everything was deleted, so an
	// engine that was starting then leaves nothing either.
	restored string
	wiped    bool
	stateDir string
	setup    SetupState

	// relays is Mullvad's server list, as last fetched.
	relays mullvad.Relays
	// token is the access token of a login under way, and key the key
	// it registers, for when the account is full and a device must go.
	token   string
	key     mullvad.Key
	account string

	tun     *tunnel.Tunnel
	eng     *engine.Engine
	vpn     Phase
	exit    string
	problem string
	notice  string
	shown   []engine.Status
	done    map[string]bool
	// held says which downloads Veil stopped for the programs in them.
	held map[string]bool
	gen  int

	proxy     *proxy.Server
	proxyAddr string
	browsers  browserLog

	serverFilter string
	// pending are downloads the user said yes to that wait for the VPN.
	pending []pendingLink
	// offers are downloads waiting for the user's answer, offerSeq
	// numbers them, and offerShown is the one whose dialog is open, or 0.
	offers     []offer
	offerSeq   int
	offerShown int
	// clipSeen is the magnet link last found on the clipboard, offered
	// once.
	clipSeen string
	// history is each download's speeds, sampled at histAt.
	history map[string]*speedLog
	histAt  time.Time
	// finds are the searches, by tab, and findSeq numbers them. web is
	// the VPN's HTTP client they use, or nil while the VPN is off.
	finds   map[string]*finder
	findSeq int
	// musicLast says the last search was for music: a new one starts so.
	musicLast bool
	web       *http.Client
	// devOpened says the details were opened for a screenshot.
	devOpened bool
	// importing is the open dialog that asks about search sites in a
	// file, or has no ID, and importSeq numbers them.
	importing ImportState
	importSeq int
	// editing is the open dialog that adds or changes a search site, and
	// siteSeq numbers them.
	editing siteEdit
	siteSeq int
	// noteList is the list of notes shown, noting the open dialog about
	// notes, or has no ID, and noteSeq numbers them.
	noteList int
	noting   NoteDialog
	noteSeq  int
	// fake is the fake VPN, with -fakevpn.
	fake *fakeVPN
	// forgotten are downloads removed while no engine ran. An engine
	// that was starting meanwhile may have picked them up, so it is
	// told to remove them too.
	forgotten []ConfirmRemove
	// net is what the status bar shows, and proxySeen the proxy's
	// counters at proxyAt, to work out its rates.
	net          NetState
	proxySeen    proxy.Stats
	proxyAt      time.Time
	linksTried   bool
	linksProblem string
	toldTray     bool
	tray         trayLook
}

func (a *app) hasWindow() bool { return a.c != (gunim.Client{}) }

func newApp() *app {
	return &app{
		events: make(chan func(*app), 64),
		done:   map[string]bool{}, held: map[string]bool{}, history: map[string]*speedLog{},
		tabs: newTabs(), sides: map[int]*sideWindow{}, opener: map[string]string{}, lastTab: tabDownloads,
		dialogs: map[gunim.ID]gunim.Client{}, finds: map[string]*finder{},
	}
}

func serve(ctx context.Context, ga *gunim.App, shot func(gunim.Client)) error {
	ctx, quit := context.WithCancel(ctx)
	defer quit()
	a := newApp()
	a.ctx, a.quit, a.ga = ctx, quit, ga
	a.stateDir, _ = settings.Dir()

	// One Veil at a time: a second one started hands over and ends, and
	// this one shows its window.
	if took, _ := single.Hand(a.stateDir, single.Handover{Args: os.Args}); took {
		return nil
	}
	handovers, stopSingle, err := single.Listen(ctx, a.stateDir)
	if err == nil {
		defer stopSingle()
	}
	go freshIcons(a.stateDir, version, links.RefreshIcons)
	// Handed-over .torrent files that never got added, which an earlier
	// Veil kept here: Veil keeps no such history.
	_ = os.RemoveAll(filepath.Join(a.stateDir, "incoming"))

	defer a.disconnect()
	s, ok, err := settings.Load()
	a.s = s
	if errors.Is(err, settings.ErrLocked) {
		a.locked, a.cold = true, true
	} else if err != nil {
		a.notice = err.Error()
	}
	if devStep >= 0 {
		ok = false
	}
	if fakeVPNFlag {
		f, err := startFakeVPN(a.stateDir)
		if err != nil {
			return err
		}
		defer f.close()
		a.fake, ok = f, !a.locked
	}
	a.relays = loadRelays(a.stateDir)
	if !a.cold {
		a.startProxy()
	}
	defer func() {
		if a.proxy != nil {
			a.proxy.Close()
		}
	}()

	ga.StayOpen(true)
	defer ga.StayOpen(false)
	defer a.closeTray()

	if a.locked {
		a.view = "lock"
		if startInTray {
			_ = ga.TrayNotify("Veil is locked", "Open it and type your PIN or password to turn the VPN on and carry on with your downloads.")
		}
	} else if ok {
		a.view = "main"
		a.devTab()
		a.startUp()
	} else {
		a.view = "setup"
		a.setup = SetupState{Step: max(devStep, stepWelcome), Downloads: a.s.Folders[0].Path, UseFile: a.s.WireGuard != ""}
		if a.s.WireGuard != "" {
			a.useConfig(a.s.WireGuard)
		}
	}
	if !((ok || a.locked) && startInTray) {
		if err := a.openWindow(); err != nil {
			return err
		}
	}
	if shot != nil {
		shot(a.c)
	}
	a.updateTray()
	if ok || a.locked {
		a.takeLinks(os.Args[1:])
	}

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		var intents <-chan gunim.Envelope
		if a.hasWindow() {
			intents = a.c.Intents()
		}
		select {
		case <-ctx.Done():
			if a.hasWindow() {
				a.c.Close()
			}
			return nil
		case f := <-a.events:
			f(a)
		case h, ok := <-handovers:
			if ok {
				switch {
				case slices.Contains(h.Args, pingArg):
					// Only asks whether Veil still runs.
					h.Take(true)
				case slices.Contains(h.Args, quitArg):
					// The installer, before an update or an uninstall.
					h.Take(true)
					a.quit()
				default:
					h.Take(true)
					a.show()
					a.takeLinks(h.Args)
					a.publish()
				}
			} else {
				handovers = nil
			}
		case <-tick.C:
			a.refresh()
		case ev, ok := <-intents:
			if !ok {
				a.windowClosed()
				continue
			}
			a.at = a.c
			a.handle(ev.Intent)
		}
	}
}

// devTab opens the tab -view names.
func (a *app) devTab() {
	switch devView {
	case tabBrowser, tabServers, tabSites, tabNotes:
		a.openTab(devView)
	case "search":
		a.openSearch()
	}
}

// startUp connects, as Veil starts or is first unlocked.
func (a *app) startUp() {
	if a.fake != nil && fakeAddFlag {
		a.pending = append(a.pending, pendingLink{link: a.fake.sample.Magnet, hash: a.fake.sample.Hash, dir: a.s.Folder})
	}
	if devView == "" || devView == "details" || devView == "search" {
		a.connect()
	}
}

// post runs f on serve's goroutine.
func (a *app) post(f func(*app)) {
	select {
	case a.events <- f:
	case <-a.ctx.Done():
	}
}

// show brings the window up, opening one if Veil runs in the tray.
func (a *app) show() {
	if a.hasWindow() {
		a.at = a.c
		a.c.ToFront()
		return
	}
	if err := a.openWindow(); err != nil {
		a.notice = err.Error()
	}
}

// windowClosed keeps Veil running in the tray, once it is set up.
func (a *app) windowClosed() {
	a.c = gunim.Client{}
	a.offerShown, a.asked, a.importing = 0, AskState{}, ImportState{}
	a.noting = NoteDialog{}
	a.endEdit()
	clear(a.dialogs)
	a.gatherTabs()
	if a.locked {
		return
	}
	if !a.s.Configured() || a.view == "setup" {
		a.quit()
		return
	}
	a.view = "main"
	if !a.toldTray {
		a.toldTray = true
		_ = a.ga.TrayNotify("Veil keeps running", "Downloads go on in the background. To stop them, choose Quit Veil in the File menu or the tray icon's menu.")
	}
}

// mount shows view as the window's one view, in place of the one before:
// the setup, the lock, or the tabs. Only the tabs have windows beside it.
func (a *app) mount(view string) {
	if view != "main" {
		a.gatherTabs()
	}
	if a.hasWindow() && a.view != "" && a.view != view {
		_ = a.c.Unmount(gunim.ID(a.view))
	}
	a.view = view
	if a.hasWindow() {
		_ = a.c.Mount(gunim.Root, gunim.ID(view), view, a.state(view))
	}
}

func (a *app) state(view string) any {
	switch view {
	case "setup":
		s := a.setup
		s.HasLock = a.lock != nil
		return s
	case "lock":
		return LockState{Cold: a.cold, Busy: a.unlocking, Problem: a.lockSays, Tries: a.lockTries}
	}
	return a.mainState()
}

func (a *app) handle(in gunim.Intent) {
	if a.locked {
		a.handleLocked(in)
		return
	}
	if a.handleSearch(in) || a.handleNotes(in) {
		return
	}
	switch in := in.(type) {
	case dock.Change:
		a.moveTabs(in)
	case CloseNotice:
		a.notice = ""
	case GoStep:
		if a.setup.Step == stepMullvad && in.Step == stepFolder {
			// The way chosen on the step is the one used: a file replaces
			// a login, and a login a file. The device a file replaces
			// stays on the account until removed at mullvad.net.
			if a.setup.UseFile {
				a.s.Account, a.s.PrivateKey, a.s.Device = "", "", settings.Device{}
				a.s.Location, a.s.Relay = "", ""
			} else {
				a.s.WireGuard = ""
			}
		}
		a.setup.Step = in.Step
		if in.Step == stepConnect && a.setup.Phase != PhaseDone {
			a.setup.Phase, a.setup.Detail = PhaseIdle, ""
		}
	case UseFile:
		a.setup.UseFile = in.On
	case LogIn:
		if strings.TrimSpace(in.Account) == "" && a.restored != "" {
			in.Account = a.restored
		}
		a.logIn(in.Account)
	case LockVeil:
		a.lockNow()
		return
	case AskSecret:
		a.ask(AskState{Kind: in.Kind})
		return
	case SecretAnswer:
		a.answered(in)
		return
	case SecretCancel:
		if a.asked.ID == in.ID {
			a.asked = AskState{}
		}
		return
	case RestoreBackup:
		a.chooseBackup()
		return
	case RemoveDevice:
		a.removeDevice(in.ID)
	case ConfigText:
		a.useConfig(in.Text)
	case ConfigDropped:
		a.readConfigFile(in.Paths)
	case ChooseConfig:
		a.choose(driver.ChooseOptions{
			Title:   "Choose your Mullvad WireGuard file",
			Filters: []driver.FileFilter{{Name: "WireGuard configuration", Patterns: []string{"*.conf"}}, {Name: "All files", Patterns: []string{"*"}}},
		}, func(a *app, paths []string) { a.readConfigFile(paths) })
		return
	case OpenURL:
		if strings.HasPrefix(in.URL, "https://") || strings.HasPrefix(in.URL, "ms-settings:") {
			_ = a.in().OpenLink(in.URL)
		}
		return
	case RegisterLinks:
		a.registerLinks()
	case OpenMullvad:
		_ = a.c.OpenLink("https://mullvad.net/en/account")
		return
	case ChooseFolder:
		a.choose(driver.ChooseOptions{Title: "Where should downloads go?", Folders: true, Folder: a.s.Folder},
			func(a *app, paths []string) {
				a.s.Folders = []settings.Folder{{Name: settings.FolderName(paths[0]), Path: paths[0]}}
				a.s.Folder = paths[0]
				a.setup.Downloads = paths[0]
			})
		return
	case StartConnect:
		a.connect()
	case FinishSetup:
		a.mount("main")
		return
	case SetUpAgain:
		a.disconnect()
		a.setup = SetupState{Step: stepMullvad, Downloads: a.s.Folder, UseFile: !a.s.LoggedIn() && a.s.WireGuard != ""}
		if a.s.LoggedIn() {
			a.setup.LoggedIn, a.setup.DeviceName, a.setup.Login = true, a.s.Device.Name, PhaseDone
			a.setup.LoginSays = "Logged in. This computer is “" + a.s.Device.Name + "” in your account."
		}
		a.useConfig(a.s.WireGuard)
		a.mount("setup")
		return
	case SwitchVPN:
		if in.On {
			a.connect()
		} else {
			a.disconnect()
		}
		a.updateTray()
	case AddMagnet:
		a.offerMagnet(in.URI)
	case ClipboardMagnet:
		if a.s.IgnoreClipboard || in.URI == a.clipSeen {
			return
		}
		a.clipSeen = in.URI
		if m, err := metainfo.ParseMagnetUri(in.URI); err != nil || a.knows(m.InfoHash.HexString()) {
			return
		}
		a.offerMagnet(in.URI)
	case ChooseTorrents:
		a.choose(driver.ChooseOptions{
			Title: "Open torrent files", Multiple: true,
			Filters: []driver.FileFilter{{Name: "Torrent files", Patterns: []string{"*.torrent"}}},
		}, func(a *app, paths []string) {
			for _, p := range paths {
				a.offerFile(p)
			}
		})
		return
	case FilesDropped:
		for _, p := range in.Paths {
			a.offerFile(p)
		}
	case StartOffer:
		a.startOffer(in.ID, in.Folder)
	case CancelOffer:
		a.cancelOffer(in.ID)
	case OfferFolder:
		a.offerFolder(in.ID)
		return
	case OpenDetails:
		a.openTab(detailsPrefix + in.Hash)
	case PauseTorrent:
		if a.eng == nil {
			a.notice = "Connect first: downloads pause and resume while the VPN is on."
		} else if err := a.eng.SetPaused(in.Hash, in.On); err != nil {
			a.notice = err.Error()
		}
		a.refresh()
	case ArrangeTable:
		a.s.Table = in.Table
		a.save()
	case WatchClipboard:
		a.s.IgnoreClipboard = !in.On
		a.save()
	case ChooseStaging:
		a.choose(driver.ChooseOptions{Title: "Where should downloads go while they download?", Folders: true, Folder: a.s.Staging},
			func(a *app, paths []string) {
				a.s.Staging = paths[0]
				a.save()
			})
		return
	case ClearStaging:
		a.s.Staging = ""
		a.save()
	case PickFolder:
		a.s.Folder = in.Path
		a.save()
	case AddFolder:
		a.choose(driver.ChooseOptions{Title: "Add a download folder", Folders: true},
			func(a *app, paths []string) {
				a.s.AddFolder(paths[0])
				a.save()
			})
		return
	case ForgetFolder:
		a.s.RemoveFolder(in.Path)
		a.save()
	case RevealTorrent:
		if in.Path != "" {
			if _, err := os.Stat(in.Path); err == nil {
				_ = a.in().Reveal(in.Path)
				return
			}
		}
		_ = os.MkdirAll(in.Dir, 0o755)
		_ = a.in().Open(in.Dir)
		return
	case AskRemove:
		a.openDialog("remove", "remove", RemoveState{Hash: in.Hash, Name: in.Name})
		return
	case ConfirmRemove:
		a.forget(in.Hash, in.Files)
	case CancelRemove:
	case OpenBrowserSetup:
		a.openTab(tabBrowser)
	case OpenServers:
		a.serverFilter = ""
		a.openTab(tabServers)
		if len(a.relays.Relays) == 0 {
			a.fetchRelays()
		}
	case FilterServers:
		a.serverFilter = in.Text
	case PickLocation:
		a.pickLocation(in.Location)
		return
	case QuitVeil:
		a.quit()
		return
	case ShowAboutVeil:
		a.showAbout()
	case CheckUpdates:
		a.checkUpdates()
	case CloseWindow:
		if a.hasWindow() {
			a.c.Close()
			a.windowClosed()
		}
		return
	case KeepTorrents:
		a.s.KeepTorrentFiles = in.On
		a.save()
	default:
		return
	}
	a.publish()
}

// choose opens a file dialog, and hands what was chosen to then.
func (a *app) choose(o driver.ChooseOptions, then func(*app, []string)) {
	c := a.in()
	go func() {
		paths, err := c.ChooseFiles(a.ctx, o)
		if err == nil && len(paths) > 0 {
			a.post(func(a *app) { then(a, paths); a.publish() })
		}
	}()
}

func (a *app) say(err error) {
	if err != nil {
		a.notice = err.Error()
	} else {
		a.notice = ""
	}
}

func (a *app) save() {
	if a.cold {
		return
	}
	if err := settings.Save(a.s, a.lock); err != nil {
		a.notice = "Couldn't save settings: " + err.Error()
	}
}

// publish shows everything as it stands.
func (a *app) publish() {
	for _, f := range a.finds {
		f.state = nil
	}
	a.send()
}

// send is publish, without working out again what the searches show.
func (a *app) send() {
	if a.view == "main" {
		a.closeEmpty()
	}
	if !a.hasWindow() {
		return
	}
	s := a.state(a.view)
	_ = a.c.Update(gunim.ID(a.view), s)
	for _, w := range a.sides {
		_ = w.c.Update("main", s)
	}
}

func (a *app) mainState() MainState {
	return MainState{
		VPN: a.vpn, Exit: a.exit, Problem: a.problem, Notice: a.notice,
		Location: a.locationName(), Torrents: slices.Clone(a.shown),
		Speeds: a.speeds(), Table: a.s.Clone().Table,
		Folders: slices.Clone(a.s.Folders), Folder: a.s.Folder, Proxy: a.proxyAddr,
		HasLock:          a.lock != nil,
		KeepTorrentFiles: a.s.KeepTorrentFiles, Staging: a.s.Staging, WatchClipboard: !a.s.IgnoreClipboard,
		Net:  a.net,
		Tabs: a.tabStates(), Layout: a.tabs.Clone(), Rev: a.tabsRev, Front: a.front, FrontTab: a.lastTab,
	}
}

// speeds are the downloads' latest speeds, while the list of them shows.
func (a *app) speeds() map[string]SpeedState {
	if !a.tabs.Shows(tabDownloads) {
		return nil
	}
	last := func(v []float64) []float64 { return slices.Clone(v[max(len(v)-speedSpan-2, 0):]) }
	out := make(map[string]SpeedState, len(a.shown))
	for _, t := range a.shown {
		if l := a.history[t.Hash]; l != nil {
			out[t.Hash] = SpeedState{Down: last(l.down), Up: last(l.up), Samples: l.n}
		}
	}
	return out
}

func (a *app) locationName() string {
	if a.fake != nil {
		return "Fake VPN (testing)"
	}
	if a.s.Location == "" {
		if a.s.WireGuard != "" {
			return "Server from file"
		}
		return a.relays.Name("se")
	}
	return a.relays.Name(mullvad.Location(a.s.Location))
}

// startProxy opens the browser proxy. It stays up while Veil runs, and
// refuses everything while the VPN is down, so a browser set to use it
// never goes out directly.
func (a *app) startProxy() {
	s, err := proxy.Listen(a.s.ProxyPort, func(ctx context.Context, network, address string) (net.Conn, error) {
		t := tunnel.Active()
		if t == nil {
			return nil, proxy.ErrNoTunnel
		}
		return t.DialContext(ctx, network, address)
	})
	if err != nil {
		a.notice = fmt.Sprintf("The browser proxy couldn't start on port %d: %v", a.s.ProxyPort, err)
		return
	}
	s.Observe(a.browsers.observe)
	a.proxy, a.proxyAddr = s, s.Addr()
}

func (a *app) browserState() BrowserState {
	return BrowserState{Proxy: a.proxyAddr, VPN: a.vpn, Apps: a.browsers.snapshot(), Now: time.Now(), Links: a.linksState()}
}

// The WireGuard file.

func (a *app) useConfig(text string) {
	a.setup.HaveConfig, a.setup.ConfigName, a.setup.ConfigProblem = false, "", ""
	if strings.TrimSpace(text) == "" {
		return
	}
	cfg, err := tunnel.ParseConfig(text)
	if err != nil {
		a.setup.ConfigProblem = err.Error()
		return
	}
	a.s.WireGuard = text
	a.setup.HaveConfig = true
	a.setup.ConfigName = cfg.Name
	if a.setup.ConfigName == "" {
		a.setup.ConfigName = "server at " + cfg.Endpoint.Addr().String()
	}
	a.setup.Phase, a.setup.Detail = PhaseIdle, ""
}

func (a *app) readConfigFile(paths []string) {
	if len(paths) == 0 {
		return
	}
	b, err := os.ReadFile(paths[0])
	if err != nil {
		a.setup.ConfigProblem = err.Error()
		return
	}
	if len(b) > 64<<10 {
		a.setup.ConfigProblem = "that file is too large to be a WireGuard configuration"
		return
	}
	a.useConfig(string(b))
}

// dropTorrentFile deletes a .torrent file once its download is added,
// unless the user keeps them. Veil has its own copy by then.
func (a *app) dropTorrentFile(path string) {
	if !a.s.KeepTorrentFiles {
		_ = os.Remove(path)
	}
}

// forget removes a download and everything Veil keeps about it: its
// metadata, its magnet link, its record of done pieces. What it
// downloaded stays, unless files says to delete that too.
func (a *app) forget(hash string, files bool) {
	var err error
	if a.eng != nil {
		err = a.eng.Remove(hash, files)
		if errors.Is(err, engine.ErrMoving) {
			a.notice = "Not removed: " + err.Error() + "."
			return
		}
	} else {
		if err = a.makeKey(); err == nil {
			err = engine.Forget(a.stateDir, a.s.DownloadsKey, hash, files)
		}
		a.forgotten = append(a.forgotten, ConfirmRemove{Hash: hash, Files: files})
	}
	if err != nil {
		a.notice = "Removed, but something was left behind: " + err.Error()
	}
	delete(a.done, hash)
	delete(a.held, hash)
	delete(a.history, hash)
	a.shown = slices.DeleteFunc(a.shown, func(s engine.Status) bool { return s.Hash == hash })
	a.closeTab(detailsPrefix + hash)
}

// knows says a download is listed, asked about or waiting already.
func (a *app) knows(hash string) bool {
	return slices.ContainsFunc(a.shown, func(s engine.Status) bool { return s.Hash == hash }) ||
		slices.ContainsFunc(a.offers, func(o offer) bool { return o.hash == hash }) ||
		slices.ContainsFunc(a.pending, func(p pendingLink) bool { return p.hash == hash })
}

// Connecting.

// tunnelConfig makes the tunnel's configuration from the settings: this
// computer's key and address, and a server in the chosen location.
func (a *app) tunnelConfig() (tunnel.Config, string, error) {
	if a.fake != nil {
		return a.fake.srv.Client, "", nil
	}
	var cfg tunnel.Config
	if a.s.WireGuard != "" && !a.s.LoggedIn() {
		file, err := tunnel.ParseConfig(a.s.WireGuard)
		if err != nil {
			return cfg, "", err
		}
		if a.s.Location == "" {
			return file, "", nil
		}
		cfg.PrivateKey, cfg.Addresses = file.PrivateKey, file.Addresses
	} else {
		k, err := base64.StdEncoding.DecodeString(a.s.PrivateKey)
		if err != nil || len(k) != 32 {
			return cfg, "", errors.New("the saved key is damaged; set Veil up again")
		}
		copy(cfg.PrivateKey[:], k)
		ip, err := mullvad.Device{IPv4: a.s.Device.IPv4}.DeviceIPv4()
		if err != nil {
			return cfg, "", errors.New("the saved address is damaged; set Veil up again")
		}
		cfg.Addresses = []netip.Addr{ip}
	}
	if len(a.relays.Relays) == 0 {
		return cfg, "", errNoRelays
	}
	loc := mullvad.Location(a.s.Location)
	if loc == "" {
		loc = "se"
	}
	r, ok := a.relays.Find(a.s.Relay)
	if !ok || !r.Active || !r.Matches(loc) {
		var err error
		if r, err = a.relays.Pick(loc); err != nil {
			return cfg, "", err
		}
	}
	pub, _ := base64.StdEncoding.DecodeString(r.PublicKey)
	copy(cfg.PeerPublicKey[:], pub)
	cfg.Endpoint = netip.AddrPortFrom(netip.MustParseAddr(r.IPv4), 51820)
	cfg.DNS = []netip.Addr{tunnel.MullvadDNS}
	cfg.Name = r.Hostname
	return cfg, r.Hostname, nil
}

var errNoRelays = errors.New("Veil has no server list yet")

// makeKey makes the key the list of downloads is encrypted with, unless
// there is one. It is saved before anything is encrypted with it: lost,
// it would take the list along.
func (a *app) makeKey() error {
	if len(a.s.DownloadsKey) > 0 {
		return nil
	}
	key := engine.NewKey()
	s := a.s.Clone()
	s.DownloadsKey = key
	if a.view == "setup" && !s.LoggedIn() {
		// A WireGuard file is saved only once it has connected.
		s.WireGuard = ""
	}
	if err := settings.Save(s, a.lock); err != nil {
		return fmt.Errorf("couldn't save the settings: %w", err)
	}
	a.s.DownloadsKey = key
	// Settings that got lost took their key with them.
	if err := engine.DropEncrypted(a.stateDir); err != nil {
		a.notice = "An old list of downloads couldn't be deleted: " + err.Error()
	}
	return nil
}

// connect starts the tunnel, checks it, and starts the engine on it.
func (a *app) connect() {
	a.disconnect()
	a.gen++
	a.wiped = false
	gen := a.gen
	a.vpn, a.problem = PhaseWorking, ""
	a.setup.Phase, a.setup.Detail = PhaseWorking, "Starting the VPN connection…"
	if err := a.makeKey(); err != nil {
		a.failConnect(err)
		return
	}
	cfg, relay, err := a.tunnelConfig()
	if errors.Is(err, errNoRelays) {
		// The server list comes first; then try again.
		a.setup.Detail = "Fetching Mullvad's server list…"
		go func() {
			rs, err := fetchRelaysDirect(a.ctx)
			a.post(func(a *app) {
				if a.gen != gen {
					return
				}
				if err != nil {
					a.failConnect(fmt.Errorf("couldn't fetch Mullvad's server list: %w", err))
					return
				}
				a.relays = rs
				saveRelays(a.stateDir, rs)
				a.connect()
			})
		}()
		a.publish()
		return
	}
	if err != nil {
		a.failConnect(err)
		return
	}
	oldDir, key := a.s.Folders[0].Path, a.s.DownloadsKey
	progress := func(detail string) {
		a.post(func(a *app) {
			if a.gen == gen {
				a.setup.Detail = detail
				a.publish()
			}
		})
	}
	go func() {
		t, e, exit, err := bringUp(a.ctx, cfg, a.stateDir, key, oldDir, a.s.Port, progress)
		a.post(func(a *app) {
			if a.gen != gen {
				if e != nil {
					e.Close()
				}
				if t != nil {
					t.Close()
				}
				if a.wiped {
					_ = engine.ForgetAll(a.stateDir)
				}
				return
			}
			if err != nil {
				// A server that doesn't answer is skipped next time.
				a.s.Relay = ""
				a.failConnect(err)
				return
			}
			a.tun, a.eng = t, e
			a.setWeb(t.HTTPClient(search.Timeout))
			for _, h := range a.forgotten {
				_ = e.Remove(h.Hash, h.Files)
			}
			a.forgotten = nil
			a.vpn, a.problem = PhaseDone, ""
			a.exit = describeExit(exit)
			a.setup.Phase = PhaseDone
			a.setup.Detail = "Connected. The internet sees you as " + a.exit + ". Your own address stays hidden."
			if relay != "" {
				a.s.Relay = relay
			}
			a.save()
			if a.fake == nil {
				a.refreshRelaysIfOld(t)
			}
			a.refresh()
			a.addPending()
			a.updateOffer()
			a.updateTray()
			a.publish()
		})
	}()
	a.publish()
}

func (a *app) failConnect(err error) {
	a.vpn, a.problem = PhaseFailed, err.Error()
	a.setup.Phase, a.setup.Detail = PhaseFailed, err.Error()
	a.updateTray()
	a.publish()
}

func bringUp(ctx context.Context, cfg tunnel.Config, stateDir string, key []byte, oldDir string, port int, progress func(string)) (*tunnel.Tunnel, *engine.Engine, tunnel.Exit, error) {
	var exit tunnel.Exit
	// Before anything else, so it is done even if the VPN doesn't connect.
	if err := engine.Encrypt(stateDir, key); err != nil {
		return nil, nil, exit, err
	}
	t, err := tunnel.Start(cfg)
	if err != nil {
		return nil, nil, exit, err
	}
	progress("Asking Mullvad which address the internet sees…")
	for try := 0; ; try++ {
		cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		exit, err = t.Check(cctx)
		cancel()
		if err == nil {
			break
		}
		if try == 2 || ctx.Err() != nil {
			t.Close()
			return nil, nil, exit, fmt.Errorf("the VPN server didn't answer (%v). Check the internet connection or pick another location. If it keeps failing, the key may have been removed from your Mullvad account: set Veil up again", err)
		}
		progress("No answer yet, trying again…")
	}
	progress("Starting the torrent engine…")
	e, err := engine.New(t, stateDir, key, oldDir, port)
	if err != nil {
		t.Close()
		return nil, nil, exit, err
	}
	return t, e, exit, nil
}

func describeExit(e tunnel.Exit) string {
	place := e.Country
	if e.City != "" {
		place = e.City + ", " + e.Country
	}
	return fmt.Sprintf("%s in %s", e.IP, place)
}

func (a *app) disconnect() {
	a.gen++
	if a.proxy != nil {
		defer a.proxy.CutAll()
	}
	if a.eng != nil {
		a.eng.Close()
		a.eng = nil
	}
	a.setWeb(nil)
	if a.tun != nil {
		a.tun.Close()
		a.tun = nil
	}
	a.vpn, a.problem = PhaseIdle, ""
	for i := range a.shown {
		a.shown[i].DownRate, a.shown[i].UpRate, a.shown[i].Peers = 0, 0, 0
	}
}

// refresh shows the downloads as they stand, watches the tunnel, and
// tells of downloads that finish.
func (a *app) refresh() {
	listed := len(a.shown)
	if a.eng != nil {
		a.shown = a.eng.Snapshot()
		for _, t := range a.shown {
			if was, known := a.held[t.Hash]; t.Held && known && !was {
				name := "“" + t.Name + "” contains a program. It is likely malware."
				if a.locked {
					name = "It contains a program, and is likely malware."
				}
				_ = a.ga.TrayNotify("Veil stopped a download", name)
			}
			a.held[t.Hash] = t.Held
			if !t.HaveInfo {
				continue
			}
			was, known := a.done[t.Hash]
			if t.Completed && known && !was {
				name := t.Name
				if a.locked {
					name = "A download is complete."
				}
				_ = a.ga.TrayNotify("Downloaded", name)
			}
			a.done[t.Hash] = t.Completed
		}
		if hs := a.tun.LastHandshake(); !hs.IsZero() && time.Since(hs) > 3*time.Minute {
			a.problem = "The VPN server hasn't answered since " + hs.Format("15:04") + ". Downloads wait until it does; nothing is sent another way."
		} else {
			a.problem = ""
		}
		a.updateTray()
		if now := time.Now(); now.Sub(a.histAt) >= 900*time.Millisecond {
			a.histAt = now
			for _, t := range a.shown {
				l := a.history[t.Hash]
				if l == nil {
					l = &speedLog{}
					a.history[t.Hash] = l
				}
				l.add(t.DownRate, t.UpRate)
			}
		}
	}
	a.sampleNet()
	if devView == "details" && !a.locked && !a.devOpened && len(a.shown) > 0 {
		a.devOpened = true
		a.openTab(detailsPrefix + a.shown[0].Hash)
	}
	switch {
	case a.view != "main":
	case len(a.shown) != listed:
		// The searches say what is in Veil already.
		a.publish()
	default:
		a.send()
	}
}

// sampleNet reads the figures the status bar shows.
func (a *app) sampleNet() {
	n := NetState{Proxy: a.proxyAddr, ProxyPort: a.s.ProxyPort}
	if a.proxy != nil {
		st := a.proxy.Stats()
		now := time.Now()
		n.ProxyOpen, n.ProxyTotal = st.Open, st.Up+st.Down
		n.ProxyServed, n.ProxyFailed = st.Served, st.Failed
		n.ProxyDown, n.ProxyUp = a.net.ProxyDown, a.net.ProxyUp
		if dt := now.Sub(a.proxyAt).Seconds(); a.proxyAt.IsZero() || dt > 0.5 {
			if !a.proxyAt.IsZero() {
				n.ProxyDown = smoothRate(a.net.ProxyDown, float64(st.Down-a.proxySeen.Down)/dt)
				n.ProxyUp = smoothRate(a.net.ProxyUp, float64(st.Up-a.proxySeen.Up)/dt)
			}
			a.proxySeen, a.proxyAt = st, now
		}
	}
	if a.eng != nil {
		nw := a.eng.NetStats()
		n.Torrents = true
		n.DHTNodes, n.Peers, n.Connecting = nw.DHTNodes, nw.Peers, nw.Connecting
		n.DownTotal, n.UpTotal = nw.Down, nw.Up
		for _, t := range a.shown {
			n.Down += t.DownRate
			n.Up += t.UpRate
		}
	}
	a.net = n
}

// smoothRate eases a rate towards its latest reading, so the figures
// don't jump about every second. A rate under a byte a second shows as
// none.
func smoothRate(prev, now float64) float64 {
	r := prev*0.6 + now*0.4
	if r < 1 {
		return 0
	}
	return r
}
