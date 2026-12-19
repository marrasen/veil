// Command veil is a torrent app that can reach the internet only through
// Mullvad VPN.
//
// It carries its own WireGuard connection, in a network stack inside the
// process, and gives the torrent engine no other network. If the VPN
// drops, downloads stop; there is nothing to leak through. See the
// tunnel and engine packages for how.
//
//	CGO_ENABLED=0 go build -ldflags -H=windowsgui -o Veil.exe .
package main

import (
	"context"
	"errors"
	"flag"
	"image/png"
	"log"
	"os"
	"os/signal"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/driver"
	"github.com/marrasen/gunim/install"

	"github.com/marrasen/veil/tunnel"
)

func main() {
	// Before anything else can look a name up: every lookup goes through
	// the VPN, or nowhere.
	tunnel.GuardDNS()
	tunnel.GuardHTTP()

	// Started from a download, Veil installs itself and ends here;
	// installed, it looks for updates while it runs.
	ia := installApp()
	install.Run(ia)

	shot := flag.String("shot", "", "write the window to this PNG file after -after, and quit")
	after := flag.Duration("after", 1500*time.Millisecond, "how long -shot waits")
	flag.IntVar(&devStep, "step", -1, "open the setup wizard on this step, for screenshots")
	flag.StringVar(&devView, "view", "", `open on this page ("browser", "servers", "search", "sites", "notes", or "details" of the first download), for screenshots`)
	flag.BoolVar(&fakeAddFlag, "fakeadd", false, "with -fakevpn, add the fake VPN's sample download at once")
	flag.BoolVar(&fakeVPNFlag, "fakevpn", false, "connect to a fake VPN inside the process instead of Mullvad, for testing")
	flag.BoolVar(&startInTray, "tray", false, "start in the tray, with no window, as when started with the computer")
	flag.Bool(quitArg[1:], false, "ask a running Veil to quit")
	flag.Bool(pingArg[1:], false, "ask whether Veil runs")
	flag.Parse()
	err := run(*shot, *after)
	if restartOnExit.Load() {
		if rerr := install.Restart(ia); rerr != nil {
			log.Print(rerr)
		}
	}
	if err != nil {
		log.Fatal(err)
	}
}

func run(shot string, after time.Duration) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	err := gunim.Main(ctx, func(a *gunim.App) error {
		var takeShot func(gunim.Client)
		if shot != "" {
			takeShot = func(c gunim.Client) {
				go func() {
					select {
					case <-time.After(after):
					case <-ctx.Done():
						return
					}
					if err := writeShot(ctx, c, shot); err != nil {
						log.Print(err)
					}
					stop()
				}()
			}
		}
		return serve(ctx, a, takeShot)
	})
	if errors.Is(err, driver.ErrNoDriver) {
		log.Print("gunim has no driver for this operating system yet")
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

func writeShot(ctx context.Context, c gunim.Client, path string) error {
	img, err := c.Shot(ctx)
	if err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
