package main

import (
	"context"
	"errors"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/install"
)

// Help → About Veil and Check for updates. Both look for releases on
// GitHub through the VPN only (see tunnel.GuardHTTP), as the automatic
// check does.

type (
	ShowAboutVeil struct{}
	CheckUpdates  struct{}
)

func init() {
	gunim.RegisterType[ShowAboutVeil]("veil.about")
	gunim.RegisterType[CheckUpdates]("veil.checkupdates")
}

// quitForUpdate ends Veil once the release's copy has started, for the
// restart into it.
func (a *app) quitForUpdate() error {
	a.post(func(a *app) { a.quit() })
	return nil
}

// showAbout opens the About window: the version, what each release
// changed, and its own Check for Updates button.
func (a *app) showAbout() {
	o := install.About{Quit: a.quitForUpdate}
	if r := updateReady.Load(); r != nil {
		o.Ready = r.Version
	}
	if err := install.ShowAbout(a.ctx, a.ga, installApp(), o); err != nil {
		a.notice = "Couldn't open About Veil: " + err.Error()
	}
}

// checkUpdates looks for a newer release now. One found opens the
// update window, to update and restart; otherwise the notice says how
// the check went.
func (a *app) checkUpdates() {
	if !install.IsRelease(version) {
		a.notice = "This is a development build of Veil. It doesn't update itself."
		return
	}
	if r := updateReady.Load(); r != nil {
		a.showUpdate(install.Update{Release: *r, Ready: true})
		return
	}
	if a.vpn != PhaseDone {
		a.notice = "Turn the VPN on to check for updates: Veil looks for them only through it."
		return
	}
	a.notice = "Checking for updates…"
	ia := installApp()
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		r, newer, err := install.Check(ctx, ia)
		a.post(func(a *app) {
			switch {
			case errors.Is(err, context.Canceled):
				return
			case err != nil:
				a.notice = "Couldn't check for updates: " + err.Error()
			case newer:
				a.notice = ""
				a.showUpdate(install.Update{Release: r})
			default:
				a.notice = "Veil " + version + " is the newest version."
			}
			a.publish()
		})
	}()
}

func (a *app) showUpdate(u install.Update) {
	u.Quit = a.quitForUpdate
	if err := install.ShowUpdate(a.ctx, a.ga, installApp(), u); err != nil {
		a.notice = "Couldn't open the update: " + err.Error()
	}
}
