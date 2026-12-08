package tunnel

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
)

// A file in the shape mullvad.net generates. The keys are made up.
const sample = `# Device: Clever Fox
# Generated: 2026-12-08

[Interface]
PrivateKey = YNqHbfBQKaGvzefSSuufuNKlEDpcYIUi4eOmyOGLvGE=
Address = 10.66.12.34/32,fc00:bbbb:bbbb:bb01::3:c21/128
DNS = 10.64.0.1

[Peer]
PublicKey = Qn1QaXYTJJSmJSMw18CGdnFiVM0/Gj/15OdkxbXCSG0=
AllowedIPs = 0.0.0.0/0,::0/0
Endpoint = 185.213.154.68:51820
`

func TestParseMullvad(t *testing.T) {
	c, err := ParseConfig(sample)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.IPv4().String(); got != "10.66.12.34" {
		t.Errorf("IPv4 = %s", got)
	}
	if got := c.Endpoint.String(); got != "185.213.154.68:51820" {
		t.Errorf("Endpoint = %s", got)
	}
	if len(c.DNS) != 1 || c.DNS[0] != MullvadDNS {
		t.Errorf("DNS = %v", c.DNS)
	}
	if c.Name != "Device: Clever Fox" {
		t.Errorf("Name = %q", c.Name)
	}
	u := c.uapi()
	for _, want := range []string{"allowed_ip=0.0.0.0/0", "endpoint=185.213.154.68:51820", "private_key="} {
		if !strings.Contains(u, want) {
			t.Errorf("uapi lacks %q", want)
		}
	}
}

func TestParseRefusesHostname(t *testing.T) {
	bad := strings.Replace(sample, "185.213.154.68:51820", "se-got-wg-001.relays.mullvad.net:51820", 1)
	if _, err := ParseConfig(bad); err == nil {
		t.Fatal("a host name endpoint would be looked up outside the tunnel, and must be refused")
	}
}

func TestParseRefusesJunk(t *testing.T) {
	for _, s := range []string{"", "hello", "[Interface]\nPrivateKey = abc\n"} {
		if _, err := ParseConfig(s); err == nil {
			t.Errorf("ParseConfig(%q) took it", s)
		}
	}
}

// With no tunnel up, no name can be looked up at all: the computer's own
// DNS server is never asked.
func TestGuardDNSWithoutTunnel(t *testing.T) {
	GuardDNS()
	_, err := net.DefaultResolver.LookupHost(context.Background(), "example.com")
	if err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("lookup without a tunnel: %v; want it refused", err)
	}
	if _, err := net.Dial("tcp", "example.com:80"); err == nil {
		t.Fatal("dialled a host name with no tunnel up")
	}
}

func TestGuardHTTPWithoutTunnel(t *testing.T) {
	GuardHTTP()
	// An address, not a name: the request must fail at the dial, not the lookup.
	_, err := http.Get("https://1.1.1.1/")
	if err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("request without a tunnel: %v; want it refused", err)
	}
}
