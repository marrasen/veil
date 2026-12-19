package main

import (
	"fmt"
	"image"
	"image/color"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"

	"github.com/marrasen/veil/art"
)

// The window, and the tray icon that stays when it is closed.

func (a *app) openWindow() error {
	w, err := a.newWindow(0, gunim.WindowOptions{Size: geom.Sz(960, 760)})
	if err != nil {
		return err
	}
	registerSetup(w)
	registerLock(w)
	a.w, a.c = w, w.Client()
	a.at = a.c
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
		Icon:    markIcons(a.vpn),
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
		NotifyIcon:    markIcons(PhaseDone),
		AppID:         "Veil.Veil",
		AppName:       "Veil",
	})
}

func (a *app) closeTray() { _ = a.ga.SetTray(gunim.Tray{}) }

// markOf is the colour of Veil's mark as the VPN stands, and how far its
// veil is down.
func markOf(p Phase) (color.NRGBA, float32) {
	switch p {
	case PhaseDone:
		return art.Green, 1
	case PhaseWorking:
		return art.Amber, 0.5
	}
	return art.Red, 0
}

// markIcons draws Veil's mark at the sizes Windows picks from.
func markIcons(p Phase) []image.Image {
	c, cover := markOf(p)
	var out []image.Image
	for _, size := range []int{16, 20, 24, 32, 48, 64} {
		out = append(out, art.Mark(size, c, cover))
	}
	return out
}
