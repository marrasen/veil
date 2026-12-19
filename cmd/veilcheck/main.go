// Command veilcheck proves that Veil's torrent engine reaches the network
// only through the tunnel.
//
// It brings the tunnel up from a WireGuard file, checks the exit address
// with Mullvad, downloads a well-known legal torrent for a while, and
// then lists every socket the process holds on the real network, as
// Windows reports them. The only ones allowed are WireGuard's own UDP
// sockets: any TCP socket, or any other UDP socket, is a leak.
//
//	go run ./cmd/veilcheck -config mullvad.conf -for 60s
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/proxy"
	"github.com/marrasen/veil/tunnel"
)

// Big Buck Bunny, from the Blender Foundation: free to share, and
// seeded widely.
const testMagnet = "magnet:?xt=urn:btih:dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c&dn=Big+Buck+Bunny" +
	"&tr=udp%3A%2F%2Fexplodie.org%3A6969&tr=udp%3A%2F%2Ftracker.coppersurfer.tk%3A6969" +
	"&tr=udp%3A%2F%2Ftracker.empire-js.us%3A1337&tr=udp%3A%2F%2Ftracker.leechers-paradise.org%3A6969" +
	"&tr=udp%3A%2F%2Ftracker.opentrackr.org%3A1337%2Fannounce&tr=https%3A%2F%2Ftracker.gbitt.info%3A443%2Fannounce"

func main() {
	tunnel.GuardDNS()
	configPath := flag.String("config", "", "a Mullvad WireGuard configuration file")
	runFor := flag.Duration("for", 60*time.Second, "how long to download")
	flag.Parse()
	if err := run(*configPath, *runFor); err != nil {
		log.Fatal(err)
	}
}

func run(configPath string, runFor time.Duration) error {
	text, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	cfg, err := tunnel.ParseConfig(string(text))
	if err != nil {
		return err
	}
	fmt.Printf("server %s (%s)\n", cfg.Name, cfg.Endpoint)

	t, err := tunnel.Start(cfg)
	if err != nil {
		return err
	}
	defer t.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	exit, err := t.Check(ctx)
	cancel()
	if err != nil {
		return fmt.Errorf("exit check: %w", err)
	}
	fmt.Printf("exit: %s in %s, %s (Mullvad: %v, %s)\n", exit.IP, exit.City, exit.Country, exit.Mullvad, exit.Hostname)

	dir, err := os.MkdirTemp("", "veilcheck")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	e, err := engine.New(t, dir+"/state", engine.NewKey(), "", 41234)
	if err != nil {
		return err
	}
	defer e.Close()
	if err := e.AddMagnet(testMagnet, engine.Target{Dir: dir + "/data"}); err != nil {
		return err
	}

	if err := checkProxy(t); err != nil {
		return fmt.Errorf("browser proxy: %w", err)
	}

	end := time.Now().Add(runFor)
	for time.Now().Before(end) {
		time.Sleep(5 * time.Second)
		for _, s := range e.Snapshot() {
			fmt.Printf("  %-30.30s info=%-5v %6.2f%%  down %8.0f kB/s  peers %d\n",
				s.Name, s.HaveInfo, s.Progress()*100, s.DownRate/1024, s.Peers)
		}
	}
	return audit()
}

// checkProxy does what a browser set to use Veil's proxy does: asks
// am.i.mullvad.net, by name, through SOCKS5 with remote DNS.
func checkProxy(t *tunnel.Tunnel) error {
	s, err := proxy.Listen(0, func(ctx context.Context, network, address string) (net.Conn, error) {
		return t.DialContext(ctx, network, address)
	})
	if err != nil {
		return err
	}
	defer s.Close()
	pu, _ := url.Parse("socks5h://" + s.Addr())
	client := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(pu)}}
	resp, err := client.Get("https://am.i.mullvad.net/json")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var e tunnel.Exit
	if err := json.Unmarshal(body, &e); err != nil {
		return err
	}
	fmt.Printf("browser proxy %s: exit %s (Mullvad: %v, %s)\n", s.Addr(), e.IP, e.Mullvad, e.Hostname)
	if !e.Mullvad {
		return fmt.Errorf("traffic left from %s, not Mullvad", e.IP)
	}
	return nil
}

// audit lists the process's own sockets on the real network.
func audit() error {
	out, err := exec.Command("netstat", "-ano").Output()
	if err != nil {
		return err
	}
	pid := strconv.Itoa(os.Getpid())
	var tcp, udp []string
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[len(f)-1] != pid {
			continue
		}
		switch f[0] {
		case "TCP":
			// The browser proxy's own loopback sockets never leave the
			// computer.
			if strings.HasPrefix(f[1], "127.0.0.1:") && (f[2] == "0.0.0.0:0" || strings.HasPrefix(f[2], "127.0.0.1:")) {
				continue
			}
			tcp = append(tcp, strings.Join(f, " "))
		case "UDP":
			udp = append(udp, strings.Join(f, " "))
		}
	}
	fmt.Println("\nsockets this process holds on the real network:")
	for _, s := range append(tcp, udp...) {
		fmt.Println("  " + s)
	}
	// wireguard-go's bind opens one IPv4 and one IPv6 UDP socket, on the
	// same port.
	if len(tcp) > 0 || len(udp) > 2 {
		return fmt.Errorf("LEAK: %d TCP and %d UDP sockets; only WireGuard's UDP sockets should be here", len(tcp), len(udp))
	}
	fmt.Println("PASS: only WireGuard's own UDP sockets; everything else went through the tunnel")
	return nil
}
