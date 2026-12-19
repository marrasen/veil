package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/driver"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/search"
	"github.com/marrasen/veil/settings"
)

// The lock: a PIN or password Veil's settings are encrypted with. Veil
// asks for it as it starts, before it can connect, and after Lock Veil,
// while downloads go on. Backups of the settings live here too: they
// take a password of their own.

// minPIN is the fewest characters a PIN or password has.
const minPIN = 4

// LockState is what the lock page shows.
type LockState struct {
	// Cold says Veil has just started and knows no settings yet, so the
	// VPN is off.
	Cold    bool
	Busy    bool
	Problem string
	// Tries counts the wrong answers, so each empties the field.
	Tries int
}

// The questions askView asks.
const (
	askSetPIN    = "set"
	askChangePIN = "change"
	askDropPIN   = "drop"
	askBackup    = "backup"
	askRestore   = "restore"
	askReset     = "reset"
	// Sharing search sites, and opening a file of them.
	askShare     = "share"
	askOpenSites = "sites"
)

// AskState is a dialog that asks for a PIN or password.
type AskState struct {
	ID   int
	Kind string
	// Current says to ask for the PIN in use as well.
	Current bool
	// File is the backup to restore, or the search sites to open.
	File    string
	Problem string
}

// Intents of the lock page and its dialogs.
type (
	Unlock    struct{ PIN string }
	LockVeil  struct{}
	ForgotPIN struct{}
	// AskSecret opens the dialog for Kind.
	AskSecret struct{ Kind string }
	// SecretAnswer is what a dialog was answered: the PIN in use, and
	// the new PIN or the backup's password.
	SecretAnswer struct {
		ID           int
		Current, New string
	}
	SecretCancel  struct{ ID int }
	RestoreBackup struct{}
)

func init() {
	gunim.RegisterType[LockState]("veil.lock")
	gunim.RegisterType[AskState]("veil.ask")
	gunim.RegisterType[Unlock]("veil.unlock")
	gunim.RegisterType[LockVeil]("veil.lockveil")
	gunim.RegisterType[ForgotPIN]("veil.forgotpin")
	gunim.RegisterType[AskSecret]("veil.asksecret")
	gunim.RegisterType[SecretAnswer]("veil.secretanswer")
	gunim.RegisterType[SecretCancel]("veil.secretcancel")
	gunim.RegisterType[RestoreBackup]("veil.restorebackup")
}

func registerLock(w *gunim.Window) {
	registerScreen(w, "lock", depthLock, buildLock, (*lockView).show)
	gunim.RegisterView(w, "ask", buildAsk, nil)
}

// handleLocked handles the few intents there are while Veil is locked.
// Any other comes from a view that was still leaving.
func (a *app) handleLocked(in gunim.Intent) {
	switch in := in.(type) {
	case Unlock:
		a.unlock(in.PIN)
	case ForgotPIN:
		a.ask(AskState{Kind: askReset})
	case SecretAnswer:
		if a.asked.ID == in.ID && a.asked.Kind == askReset {
			a.asked = AskState{}
			a.reset()
			return
		}
	case SecretCancel:
		a.asked = AskState{}
	}
	a.publish()
}

// lockNow puts the lock page in place of everything the window shows.
// The VPN and the downloads go on.
func (a *app) lockNow() {
	if a.lock == nil || a.locked || a.view == "setup" {
		return
	}
	if a.hasWindow() {
		_ = a.c.Unmount("remove")
		if a.offerShown != 0 {
			_ = a.c.Unmount(offerID(a.offerShown))
		}
		if a.asked.ID != 0 {
			_ = a.c.Unmount(askID(a.asked.ID))
		}
		if a.importing.ID != 0 {
			_ = a.c.Unmount(importID(a.importing.ID))
		}
	}
	a.offerShown, a.asked, a.importing = 0, AskState{}, ImportState{}
	a.forgetSearch()
	a.locked, a.unlocking, a.lockSays, a.lockTries = true, false, "", 0
	a.detail, a.notice, a.serverFilter = "", "", ""
	a.mount("lock")
	a.updateTray()
}

// unlock tries pin, off serve's goroutine: it takes a moment.
func (a *app) unlock(pin string) {
	if !a.locked || a.unlocking || pin == "" {
		return
	}
	a.unlocking, a.lockSays = true, ""
	lock, cold := a.lock, a.cold
	go func() {
		var s settings.Settings
		var err error
		if cold {
			s, lock, err = settings.Unlock(pin)
		} else if !lock.Matches(pin) {
			err = settings.ErrWrongPassword
		}
		a.post(func(a *app) {
			// Reset meanwhile, there is nothing left to unlock.
			if !a.locked || !a.unlocking {
				return
			}
			a.unlocking = false
			if err != nil {
				a.lockTries++
				a.lockSays = "That isn't the PIN or password."
				if !errors.Is(err, settings.ErrWrongPassword) {
					a.lockSays = "Couldn't unlock: " + err.Error()
				}
				a.publish()
				return
			}
			a.locked, a.cold, a.lockSays, a.lockTries = false, false, "", 0
			if cold {
				a.s, a.lock = s, lock
				a.startProxy()
				if !a.s.Configured() && a.fake == nil {
					a.setup = a.newSetup()
					a.mount("setup")
					return
				}
				a.mount(startView())
				a.startUp()
			} else {
				a.mount("main")
			}
			a.updateTray()
			a.publish()
			a.showOffer()
		})
	}()
}

// reset starts Veil over, for a forgotten PIN: the settings can't be
// read, so they go, and so does the list of downloads, which the PIN
// kept from whoever is at the computer.
func (a *app) reset() {
	a.disconnect()
	a.wiped = true
	a.forgetSearch()
	err := engine.ForgetAll(a.stateDir)
	s, derr := settings.Delete()
	err = errors.Join(err, derr, os.RemoveAll(filepath.Join(a.stateDir, "incoming")))
	a.s, a.lock = s, nil
	a.locked, a.cold, a.unlocking, a.lockSays, a.lockTries = false, false, false, "", 0
	a.shown, a.offers, a.pending, a.forgotten, a.restored = nil, nil, nil, nil, ""
	a.done, a.held, a.history = map[string]bool{}, map[string]bool{}, map[string]*speedLog{}
	a.restartProxy()
	a.setup = a.newSetup()
	if err != nil {
		a.setup.Notice = "Not everything could be deleted: " + err.Error()
	}
	a.mount("setup")
	a.updateTray()
}

func (a *app) newSetup() SetupState {
	return SetupState{Step: stepWelcome, Downloads: a.s.Folders[0].Path, UseFile: a.s.WireGuard != ""}
}

// The dialogs.

func askID(id int) gunim.ID { return gunim.ID(fmt.Sprintf("ask-%d", id)) }

func (a *app) ask(s AskState) {
	if !a.hasWindow() || a.asked.ID != 0 || a.locked != (s.Kind == askReset) {
		return
	}
	a.askSeq++
	s.ID = a.askSeq
	switch s.Kind {
	case askSetPIN:
		if a.lock != nil {
			s.Kind = askChangePIN
		}
		s.Current = a.lock != nil
	case askDropPIN, askBackup:
		s.Current = a.lock != nil
	}
	if s.Kind == askDropPIN && a.lock == nil {
		return
	}
	a.asked = s
	_ = a.c.Mount(gunim.Root, askID(s.ID), "ask", s)
	_ = a.c.Focus(askID(s.ID))
}

// answered does what the open dialog was about, off serve's goroutine,
// since making a key takes a moment.
func (a *app) answered(in SecretAnswer) {
	q := a.asked
	if q.ID != in.ID {
		return
	}
	a.asked = AskState{}
	lock, s, c := a.lock, a.s.Clone(), a.c
	// again asks once more, saying what was wrong.
	again := func(why string) {
		a.post(func(a *app) {
			q.Problem = why
			a.ask(q)
		})
	}
	go func() {
		if q.Current && (lock == nil || !lock.Matches(in.Current)) {
			again("That isn't the PIN or password you have now.")
			return
		}
		switch q.Kind {
		case askSetPIN, askChangePIN:
			l, err := settings.NewLock(in.New)
			a.post(func(a *app) {
				if err != nil {
					a.notice = err.Error()
				} else {
					a.setLock(l, "Veil's settings are encrypted with your PIN or password. Veil asks for it the next time it starts.")
				}
				a.publish()
			})
		case askDropPIN:
			a.post(func(a *app) {
				a.setLock(nil, "Veil no longer asks for a PIN or password.")
				a.publish()
			})
		case askBackup:
			b, err := settings.Backup(s, in.New)
			if err != nil {
				again(err.Error())
				return
			}
			path, err := c.SaveFile(a.ctx, driver.SaveOptions{
				Title: "Back up Veil's settings", Name: "Veil backup " + time.Now().Format("2006-01-02") + ".veilbackup",
				Filters: []driver.FileFilter{{Name: "Veil backup", Patterns: []string{"*.veilbackup"}}},
			})
			if err != nil || path == "" {
				return
			}
			if filepath.Ext(path) == "" {
				path += ".veilbackup"
			}
			err = settings.WriteFile(path, b)
			a.post(func(a *app) {
				a.notice = "Settings backed up to " + path + "."
				if err != nil {
					a.notice = "Couldn't write the backup: " + err.Error()
				}
				a.publish()
			})
		case askShare:
			b, err := settings.Share(s.Sites, in.New)
			if err != nil {
				again(err.Error())
				return
			}
			path, err := c.SaveFile(a.ctx, driver.SaveOptions{
				Title: "Share your search sites", Name: "Search sites" + shareExt,
				Filters: []driver.FileFilter{{Name: "Veil search sites", Patterns: []string{"*" + shareExt}}},
			})
			if err != nil || path == "" {
				return
			}
			if filepath.Ext(path) == "" {
				path += shareExt
			}
			err = settings.WriteFile(path, b)
			a.post(func(a *app) {
				a.notice = "Saved to " + path + ". Your friends import it under Search → Sites, or drop it on Veil's window."
				if err != nil {
					a.notice = "Couldn't write the file: " + err.Error()
				}
				a.publish()
			})
		case askOpenSites:
			b, err := readShareFile(q.File)
			var sites []search.Source
			if err == nil {
				sites, err = settings.ReadShare(b, in.New)
			}
			switch {
			case errors.Is(err, settings.ErrWrongPassword):
				again("That password doesn't open this file, or the file is damaged.")
			case err != nil:
				again("Couldn't import it: " + err.Error() + ".")
			default:
				a.post(func(a *app) { a.offerSites(sites); a.publish() })
			}
		case askRestore:
			b, err := readBackupFile(q.File)
			var back settings.Settings
			if err == nil {
				back, err = settings.ReadBackup(b, in.New)
			}
			switch {
			case errors.Is(err, settings.ErrWrongPassword):
				again("That password doesn't open this backup, or the file is damaged.")
			case err != nil:
				again("Couldn't read the backup: " + err.Error() + ".")
			default:
				a.post(func(a *app) {
					if !a.locked {
						a.restore(back)
					}
				})
			}
		}
	}()
}

func readBackupFile(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("the file is gone")
	}
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > 4<<20 {
		return nil, errors.New("that file isn't a Veil backup")
	}
	return os.ReadFile(path)
}

// setLock encrypts the settings with l from now on, or with Windows'
// encryption alone when it is nil. If they can't be saved, the lock
// before stays.
func (a *app) setLock(l *settings.Lock, says string) {
	if err := settings.Save(a.s, l); err != nil {
		a.notice = "Nothing was changed. Couldn't save the settings: " + err.Error()
		return
	}
	a.lock, a.notice = l, says
	a.updateTray()
}

func (a *app) chooseBackup() {
	a.choose(driver.ChooseOptions{
		Title:   "Choose a Veil backup",
		Filters: []driver.FileFilter{{Name: "Veil backup", Patterns: []string{"*.veilbackup"}}, {Name: "All files", Patterns: []string{"*"}}},
	}, func(a *app, paths []string) { a.ask(AskState{Kind: askRestore, File: paths[0]}) })
}

// restore puts a backup's settings in place. A backup holds no VPN key:
// this computer keeps its own where the account is the same, and
// otherwise logs in to the backup's account for a new one. Until that
// login works, the key it has stays.
func (a *app) restore(back settings.Settings) {
	wasOn := a.vpn == PhaseDone || a.vpn == PhaseWorking
	fromSetup := a.view == "setup"
	account, had := back.Account, a.s
	back.Secrets, back.Device = had.Secrets, had.Device
	if account != "" {
		back.WireGuard = ""
	}
	a.s = back
	a.setup.Downloads = a.s.Folder
	if had.ProxyPort != back.ProxyPort {
		a.restartProxy()
	}
	if login := account != "" && (account != had.Account || !had.LoggedIn()); login || !a.s.Configured() {
		// Saved with the key it had: a login that fails loses nothing.
		a.s.WireGuard = had.WireGuard
		a.save()
		a.disconnect()
		a.setup = SetupState{Step: stepMullvad, Downloads: a.s.Folder, UseFile: !login}
		a.setup.Notice = "The backup's settings are in place. They came with no WireGuard file, so add one here or log in."
		if login {
			a.restored = account
			a.setup.Notice = "The backup's settings are in place. Veil logs in to its Mullvad account to get this computer a VPN key."
			a.logIn(account)
		}
		if !fromSetup {
			a.mount("setup")
		}
		a.updateTray()
		a.publish()
		return
	}
	a.save()
	a.notice = "Settings restored from the backup."
	if fromSetup {
		a.mount("main")
	}
	if wasOn || fromSetup {
		a.connect()
	}
	a.updateTray()
	a.publish()
}

// restartProxy starts the browser proxy again, on the port the settings
// now say.
func (a *app) restartProxy() {
	if a.proxy != nil {
		a.proxy.Close()
	}
	a.proxy, a.proxyAddr = nil, ""
	a.net, a.proxyAt = NetState{}, time.Time{}
	a.startProxy()
}

// The lock page.

type lockView struct {
	*widget.Flex
	says, problem *widget.Label
	pin           *widget.TextField
	open          *widget.Button
	tries         int
	shown         bool
}

func buildLock(LockState) *lockView {
	v := &lockView{}
	lock := widget.NewIcon(icon.LockKeyhole, "")
	title := widget.NewLabel("Veil is locked")
	title.Size = titleText
	head := widget.Row(lock, title)
	head.Cross = widget.CrossCenter
	v.says = widget.NewLabel("")
	v.says.Color, v.says.LineHeight, v.says.Fades = faintInk, 20, true
	v.pin = widget.NewTextField()
	v.pin.Placeholder = "PIN or password"
	v.pin.Icon = icon.KeyRound
	v.pin.Secret = true
	v.pin.OnCommit = func(text string, _ *gunim.UI) gunim.Intent { return Unlock{PIN: text} }
	v.open = widget.NewButton("Unlock")
	v.open.Kind, v.open.Icon = widget.ButtonPrimary, icon.LockOpen
	v.open.OnClick = func(*gunim.UI) gunim.Intent { return Unlock{PIN: v.pin.Text()} }
	field := widget.Row(v.pin, v.open).Grow(v.pin, 1)
	field.Cross = widget.CrossCenter
	v.problem = widget.NewLabel("")
	v.problem.Color, v.problem.Fades = badInk, true
	forgot := widget.NewLink("Forgot it?")
	forgot.Size = smallText
	forgot.OnClick = widget.Sends(ForgotPIN{})
	col := widget.Column(head, v.says, field, v.problem, forgot)
	col.Cross = widget.CrossStretch
	above, below := widget.NewSpacer(), widget.NewSpacer()
	v.Flex = widget.Column(above, widget.NewPad(widget.NewSized(col, 420, 0)), below).Grow(above, 1).Grow(below, 2)
	v.Flex.Cross = widget.CrossCenter
	return v
}

func (v *lockView) show(s LockState, u *gunim.UI) {
	v.says.Text = "The VPN and your downloads go on while Veil is locked."
	if s.Cold {
		v.says.Text = "Unlock it to turn the VPN on and carry on with your downloads. Until then nothing is sent."
	}
	v.problem.Text = s.Problem
	v.open.Disabled = s.Busy
	v.open.Label = "Unlock"
	if s.Busy {
		v.open.Label = "Unlocking…"
	}
	if s.Tries != v.tries {
		v.tries = s.Tries
		v.pin.SetText("", u)
		u.Focus(v.pin)
	}
	if !v.shown {
		v.shown = true
		u.FocusFirstLaidOut(v.pin)
	}
	u.Invalidate()
}

// buildAsk is the dialog for each question about a PIN or password.
func buildAsk(s AskState) *widget.Dialog {
	var title, about, ok string
	newLabel, least := "", 0
	ic := icon.LockKeyhole
	switch s.Kind {
	case askSetPIN, askChangePIN:
		title, ok, newLabel, least = "Lock Veil with a PIN or password", "Lock", "PIN or password", minPIN
		if s.Kind == askChangePIN {
			title, ok, newLabel = "Change the PIN or password", "Change", "New one"
		}
		about = "It encrypts all of Veil's settings, your Mullvad account number and the list of downloads included. Veil asks for it each time it starts, and until you type it the VPN stays off and downloads wait.\n\nNobody can recover it. If you forget it, you set Veil up again. The downloaded files themselves aren't encrypted: anyone who can open their folder sees them."
	case askDropPIN:
		title, ok = "Turn off the PIN or password?", "Turn off"
		about = "Veil then starts without asking. Its settings stay encrypted under your Windows login."
		ic = icon.LockOpen
	case askBackup:
		title, ok, newLabel, least = "Back up Veil's settings", "Choose where…", "Backup password", settings.MinBackupPassword
		about = fmt.Sprintf("The file holds your settings and Mullvad account number, encrypted with this password. Make it long, at least %d characters: the password alone protects the file, and nobody can recover it.\n\nThis computer's VPN key and your list of downloads aren't in it.", settings.MinBackupPassword)
		ic = icon.Archive
	case askRestore:
		title, ok = "Restore "+filepath.Base(s.File), "Restore"
		about = "The backup's settings replace the ones Veil has now. Your downloads, and this computer's PIN or password, stay as they are."
		ic = icon.ArchiveRestore
	case askShare:
		title, ok, newLabel, least = "Share your search sites", "Choose where…", "Password (optional)", settings.MinBackupPassword
		about = fmt.Sprintf("The file holds your search sites, to import in a friend's Veil. Nothing else is in it: not your account, your favorites or your downloads.\n\nWith a password, of at least %d characters, only those who have it can open the file. Without one, anyone who gets the file can read the addresses.", settings.MinBackupPassword)
		ic = icon.Share2
	case askOpenSites:
		title, ok = "Open "+filepath.Base(s.File), "Open"
		about = "This file of search sites has a password. Ask whoever gave it to you."
		ic = icon.Globe
	case askReset:
		title, ok = "Start over without the PIN?", "Delete and start over"
		about = "The settings can't be read without the PIN or password. Veil deletes them and its list of downloads, stops the VPN, and you set it up again. The downloaded files stay.\n\nIf you have a backup, you can restore it afterwards. This computer's old device stays on your Mullvad account until you remove it there."
	}
	d := widget.NewDialog(title)
	d.Icon, d.Danger = ic, s.Kind == askReset
	says := widget.NewLabel(about)
	says.LineHeight = 20
	parts := []gunim.Node{says}
	if s.Problem != "" {
		p := widget.NewLabel(s.Problem)
		p.Color = badInk
		parts = append(parts, p)
	}
	form := widget.NewForm()
	secret := func(label string) *widget.TextField {
		f := widget.NewTextField()
		f.Secret = true
		form.Add(label, f)
		return f
	}
	var current, fresh, repeat *widget.TextField
	if s.Current {
		current = secret("Current PIN or password")
	}
	switch {
	case newLabel != "":
		fresh, repeat = secret(newLabel), secret("Again")
	case s.Kind == askRestore:
		fresh = secret("Backup password")
	case s.Kind == askOpenSites:
		fresh = secret("Password")
	}
	if len(form.Children()) > 0 {
		parts = append(parts, form)
	}
	body := widget.Column(parts...)
	body.Cross = widget.CrossStretch
	d.Body = &askBody{Flex: body, form: form}
	d.Width = 520
	d.SetButtons(ok, "Cancel")
	d.Check = func() string {
		if s.Kind == askShare && fresh.Text() == "" && repeat.Text() == "" {
			return "" // no password, as the dialog says it may be
		}
		return checkSecrets(current, fresh, repeat, least)
	}
	d.OnAccept = func(*gunim.UI) gunim.Intent {
		return SecretAnswer{ID: s.ID, Current: textOf(current), New: textOf(fresh)}
	}
	d.OnDismiss = widget.Sends(SecretCancel{ID: s.ID})
	return d
}

// askBody is a dialog's words with the form under them. It tells the
// dialog of the form's fields, so it opens with the first one focused
// and Tab goes through them.
type askBody struct {
	*widget.Flex
	form *widget.Form
}

func (b *askBody) Focusables() []gunim.Node { return b.form.Focusables() }

func textOf(f *widget.TextField) string {
	if f == nil {
		return ""
	}
	return f.Text()
}

// checkSecrets says what is wrong with what was typed, or "".
func checkSecrets(current, fresh, repeat *widget.TextField, least int) string {
	switch {
	case current != nil && current.Text() == "":
		return "Type the PIN or password you have now."
	case fresh != nil && fresh.Text() == "":
		return "Type a PIN or password."
	case fresh != nil && utf8.RuneCountInString(fresh.Text()) < least:
		return fmt.Sprintf("Use at least %d characters.", least)
	case fresh != nil && repeat != nil && strings.TrimSpace(fresh.Text()) == "":
		return "Use more than spaces."
	case repeat != nil && repeat.Text() != fresh.Text():
		return "The two don't match."
	}
	return ""
}
