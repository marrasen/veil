package mullvad

import (
	"context"
	"encoding/base64"
	"errors"
	"math/rand/v2"
	"net/http"
	"net/netip"
	"sort"
	"strings"
)

// Relay is one WireGuard server.
type Relay struct {
	Hostname         string `json:"hostname"`
	Location         string `json:"location"` // as "se-got"
	Active           bool   `json:"active"`
	Owned            bool   `json:"owned"`
	Provider         string `json:"provider"`
	IPv4             string `json:"ipv4_addr_in"`
	PublicKey        string `json:"public_key"`
	Weight           int    `json:"weight"`
	IncludeInCountry bool   `json:"include_in_country"`
}

// Place is a city Mullvad has servers in.
type Place struct {
	Country string `json:"country"`
	City    string `json:"city"`
}

// Relays is the server list.
type Relays struct {
	Places map[string]Place `json:"locations"`
	Relays []Relay          `json:"relays"`
}

// FetchRelays downloads the server list. It needs no account.
func FetchRelays(ctx context.Context, c *http.Client) (Relays, error) {
	var raw struct {
		Locations map[string]Place `json:"locations"`
		WireGuard struct {
			Relays []Relay `json:"relays"`
		} `json:"wireguard"`
	}
	if err := call(ctx, c, http.MethodGet, "/app/v1/relays", "", nil, &raw); err != nil {
		return Relays{}, err
	}
	r := Relays{Places: raw.Locations}
	for _, rl := range raw.WireGuard.Relays {
		if _, err := netip.ParseAddr(rl.IPv4); err != nil {
			continue
		}
		if k, err := base64.StdEncoding.DecodeString(rl.PublicKey); err != nil || len(k) != 32 {
			continue
		}
		r.Relays = append(r.Relays, rl)
	}
	if len(r.Relays) == 0 {
		return r, errors.New("the server list was empty")
	}
	return r, nil
}

// A Location is where to connect: a country code as "se", a city as
// "se-got", or a server's host name as "se-got-wg-001".
type Location string

// Matches reports whether relay r is in location l.
func (r Relay) Matches(l Location) bool {
	s := string(l)
	switch strings.Count(s, "-") {
	case 0:
		return strings.HasPrefix(r.Location, s+"-") && r.IncludeInCountry
	case 1:
		return r.Location == s
	}
	return r.Hostname == s
}

// Pick chooses an active server in l, more often the ones Mullvad weighs
// higher, as the Mullvad app does.
func (rs Relays) Pick(l Location) (Relay, error) {
	var cands []Relay
	total := 0
	for _, r := range rs.Relays {
		if r.Active && r.Matches(l) {
			cands = append(cands, r)
			total += max(r.Weight, 1)
		}
	}
	if len(cands) == 0 {
		return Relay{}, errors.New("no server is up in " + rs.Name(l))
	}
	n := rand.IntN(total)
	for _, r := range cands {
		n -= max(r.Weight, 1)
		if n < 0 {
			return r, nil
		}
	}
	return cands[len(cands)-1], nil
}

// Find returns the server named host.
func (rs Relays) Find(host string) (Relay, bool) {
	for _, r := range rs.Relays {
		if r.Hostname == host {
			return r, true
		}
	}
	return Relay{}, false
}

// Name says l in words, as "Gothenburg, Sweden".
func (rs Relays) Name(l Location) string {
	s := string(l)
	switch strings.Count(s, "-") {
	case 0:
		for k, p := range rs.Places {
			if strings.HasPrefix(k, s+"-") {
				return p.Country
			}
		}
	case 1:
		if p, ok := rs.Places[s]; ok {
			return p.City + ", " + p.Country
		}
	default:
		if r, ok := rs.Find(s); ok {
			return r.Hostname + " in " + rs.Name(Location(r.Location))
		}
	}
	return s
}

// Choice is one line of the server picker: a country, or a city in it.
type Choice struct {
	Location Location
	Country  string
	City     string // "" for the whole country
	Servers  int
}

// Choices lists the countries, each followed by its cities, in
// alphabetical order, counting the servers that are up.
func (rs Relays) Choices() []Choice {
	type city struct {
		key  string
		name string
		n    int
	}
	type country struct {
		name   string
		n      int
		cities map[string]*city
	}
	countries := map[string]*country{}
	for _, r := range rs.Relays {
		if !r.Active {
			continue
		}
		code, _, ok := strings.Cut(r.Location, "-")
		p, ok2 := rs.Places[r.Location]
		if !ok || !ok2 {
			continue
		}
		c := countries[code]
		if c == nil {
			c = &country{name: p.Country, cities: map[string]*city{}}
			countries[code] = c
		}
		if r.IncludeInCountry {
			c.n++
		}
		ct := c.cities[r.Location]
		if ct == nil {
			ct = &city{key: r.Location, name: p.City}
			c.cities[r.Location] = ct
		}
		ct.n++
	}
	codes := make([]string, 0, len(countries))
	for code := range countries {
		codes = append(codes, code)
	}
	sort.Slice(codes, func(i, j int) bool { return countries[codes[i]].name < countries[codes[j]].name })
	var out []Choice
	for _, code := range codes {
		c := countries[code]
		out = append(out, Choice{Location: Location(code), Country: c.name, Servers: c.n})
		var cities []*city
		for _, ct := range c.cities {
			cities = append(cities, ct)
		}
		sort.Slice(cities, func(i, j int) bool { return cities[i].name < cities[j].name })
		if len(cities) > 1 {
			for _, ct := range cities {
				out = append(out, Choice{Location: Location(ct.key), Country: c.name, City: ct.name, Servers: ct.n})
			}
		}
	}
	return out
}
