package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/marrasen/veil/mullvad"
	"github.com/marrasen/veil/settings"
	"github.com/marrasen/veil/tunnel"
)

// Logging in with an account number. Nothing here reaches the API but
// through mullvad.Direct before the first connection: the tunnel needs
// the key this registers.

func (a *app) logIn(raw string) {
	acct, err := mullvad.CleanAccount(raw)
	if err != nil {
		a.setup.Login, a.setup.LoginSays = PhaseFailed, "That doesn't look right: "+err.Error()+"."
		return
	}
	a.setup.Login, a.setup.LoginSays, a.setup.FullDevices = PhaseWorking, "Logging in…", nil
	old := a.s.Device
	oldAccount := a.s.Account
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
		defer cancel()
		c := mullvad.Direct()
		token, err := mullvad.Login(ctx, c, acct)
		if err != nil {
			a.post(func(a *app) { a.loginFailed(err) })
			return
		}
		// Logging in again on this computer: its old device goes, so it
		// doesn't take a second place on the account.
		if old.ID != "" && oldAccount == acct {
			_ = mullvad.RemoveDevice(ctx, c, token, old.ID)
		}
		key, err := mullvad.NewKey()
		if err != nil {
			a.post(func(a *app) { a.loginFailed(err) })
			return
		}
		dev, err := mullvad.AddDevice(ctx, c, token, key)
		if mullvad.IsCode(err, "MAX_DEVICES_REACHED") {
			devs, lerr := mullvad.Devices(ctx, c, token)
			a.post(func(a *app) {
				if lerr != nil {
					a.loginFailed(lerr)
					return
				}
				a.token, a.key, a.account = token, key, acct
				a.setup.Login = PhaseFailed
				a.setup.LoginSays = "This account already has five devices, the most Mullvad allows. Remove one you no longer use to make room for this computer. It stops working with Mullvad at once."
				a.setup.FullDevices = nil
				for _, d := range devs {
					a.setup.FullDevices = append(a.setup.FullDevices, DeviceRow{ID: d.ID, Name: d.Name, Created: d.Created.Format("2 Jan 2006")})
				}
				a.publish()
			})
			return
		}
		if err != nil {
			a.post(func(a *app) { a.loginFailed(err) })
			return
		}
		rs, rerr := mullvad.FetchRelays(ctx, c)
		a.post(func(a *app) {
			if rerr == nil {
				a.relays = rs
				saveRelays(a.stateDir, rs)
			}
			a.loggedIn(acct, key, dev)
		})
	}()
}

func (a *app) loginFailed(err error) {
	a.setup.Login, a.setup.LoginSays = PhaseFailed, "Couldn't log in: "+err.Error()+"."
	if a.restored != "" {
		a.setup.LoginSays += " Press Log in to try the backup's account again."
	}
	a.publish()
}

// removeDevice takes a device off a full account, and registers this
// computer in its place.
func (a *app) removeDevice(id string) {
	if a.token == "" {
		return
	}
	a.setup.Login, a.setup.LoginSays = PhaseWorking, "Removing the device…"
	token, key, acct := a.token, a.key, a.account
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 45*time.Second)
		defer cancel()
		c := mullvad.Direct()
		if err := mullvad.RemoveDevice(ctx, c, token, id); err != nil {
			a.post(func(a *app) { a.loginFailed(err) })
			return
		}
		dev, err := mullvad.AddDevice(ctx, c, token, key)
		if err != nil {
			a.post(func(a *app) { a.loginFailed(err) })
			return
		}
		rs, rerr := mullvad.FetchRelays(ctx, c)
		a.post(func(a *app) {
			if rerr == nil {
				a.relays = rs
				saveRelays(a.stateDir, rs)
			}
			a.loggedIn(acct, key, dev)
		})
	}()
}

func (a *app) loggedIn(acct string, key mullvad.Key, dev mullvad.Device) {
	a.token, a.restored, a.setup.Notice = "", "", ""
	a.s.Account = acct
	a.s.PrivateKey = base64.StdEncoding.EncodeToString(key.Private[:])
	a.s.Device = settings.Device{ID: dev.ID, Name: dev.Name, IPv4: dev.IPv4}
	a.s.WireGuard = ""
	a.s.Relay = ""
	a.setup.Login, a.setup.LoggedIn, a.setup.DeviceName = PhaseDone, true, dev.Name
	a.setup.FullDevices = nil
	a.setup.LoginSays = "Logged in. This computer is “" + dev.Name + "” in your account."
	a.setup.HaveConfig = false
	a.setup.Phase, a.setup.Detail = PhaseIdle, ""
	a.save()
	a.publish()
}

// The server list.

func relaysPath(stateDir string) string { return filepath.Join(stateDir, "relays.json") }

func loadRelays(stateDir string) mullvad.Relays {
	var rs mullvad.Relays
	if b, err := os.ReadFile(relaysPath(stateDir)); err == nil {
		_ = json.Unmarshal(b, &rs)
	}
	return rs
}

func saveRelays(stateDir string, rs mullvad.Relays) {
	if b, err := json.Marshal(rs); err == nil {
		_ = os.MkdirAll(stateDir, 0o700)
		_ = os.WriteFile(relaysPath(stateDir), b, 0o600)
	}
}

func fetchRelaysDirect(ctx context.Context) (mullvad.Relays, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return mullvad.FetchRelays(ctx, mullvad.Direct())
}

// refreshRelaysIfOld fetches the server list again, through the tunnel,
// once a day.
func (a *app) refreshRelaysIfOld(t *tunnel.Tunnel) {
	if fi, err := os.Stat(relaysPath(a.stateDir)); err == nil && time.Since(fi.ModTime()) < 24*time.Hour && len(a.relays.Relays) > 0 {
		return
	}
	a.fetchRelaysVia(t.HTTPClient(30 * time.Second))
}

// fetchRelays fetches the server list for the picker: through the tunnel
// when it is up.
func (a *app) fetchRelays() {
	if a.tun != nil {
		a.fetchRelaysVia(a.tun.HTTPClient(30 * time.Second))
	} else {
		a.fetchRelaysVia(mullvad.Direct())
	}
}

func (a *app) fetchRelaysVia(c *http.Client) {
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
		defer cancel()
		rs, err := mullvad.FetchRelays(ctx, c)
		a.post(func(a *app) {
			if err != nil {
				if len(a.relays.Relays) == 0 {
					a.notice = "Couldn't fetch Mullvad's server list: " + err.Error()
				}
				return
			}
			a.relays = rs
			saveRelays(a.stateDir, rs)
			a.publish()
		})
	}()
}

// The location picker.

func (a *app) serversState() ServersState {
	cur := a.s.Location
	fileMode := a.s.WireGuard != "" && !a.s.LoggedIn()
	if cur == "" && !fileMode {
		cur = "se"
	}
	return ServersState{
		Choices: serverRows(a.relays, a.serverFilter, fileMode),
		Current: cur,
		Loading: len(a.relays.Relays) == 0,
	}
}

func (a *app) pickLocation(l string) {
	changed := l != a.s.Location
	a.s.Location, a.s.Relay = l, ""
	a.save()
	a.closeTab(tabServers)
	a.publish()
	if changed && (a.vpn == PhaseDone || a.vpn == PhaseWorking || a.vpn == PhaseFailed) {
		a.connect()
	}
}
