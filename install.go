package main

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/marrasen/gunim/install"
	"github.com/marrasen/gunim/single"

	"github.com/marrasen/veil/art"
	"github.com/marrasen/veil/links"
	"github.com/marrasen/veil/settings"
)

// version is set as a release is built, with
// -ldflags "-X main.version=v1.2.0". "dev" runs as it is, with no
// installer and no updates.
var version = "dev"

// updateKey is the public half of the key releases are signed with. An
// installed Veil runs an update only when its checksums carry a
// signature this key checks.
const updateKey = "zkRFXEudz4dqPRbDfCyDgn7Tuo2GZlT7ZcLwZplbcfA="

// updateReady holds a release put in place for the next start, for the
// tray to offer a restart into.
var updateReady atomic.Pointer[install.Release]

// restartOnExit starts the release put in place once Veil has ended.
var restartOnExit atomic.Bool

// installApp describes Veil to gunim's installer. Started from a
// download, Veil installs itself for the user; installed, it looks for
// newer releases on GitHub, through the VPN only (see tunnel.GuardHTTP),
// so it finds them while the VPN is on.
func installApp() install.App {
	return install.App{
		Name:        "Veil",
		ID:          "veil",
		Exe:         "Veil",
		Version:     version,
		Publisher:   "Marcus Johansson",
		Description: "Private downloads through Mullvad VPN",
		URL:         "https://github.com/marrasen/veil",
		Icon:        art.Mark(256, art.Green, 1),
		Autostart: &install.Autostart{
			Args:  []string{"-tray"},
			Label: "Start Veil in the tray when I sign in",
		},
		Updates:   install.GitHub{Repo: "marrasen/veil"},
		UpdateKey: updateKey,
		Updated:   func(r install.Release) { updateReady.Store(&r) },
		Data:      dataDirs(),
		Quit:      quitRunning,
		Uninstalling: func(_ context.Context, in install.Installation) error {
			// The magnet and .torrent links Veil set up, when they are
			// still Veil's.
			_ = links.Unregister(in.Exe)
			return nil
		},
	}
}

func dataDirs() []string {
	if d, err := settings.Dir(); err == nil {
		return []string{d}
	}
	return nil
}

// quitRunning asks a running Veil to end, as before an update or an
// uninstall, and waits until it has.
func quitRunning(ctx context.Context) error {
	dir, err := settings.Dir()
	if err != nil {
		return err
	}
	took, err := single.Hand(dir, single.Handover{Args: []string{os.Args[0], quitArg}})
	if err != nil || !took {
		return err
	}
	// The running copy lets go of its lock as it ends.
	for {
		ok, _ := single.Hand(dir, single.Handover{Args: []string{os.Args[0], pingArg}})
		if !ok {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// The arguments one Veil hands another: to quit, and to ask only whether
// one runs.
const (
	quitArg = "-quit-running"
	pingArg = "-ping"
)

// freshIcons has Windows show this version's icon, on the first start of
// each version. The file it keeps in dir holds the version only.
func freshIcons(dir, version string, refresh func(exe string)) {
	if !install.IsRelease(version) {
		return
	}
	path := filepath.Join(dir, "icon-version")
	if b, err := os.ReadFile(path); err == nil && string(b) == version {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	refresh(exe)
	if os.MkdirAll(dir, 0o700) == nil {
		_ = settings.WriteFile(path, []byte(version))
	}
}
