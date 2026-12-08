package mullvad

import (
	"context"
	"os"
	"testing"
	"time"
)

var sample = Relays{
	Places: map[string]Place{
		"se-got": {Country: "Sweden", City: "Gothenburg"},
		"se-sto": {Country: "Sweden", City: "Stockholm"},
		"de-ber": {Country: "Germany", City: "Berlin"},
	},
	Relays: []Relay{
		{Hostname: "se-got-wg-001", Location: "se-got", Active: true, IncludeInCountry: true, Weight: 100},
		{Hostname: "se-got-wg-002", Location: "se-got", Active: false, IncludeInCountry: true, Weight: 100},
		{Hostname: "se-sto-wg-001", Location: "se-sto", Active: true, IncludeInCountry: false, Weight: 100},
		{Hostname: "de-ber-wg-001", Location: "de-ber", Active: true, IncludeInCountry: true, Weight: 100},
	},
}

func TestPick(t *testing.T) {
	for range 50 {
		r, err := sample.Pick("se")
		if err != nil {
			t.Fatal(err)
		}
		// Only the active one Mullvad counts in the country.
		if r.Hostname != "se-got-wg-001" {
			t.Fatalf("Pick(se) = %s", r.Hostname)
		}
	}
	if r, _ := sample.Pick("se-sto"); r.Hostname != "se-sto-wg-001" {
		t.Errorf("Pick(se-sto) = %s", r.Hostname)
	}
	if r, _ := sample.Pick("de-ber-wg-001"); r.Hostname != "de-ber-wg-001" {
		t.Errorf("Pick(host) = %s", r.Hostname)
	}
	if _, err := sample.Pick("se-got-wg-002"); err == nil {
		t.Error("picked a server that is down")
	}
}

func TestChoices(t *testing.T) {
	got := sample.Choices()
	want := []string{"de", "se", "se-got", "se-sto"}
	if len(got) != len(want) {
		t.Fatalf("Choices = %+v", got)
	}
	for i, c := range got {
		if string(c.Location) != want[i] {
			t.Errorf("choice %d = %s, want %s", i, c.Location, want[i])
		}
	}
	if sample.Name("se-got") != "Gothenburg, Sweden" || sample.Name("de") != "Germany" {
		t.Errorf("names: %q %q", sample.Name("se-got"), sample.Name("de"))
	}
}

func TestCleanAccount(t *testing.T) {
	if a, err := CleanAccount("1234 5678 9012 3456"); err != nil || a != "1234567890123456" {
		t.Errorf("CleanAccount = %q, %v", a, err)
	}
	for _, bad := range []string{"123", "1234 5678 9012 345x", ""} {
		if _, err := CleanAccount(bad); err == nil {
			t.Errorf("CleanAccount(%q) took it", bad)
		}
	}
}

func TestNewKey(t *testing.T) {
	k, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	if k.Private == ([32]byte{}) || k.Public == ([32]byte{}) || len(k.PublicBase64()) != 44 {
		t.Fatalf("key = %+v", k)
	}
}

// The live list, over the computer's own connection. Set VEIL_LIVE=1.
func TestFetchRelaysLive(t *testing.T) {
	if os.Getenv("VEIL_LIVE") == "" {
		t.Skip("set VEIL_LIVE=1 to fetch the live server list")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rs, err := FetchRelays(ctx, Direct())
	if err != nil {
		t.Fatal(err)
	}
	ch := rs.Choices()
	t.Logf("%d servers, %d choices; first %+v", len(rs.Relays), len(ch), ch[0])
	r, err := rs.Pick("se")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("picked %s %s in %s", r.Hostname, r.IPv4, rs.Name(Location(r.Location)))
}
