package search

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/anacrolix/torrent/metainfo"
)

// Limits on what one site can send.
const (
	maxReply = 8 << 20
	maxRows  = 500
	maxName  = 300
	// MaxHits is the most torrents Merge keeps.
	MaxHits = 120
)

// Timeout is how long a site has to answer.
const Timeout = 20 * time.Second

// userAgent is what Mullvad Browser and Firefox send, so a site can't tell
// Veil's users apart from others by it, and doesn't turn them away.
const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0"

// Hit is a torrent a site lists.
type Hit struct {
	// Hash is lower-case hex, and Magnet a link that names the same.
	Hash, Name, Magnet string
	Size               int64
	Seeders, Leechers  int
	// Sites are the names of the sites that list it.
	Sites []string
}

// Client makes c, the VPN's, fit to ask sites: it follows a site to another
// address only where a source could point too. It keeps no cookies.
func Client(c *http.Client) *http.Client {
	out := *c
	out.Jar = nil
	out.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 4 || !schemeOK(r.URL) {
			return errors.New("it sent Veil to an address Veil doesn't follow")
		}
		return nil
	}
	return &out
}

// Ask asks s for words. The error is in plain words, to show beside the
// site's name.
func Ask(ctx context.Context, c *http.Client, s Source, words string) ([]Hit, error) {
	if err := s.Check(); err != nil {
		return nil, errors.New("its address isn't one Veil can use")
	}
	b, err := s.fetch(ctx, c, words)
	if err != nil {
		return nil, err
	}
	return s.read(b)
}

// fetch is what s answers for words. The caller has checked s's address.
func (s Source) fetch(ctx context.Context, c *http.Client, words string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.address(words), nil)
	if err != nil {
		return nil, errors.New("its address isn't one Veil can use")
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json, */*;q=0.5")
	resp, err := c.Do(req)
	if err != nil {
		return nil, plainly(err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, errors.New("it wants fewer searches; try again in a few minutes")
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized:
		return nil, errors.New("it refused; another VPN location may help")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("it answered with an error (%d)", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		return nil, plainly(err)
	}
	if len(b) > maxReply {
		return nil, errors.New("its answer was too long")
	}
	return b, nil
}

// plainly says in a few words why a request failed. The error itself holds
// the address, search words and all.
func plainly(err error) error {
	var dns *net.DNSError
	var timeout net.Error
	var ue *url.Error
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.As(err, &dns) && dns.IsNotFound:
		return errors.New("its address doesn't exist (any more)")
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout():
		return errors.New("it didn't answer in time")
	case errors.As(err, &ue):
		err = ue.Err
	}
	return fmt.Errorf("couldn't reach it (%w)", err)
}

var errNotList = errors.New("its answer wasn't what its entry says; it may have changed")

// read reads the torrents out of a site's answer. Rows that make no sense
// are left out.
func (s Source) read(b []byte) ([]Hit, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil, errNotList
	}
	list := at(v, s.Results)
	rows, ok := list.([]any)
	if !ok {
		// Some sites answer null, or leave the list out, when they found
		// nothing.
		if m, isMap := v.(map[string]any); isMap && list == nil && has(m, s.Results) {
			return nil, nil
		}
		return nil, errNotList
	}
	var out []Hit
	for _, row := range rows {
		if len(out) == maxRows {
			break
		}
		if h, ok := s.hit(row); ok {
			out = append(out, h)
		}
	}
	if len(out) == 0 && len(rows) > 1 {
		return nil, errNotList
	}
	return out, nil
}

// has says m holds path, be it null.
func has(m map[string]any, path string) bool {
	i := strings.LastIndexByte(path, '.')
	if i >= 0 {
		inner, ok := at(m, path[:i]).(map[string]any)
		if !ok {
			return false
		}
		m, path = inner, path[i+1:]
	}
	_, ok := m[path]
	return ok
}

func (s Source) hit(row any) (Hit, bool) {
	f := s.Fields
	h := Hit{Name: cleanName(textOf(at(row, f.Name))), Sites: []string{s.Name}}
	// Of a link only the hash and the trackers are taken over: it can also
	// name web addresses to fetch from.
	var link metainfo.Magnet
	if f.Magnet != "" {
		link, _ = metainfo.ParseMagnetUri(strings.TrimSpace(textOf(at(row, f.Magnet))))
	}
	hash := link.InfoHash
	if f.Hash != "" {
		text := strings.TrimSpace(textOf(at(row, f.Hash)))
		if len(text) != 40 || hash.FromHexString(text) != nil {
			return h, false
		}
	}
	if h.Name == "" || hash.IsZero() {
		return h, false
	}
	h.Hash = hash.HexString()
	h.Seeders = int(min(number(at(row, f.Seeders)), math.MaxInt32))
	if f.Leechers != "" {
		h.Leechers = int(min(number(at(row, f.Leechers)), math.MaxInt32))
	}
	if f.Size != "" {
		h.Size = number(at(row, f.Size))
	}
	h.Magnet = magnet(hash, h.Name, nil)
	if link.InfoHash == hash {
		h.Magnet = magnet(hash, h.Name, link.Trackers)
	}
	return h, true
}

func magnet(hash metainfo.Hash, name string, trackers []string) string {
	if len(trackers) > 30 {
		trackers = trackers[:30]
	}
	m := metainfo.Magnet{InfoHash: hash, DisplayName: name, Trackers: trackers}
	return m.String()
}

// number reads a whole number, as a number or as text. What isn't one, or
// is below nought, is 0.
func number(v any) int64 {
	s := strings.TrimSpace(textOf(v))
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || !(f > 0 && f < 1<<62) {
			return 0
		}
		n = int64(f)
	}
	return max(n, 0)
}

// cleanName is a torrent's name on one line, without characters that don't
// show.
func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t' || r == '\r':
			return ' '
		case hidden(r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxName {
		s = string(r[:maxName])
	}
	return s
}

// Merge makes one list of what the sites answered, the most seeders first.
// A torrent several list shows once: the one with the most seeders gives the
// name and the figures.
func Merge(lists ...[]Hit) []Hit { return MergePreferring(nil, lists...) }

// MergePreferring is Merge, but the torrents whose names prefer takes to
// come before all others, so that those don't fill the list.
func MergePreferring(prefer func(name string) bool, lists ...[]Hit) []Hit {
	var out []Hit
	where := map[string]int{}
	for _, l := range lists {
		for _, h := range l {
			i, ok := where[h.Hash]
			if !ok {
				where[h.Hash] = len(out)
				h.Sites = slices.Clone(h.Sites)
				out = append(out, h)
				continue
			}
			o := &out[i]
			if h.Seeders > o.Seeders {
				o.Name, o.Seeders, o.Leechers = h.Name, h.Seeders, h.Leechers
			}
			if o.Size == 0 {
				o.Size = h.Size
			}
			// The longer link has the trackers.
			if len(h.Magnet) > len(o.Magnet) {
				o.Magnet = h.Magnet
			}
			for _, s := range h.Sites {
				if !slices.Contains(o.Sites, s) {
					o.Sites = append(o.Sites, s)
				}
			}
		}
	}
	last := map[string]int{}
	if prefer != nil && len(out) > MaxHits {
		for _, h := range out {
			if !prefer(h.Name) {
				last[h.Hash] = 1
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Hit) int {
		return cmp.Or(cmp.Compare(last[a.Hash], last[b.Hash]), cmp.Compare(b.Seeders, a.Seeders), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Hash, b.Hash))
	})
	return out[:min(len(out), MaxHits)]
}
