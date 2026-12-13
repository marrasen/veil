// Package tunnel runs a WireGuard tunnel to Mullvad inside the process.
//
// The tunnel is a user-space network stack (gVisor's netstack, through
// wireguard-go). Nothing is installed on Windows: no adapter, no driver,
// no route. Code that wants the internet asks the Tunnel for a socket, and
// a Tunnel socket has no route except through WireGuard. When the tunnel
// is down those sockets simply fail. That is the kill switch: there is no
// other path to fall back to.
//
// The only socket the process opens on the real network is WireGuard's
// own UDP socket to the Mullvad server, which carries encrypted packets.
package tunnel

import (
	"bufio"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strings"
)

// Config is what a WireGuard configuration file from Mullvad holds.
type Config struct {
	// PrivateKey is this device's key, and PeerPublicKey the server's.
	PrivateKey    [32]byte
	PeerPublicKey [32]byte
	// Addresses are this device's addresses inside the tunnel.
	Addresses []netip.Addr
	// DNS are the servers to ask inside the tunnel.
	DNS []netip.Addr
	// Endpoint is the Mullvad server, as an IP address and a port. A
	// hostname is refused: looking it up would ask the computer's own DNS
	// server, outside the tunnel.
	Endpoint netip.AddrPort
	// Name is a label for the server, from the file name or the comment
	// Mullvad puts at the top, such as "se-got-wg-001". It may be empty.
	Name string
	// CheckURL, when set, is asked in place of am.i.mullvad.net. Only
	// the fake VPN of package fakevpn sets it; a file never does.
	CheckURL string
}

// MullvadDNS is the DNS server Mullvad runs inside every tunnel.
var MullvadDNS = netip.MustParseAddr("10.64.0.1")

// ParseConfig reads a WireGuard configuration file, such as the ones
// mullvad.net generates under "WireGuard configuration".
func ParseConfig(text string) (Config, error) {
	var c Config
	section := ""
	var havePriv, havePub, haveEndpoint bool
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "#") {
			// Mullvad's files begin with a comment naming the server.
			if c.Name == "" {
				c.Name = strings.TrimSpace(strings.TrimPrefix(line, "#"))
			}
			continue
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.Trim(line, "[] "))
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return c, fmt.Errorf("line %q is not key = value", line)
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		switch section + "." + key {
		case "interface.privatekey":
			k, err := parseKey(value)
			if err != nil {
				return c, fmt.Errorf("PrivateKey: %w", err)
			}
			c.PrivateKey, havePriv = k, true
		case "interface.address":
			for _, part := range splitList(value) {
				p, err := netip.ParsePrefix(part)
				if err != nil {
					a, err2 := netip.ParseAddr(part)
					if err2 != nil {
						return c, fmt.Errorf("Address %q: %w", part, err)
					}
					p = netip.PrefixFrom(a, a.BitLen())
				}
				c.Addresses = append(c.Addresses, p.Addr())
			}
		case "interface.dns":
			for _, part := range splitList(value) {
				a, err := netip.ParseAddr(part)
				if err != nil || !a.Is4() {
					// DNS may also name search domains, and the tunnel
					// carries IPv4 only.
					continue
				}
				c.DNS = append(c.DNS, a)
			}
		case "peer.publickey":
			k, err := parseKey(value)
			if err != nil {
				return c, fmt.Errorf("PublicKey: %w", err)
			}
			c.PeerPublicKey, havePub = k, true
		case "peer.endpoint":
			ap, err := netip.ParseAddrPort(value)
			if err != nil {
				return c, fmt.Errorf("Endpoint %q must be an IP address and a port, such as 185.213.154.68:51820: %w", value, err)
			}
			c.Endpoint, haveEndpoint = ap, true
		}
	}
	if err := sc.Err(); err != nil {
		return c, err
	}
	switch {
	case !havePriv:
		return c, errors.New("the file has no PrivateKey; is it a WireGuard configuration file?")
	case !havePub:
		return c, errors.New("the file has no [Peer] PublicKey")
	case !haveEndpoint:
		return c, errors.New("the file has no [Peer] Endpoint")
	case c.IPv4() == (netip.Addr{}):
		return c, errors.New("the file has no IPv4 Address under [Interface]")
	}
	if len(c.DNS) == 0 {
		c.DNS = []netip.Addr{MullvadDNS}
	}
	return c, nil
}

// IPv4 is the tunnel's IPv4 address, or the zero Addr if it has none.
func (c Config) IPv4() netip.Addr {
	for _, a := range c.Addresses {
		if a.Is4() {
			return a
		}
	}
	return netip.Addr{}
}

// uapi is the configuration in wireguard-go's IPC format. Every address
// goes through the tunnel, so the tunnel is the only route there is.
func (c Config) uapi() string {
	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\n", hex.EncodeToString(c.PrivateKey[:]))
	fmt.Fprintf(&b, "public_key=%s\n", hex.EncodeToString(c.PeerPublicKey[:]))
	fmt.Fprintf(&b, "endpoint=%s\n", c.Endpoint)
	b.WriteString("allowed_ip=0.0.0.0/0\n")
	b.WriteString("allowed_ip=::/0\n")
	b.WriteString("persistent_keepalive_interval=25\n")
	return b.String()
}

func parseKey(s string) (k [32]byte, err error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return k, err
	}
	if len(b) != 32 {
		return k, fmt.Errorf("key is %d bytes, want 32", len(b))
	}
	copy(k[:], b)
	return k, nil
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
