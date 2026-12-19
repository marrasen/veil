package main

import (
	"fmt"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/input"
	"github.com/marrasen/gunim/widget"
)

// setupView is the wizard a friend goes through once: what Veil does,
// the Mullvad file, the download folder, and a first connection.
type setupView struct {
	*widget.Flex
	pages *widget.Pages
	step  int
	steps [4]gunim.Node
	where *widget.Label

	// The Mullvad step: the account number, or a WireGuard file.
	account    *widget.TextField
	logIn      *widget.Button
	loginSays  *widget.Label
	notice     *widget.Label
	devices    *widget.List
	accountF   *widget.Fold
	fileF      *widget.Fold
	swap       *widget.Link
	useFile    bool
	config     *widget.TextArea
	configSays *widget.Label
	mullvadOn  *widget.Button

	// The folder step.
	folder *widget.Label

	// The connect step.
	bar      *widget.ProgressBar
	detail   *widget.Label
	connect  *widget.Button
	lockSays *widget.Label
	lock     *widget.Button
	// The buttons fold away along their row while they don't apply.
	finishF, retryF, connectF *widget.Fold
}

func registerSetup(w *gunim.Window) {
	registerScreen(w, "setup", depthSetup, buildSetup, (*setupView).show)
}

func buildSetup(s SetupState) *setupView {
	v := &setupView{step: -1}
	v.steps[stepWelcome] = v.buildWelcome()
	v.steps[stepMullvad] = v.buildMullvad()
	v.steps[stepFolder] = v.buildFolder()
	v.steps[stepConnect] = v.buildConnect()
	v.pages = widget.NewPages(v.steps[stepWelcome])
	v.pages.InTurn = true

	v.where = widget.NewLabel("")
	v.where.Size, v.where.Color, v.where.Fades = smallText, faintInk, true
	shield := widget.NewIcon(icon.ShieldCheck, "")
	name := widget.NewLabel("Veil")
	name.Size = widget.HeadingSize
	spacer := widget.NewSpacer()
	head := widget.Row(shield, name, spacer, v.where).Grow(spacer, 1)
	head.Cross = widget.CrossCenter

	col := widget.Column(head, widget.NewDivider(), v.pages).Grow(v.pages, 1)
	col.Cross = widget.CrossStretch
	v.Flex = widget.Column(widget.NewPad(widget.NewSized(col, 620, 0)))
	v.Flex.Cross = widget.CrossCenter
	return v
}

// page lays a step out: a title, words, and the step's own parts, with
// the buttons along the bottom.
func page(title, body string, parts []gunim.Node, buttons ...gunim.Node) gunim.Node {
	t := widget.NewLabel(title)
	t.Size = titleText
	b := widget.NewLabel(body)
	b.LineHeight = 21
	kids := append([]gunim.Node{t, b}, parts...)
	spacer := widget.NewSpacer()
	row := widget.Row(append([]gunim.Node{spacer}, buttons...)...).Grow(spacer, 1)
	row.Cross = widget.CrossCenter
	row.PartGaps = true
	content := widget.Column(kids...)
	content.Cross = widget.CrossStretch
	col := widget.Column(content, widget.NewSpacer(), row)
	col.Cross = widget.CrossStretch
	col.Grow(col.Children()[1], 1)
	return widget.NewPad(col)
}

func primary(label string, ic *icon.Icon, in gunim.Intent) *widget.Button {
	b := widget.NewButton(label)
	b.Kind = widget.ButtonPrimary
	b.Icon = ic
	b.OnClick = widget.Sends(in)
	return b
}

func plain(label string, ic *icon.Icon, in gunim.Intent) *widget.Button {
	b := widget.NewButton(label)
	b.Icon = ic
	b.OnClick = widget.Sends(in)
	return b
}

func (v *setupView) buildWelcome() gunim.Node {
	points := []string{
		"Downloads torrents through Mullvad VPN, and through nothing else. Veil carries its own VPN connection inside the app, so if the VPN drops, downloads stop. There is no other way out.",
		"Doesn't change Windows. No VPN adapter, no driver, no admin rights, and the rest of your computer keeps using the internet as usual.",
		"Asks only Mullvad's DNS servers to look up addresses, never your internet provider's.",
	}
	var parts []gunim.Node
	for _, p := range points {
		check := widget.NewIcon(icon.Check, "")
		l := widget.NewLabel(p)
		l.LineHeight = 20
		r := widget.Row(check, l).Grow(l, 1)
		r.Cross = widget.CrossStart
		parts = append(parts, r)
	}
	note := widget.NewLabel("You need a Mullvad account. Setting up takes about two minutes.")
	note.Color = faintInk
	parts = append(parts, note)
	return page("Private downloads, simply",
		"Veil is a torrent app that can only talk to the internet through Mullvad.",
		parts, plain("Restore a backup…", icon.ArchiveRestore, RestoreBackup{}), primary("Get started", icon.ArrowRight, GoStep{Step: stepMullvad}))
}

func (v *setupView) buildMullvad() gunim.Node {
	// The account number: all most people need.
	v.account = widget.NewTextField()
	v.account.Placeholder = "1234 5678 9012 3456"
	v.account.Icon = icon.KeyRound
	v.account.Secret = true
	v.account.OnCommit = func(text string, _ *gunim.UI) gunim.Intent { return LogIn{Account: text} }
	v.logIn = widget.NewButton("Log in")
	v.logIn.Icon = icon.LogIn
	v.logIn.OnClick = func(*gunim.UI) gunim.Intent { return LogIn{Account: v.account.Text()} }
	field := widget.Row(v.account, v.logIn).Grow(v.account, 1)
	field.Cross = widget.CrossCenter
	v.loginSays = widget.NewLabel("")
	v.loginSays.Fades = true
	v.loginSays.LineHeight = 20
	v.devices = widget.NewList()
	note := widget.NewLabel("Veil adds this computer to your account as a device, with a key of its own, as the Mullvad app does. The account number is kept encrypted under your Windows login.")
	note.Size, note.Color, note.LineHeight = smallText, faintInk, 18
	accountCol := widget.Column(field, v.loginSays, v.devices, note)
	accountCol.Cross = widget.CrossStretch
	v.accountF = widget.NewFold(accountCol, true)

	// Or a WireGuard file, for those who'd rather not give the number.
	steps := widget.NewLabel("1. Log in at mullvad.net and open WireGuard configuration.\n" +
		"2. Generate a key, pick a server, and download the file.\n" +
		"3. Drop the file here, choose it, or paste what's in it.")
	steps.LineHeight = 22
	open := plain("Open mullvad.net", icon.ExternalLink, OpenMullvad{})
	choose := plain("Choose file…", icon.FileUp, ChooseConfig{})
	buttons := widget.Row(open, choose)
	v.config = widget.NewTextArea()
	v.config.Placeholder = "[Interface]\nPrivateKey = …"
	v.config.Rows = 4
	v.config.OnChange = func(text string, _ *gunim.UI) gunim.Intent { return ConfigText{Text: text} }
	drop := widget.NewDropZone(v.config)
	drop.Spot = func(d input.Drop, u *gunim.UI) (widget.DropSpot, bool) {
		b, ok := u.Bounds(drop)
		if len(d.Paths) == 0 || !ok {
			return widget.DropSpot{}, false
		}
		return widget.DropSpot{Key: "config", Rect: geom.Rect{Max: b.Size().Point()}, Radius: 8}, true
	}
	drop.OnDrop = func(_ widget.DropSpot, d input.Drop, _ *gunim.UI) gunim.Intent {
		return ConfigDropped{Paths: d.Paths}
	}
	v.configSays = widget.NewLabel("")
	v.configSays.Fades = true
	fileCol := widget.Column(steps, buttons, drop, v.configSays)
	fileCol.Cross = widget.CrossStretch
	v.fileF = widget.NewFold(fileCol, false)

	v.notice = widget.NewLabel("")
	v.notice.Color, v.notice.LineHeight = warnInk, 20
	v.notice.Fades = true
	v.swap = widget.NewLink("")
	v.swap.OnClick = func(*gunim.UI) gunim.Intent { return UseFile{On: !v.useFile} }

	back := plain("Back", nil, GoStep{Step: stepWelcome})
	back.Ghost = true
	v.mullvadOn = primary("Next", icon.ArrowRight, GoStep{Step: stepFolder})
	return page("Your Mullvad account",
		"Type your Mullvad account number, the 16 digits you log in with on mullvad.net.",
		[]gunim.Node{v.notice, v.accountF, v.fileF, v.swap}, back, v.mullvadOn)
}

// deviceRow is a device on a full account, with a button to remove it.
type deviceRow struct {
	*widget.Flex
	name, made *widget.Label
	remove     *widget.Button
}

func newDeviceRow(d DeviceRow) *deviceRow {
	r := &deviceRow{name: widget.NewLabel(""), made: widget.NewLabel(""), remove: widget.NewButton("Remove")}
	r.made.Size, r.made.Color = smallText, faintInk
	r.remove.Small, r.remove.Kind = true, widget.ButtonDanger
	r.remove.OnClick = widget.Sends(RemoveDevice{ID: d.ID})
	laptop := widget.NewIcon(icon.Laptop, "")
	spacer := widget.NewSpacer()
	r.Flex = widget.Row(laptop, r.name, r.made, spacer, r.remove).Grow(spacer, 1)
	r.Flex.Cross = widget.CrossCenter
	r.set(d, nil)
	return r
}

func (r *deviceRow) set(d DeviceRow, _ *gunim.UI) {
	r.name.Text = d.Name
	r.made.Text = "added " + d.Created
}

func (v *setupView) buildFolder() gunim.Node {
	v.folder = widget.NewLabel("")
	v.folder.Fades = true
	folderIcon := widget.NewIcon(icon.Folder, "")
	change := plain("Change…", nil, ChooseFolder{})
	row := widget.Row(folderIcon, v.folder, change).Grow(v.folder, 1)
	row.Cross = widget.CrossCenter
	back := plain("Back", nil, GoStep{Step: stepMullvad})
	back.Ghost = true
	return page("Where downloads go",
		"Finished downloads land in this folder. It can be any folder on this computer, a USB drive or a network drive.",
		[]gunim.Node{widget.NewCard(row)}, back, primary("Next", icon.ArrowRight, GoStep{Step: stepConnect}))
}

func (v *setupView) buildConnect() gunim.Node {
	v.bar = widget.NewProgressBar()
	v.bar.Indeterminate = true
	v.detail = widget.NewLabel("")
	v.detail.Fades = true
	v.detail.LineHeight = 21
	back := plain("Back", nil, GoStep{Step: stepFolder})
	back.Ghost = true
	v.connect = primary("Connect", icon.Lock, StartConnect{})
	v.lockSays = widget.NewLabel("")
	v.lockSays.LineHeight, v.lockSays.Fades = 20, true
	v.lock = plain("", nil, AskSecret{Kind: askSetPIN})
	lockRow := widget.Row(widget.NewIcon(icon.LockKeyhole, ""), v.lockSays, v.lock).Grow(v.lockSays, 1)
	lockRow.Cross = widget.CrossCenter
	v.retryF = hFold(plain("Try again", icon.RefreshCw, StartConnect{}), false)
	v.connectF = hFold(v.connect, true)
	v.finishF = hFold(primary("Start downloading", icon.ArrowRight, FinishSetup{}), false)
	return page("Connect",
		"Veil starts its VPN connection and asks Mullvad which address the internet sees, to check that everything goes through it.",
		[]gunim.Node{v.bar, v.detail, widget.NewCard(lockRow)}, back, v.retryF, v.connectF, v.finishF)
}

// show puts the wizard where the state says.
func (v *setupView) show(s SetupState, u *gunim.UI) {
	if s.Step != v.step {
		from := geom.Pt(1, 0)
		if s.Step < v.step {
			from = geom.Pt(-1, 0)
		}
		if v.step < 0 {
			from = geom.Point{}
		}
		v.pages.Show(v.steps[s.Step], from, u)
		v.step = s.Step
	}
	if s.Step == stepWelcome {
		v.where.Text = ""
	} else {
		v.where.Text = fmt.Sprintf("Step %d of 3", s.Step)
	}

	// Mullvad.
	v.useFile = s.UseFile
	v.accountF.SetOpen(!s.UseFile, u)
	v.fileF.SetOpen(s.UseFile, u)
	if s.UseFile {
		v.swap.Text = "Log in with your account number instead"
	} else {
		v.swap.Text = "Rather not give Veil your account number? Use a WireGuard file instead"
	}
	working := s.Login == PhaseWorking
	v.account.Disabled, v.logIn.Disabled = working, working
	if working {
		v.logIn.Label = "Logging in…"
	} else {
		v.logIn.Label = "Log in"
	}
	v.loginSays.Text = s.LoginSays
	v.notice.Text = s.Notice
	switch s.Login {
	case PhaseFailed:
		v.loginSays.Color = badInk
	case PhaseDone:
		v.loginSays.Color = goodInk
	default:
		v.loginSays.Color = faintInk
	}
	widget.Sync(v.devices, u, s.FullDevices,
		func(d DeviceRow) widget.Key { return widget.Key(d.ID) },
		newDeviceRow, (*deviceRow).set)
	switch {
	case s.ConfigProblem != "":
		v.configSays.Text = s.ConfigProblem
		v.configSays.Color = badInk
	case s.HaveConfig:
		name := s.ConfigName
		if name == "" {
			name = "your Mullvad server"
		}
		v.configSays.Text = "Ready: " + name
		v.configSays.Color = goodInk
	default:
		v.configSays.Text = ""
	}
	if s.UseFile {
		v.mullvadOn.Disabled = !s.HaveConfig
	} else {
		v.mullvadOn.Disabled = !s.LoggedIn
	}

	// Folder.
	v.folder.Text = s.Downloads

	// Connect.
	v.bar.Indeterminate = s.Phase == PhaseWorking
	v.bar.Disabled = s.Phase == PhaseFailed
	switch s.Phase {
	case PhaseDone:
		v.bar.SetValue(1, u)
	case PhaseIdle, PhaseFailed:
		v.bar.SetValue(0, u)
	}
	v.detail.Text = s.Detail
	v.detail.Color = widget.Ink
	if s.Phase == PhaseFailed {
		v.detail.Color = badInk
	} else if s.Phase == PhaseDone {
		v.detail.Color = goodInk
	}
	v.lockSays.Text, v.lock.Label = "Optional: lock Veil with a PIN or password, so nobody else at this computer can open it.", "Set one…"
	if s.HasLock {
		v.lockSays.Text, v.lock.Label = "Veil asks for your PIN or password when it starts.", "Change…"
	}
	v.connect.Disabled = s.Phase == PhaseWorking
	v.connectF.SetOpen(s.Phase == PhaseIdle || s.Phase == PhaseWorking, u)
	v.retryF.SetOpen(s.Phase == PhaseFailed, u)
	v.finishF.SetOpen(s.Phase == PhaseDone, u)
	u.Invalidate()
}

// hFold is a fold that runs along a row.
func hFold(n gunim.Node, open bool) *widget.Fold {
	f := widget.NewFold(n, open)
	f.Axis = widget.Horizontal
	return f
}
