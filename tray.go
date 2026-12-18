package main

import (
	"fmt"
	"image"
	"image/color"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/art"
)

// The window, and the tray icon that stays when it is closed.

func (a *app) openWindow() error {
	w, err := a.ga.NewWindow(gunim.WindowOptions{
		Title: "Veil",
		Size:  geom.Sz(840, 760),
		Root:  widget.NewSurface(),
		Icons: shieldIcons(shieldColor(PhaseDone)),
	})
	if err != nil {
		return err
	}
	w.RegisterTheme(widget.Dark())
	registerSetup(w)
	registerMain(w)
	registerBrowser(w)
	registerServers(w)
	registerAdd(w)
	registerDetails(w)
	registerLock(w)
	registerSearch(w)
	a.c = w.Client()
	if err := a.c.Mount(gunim.Root, gunim.ID(a.view), a.view, a.state(a.view)); err != nil {
		return err
	}
	a.offerShown = 0
	a.showOffer()
	return nil
}

// trayLook is what the tray shows, so it is set again only on a change.
type trayLook struct {
	set         bool
	vpn         Phase
	downloading int
	// cold says Veil waits for its PIN before it can connect, and
	// canLock that Lock Veil would do something.
	cold, canLock bool
	// update is the version put in place for the next start, or "".
	update string
}

const (
	trayOpen = iota + 1
	trayVPN
	trayQuit
	trayRestart
	trayLock
)

func (a *app) updateTray() {
	look := trayLook{set: true, vpn: a.vpn, cold: a.cold, canLock: a.lock != nil && !a.locked}
	if r := updateReady.Load(); r != nil {
		look.update = r.Version
	}
	for _, t := range a.shown {
		if !t.Completed {
			look.downloading++
		}
	}
	if look == a.tray {
		return
	}
	if look.update != "" && a.tray.update == "" {
		defer func() {
			_ = a.ga.TrayNotify("Veil "+look.update+" is ready", "It starts the next time Veil does, or now with Restart to update in the tray menu.")
		}()
	}
	a.tray = look

	tip := "Veil: off, nothing is sent"
	vpnItem := "Connect the VPN"
	switch a.vpn {
	case PhaseDone:
		tip, vpnItem = "Veil: protected", "Turn the VPN off"
	case PhaseWorking:
		tip, vpnItem = "Veil: connecting", "Turn the VPN off"
	case PhaseFailed:
		tip = "Veil: couldn't connect"
	}
	if look.cold {
		tip, vpnItem = "Veil: locked, nothing is sent", "Unlock Veil…"
	}
	if look.downloading > 0 {
		tip += fmt.Sprintf(" · %d downloading", look.downloading)
	}
	items := []gunim.TrayItem{
		{Title: "Open Veil", ID: trayOpen, Default: true},
		{Separator: true},
		{Title: vpnItem, ID: trayVPN},
		{Separator: true},
	}
	if look.canLock {
		items = append(items, gunim.TrayItem{Title: "Lock Veil", ID: trayLock})
	}
	if look.update != "" {
		items = append(items, gunim.TrayItem{Title: "Restart to update to " + look.update, ID: trayRestart})
	}
	items = append(items, gunim.TrayItem{Title: "Quit Veil", ID: trayQuit})
	_ = a.ga.SetTray(gunim.Tray{
		Icon:    shieldIcons(shieldColor(a.vpn)),
		Tooltip: tip,
		Items:   items,
		OnClick: func() { a.post(func(a *app) { a.show() }) },
		OnPick: func(id int) {
			a.post(func(a *app) {
				switch id {
				case trayOpen:
					a.show()
				case trayLock:
					a.lockNow()
				case trayVPN:
					if a.cold {
						a.show()
						return
					}
					if a.vpn == PhaseDone || a.vpn == PhaseWorking {
						a.disconnect()
					} else {
						a.connect()
					}
					a.updateTray()
					a.publish()
				case trayQuit:
					a.quit()
				case trayRestart:
					restartOnExit.Store(true)
					a.quit()
				}
			})
		},
		OnNotifyClick: func() { a.post(func(a *app) { a.show() }) },
		NotifyIcon:    shieldIcons(shieldColor(PhaseDone)),
		AppID:         "Veil.Veil",
		AppName:       "Veil",
	})
}

func (a *app) closeTray() { _ = a.ga.SetTray(gunim.Tray{}) }

func shieldColor(p Phase) color.NRGBA {
	switch p {
	case PhaseDone:
		return color.NRGBA{R: 0x2f, G: 0xb3, B: 0x6b, A: 0xff}
	case PhaseWorking:
		return color.NRGBA{R: 0xe0, G: 0xa1, B: 0x2b, A: 0xff}
	}
	return color.NRGBA{R: 0xe5, G: 0x48, B: 0x4d, A: 0xff}
}

// shieldIcons draws Veil's shield in c, at the sizes Windows picks from.
func shieldIcons(c color.NRGBA) []image.Image {
	var out []image.Image
	for _, size := range []int{16, 20, 24, 32, 48, 64} {
		out = append(out, shield(size, c))
	}
	return out
}

func shield(size int, c color.NRGBA) image.Image { return art.Shield(size, c) }
