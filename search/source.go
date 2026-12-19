// Package search asks torrent search sites for what the user is looking
// for. Veil comes with no sites: a Source describes one, as data, and the
// user imports it from a file. Every request goes through the HTTP client
// the caller gives, which is the VPN's.
package search

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Source is a search site: the address to ask, and how to read the JSON it
// answers with. It holds no code, so importing one can only make Veil ask
// that address.
type Source struct {
	Name string `json:"name"`
	// URL is the address to ask, with {query} where the search words go.
	URL string `json:"url"`
	// Results is where the list of torrents is in the answer, as names
	// joined by dots ("data.items"), or "" when the answer is the list.
	Results string `json:"results,omitempty"`
	Fields  Fields `json:"fields"`
	// Off leaves the site out of searches.
	Off bool `json:"off,omitempty"`
	// For is what the site is asked for: ForVideo, ForMusic, or "" for
	// both.
	For string `json:"for,omitempty"`
}

// What a source can be kept to.
const (
	ForVideo = "video"
	ForMusic = "music"
)

// Suits says the source is to be asked for music, or for video.
func (s Source) Suits(music bool) bool {
	if music {
		return s.For != ForVideo
	}
	return s.For != ForMusic
}

// Fields names what each torrent in the list holds, as Source.Results does.
// Name and Seeders are needed, and Hash or Magnet.
type Fields struct {
	Name string `json:"name"`
	// Hash is the torrent's infohash, 40 hex digits. Without one Veil
	// takes it from the magnet link.
	Hash string `json:"hash"`
	// Magnet is its magnet link. Without one Veil makes a link of the
	// hash and the name.
	Magnet string `json:"magnet,omitempty"`
	// Size is in bytes.
	Size     string `json:"size,omitempty"`
	Seeders  string `json:"seeders"`
	Leechers string `json:"leechers,omitempty"`
}

// whole says f names all that is needed.
func (f Fields) whole() bool {
	return f.Name != "" && f.Seeders != "" && (f.Hash != "" || f.Magnet != "")
}

// AllowHTTP lets a source have an http address, for the fake VPN, whose
// small internet has no certificates.
var AllowHTTP bool

const queryMark = "{query}"

// MaxSources is the most sites Veil keeps.
const MaxSources = 50

// Check says what is wrong with s, or nil.
func (s Source) Check() error {
	switch {
	case strings.TrimSpace(s.Name) == "":
		return errors.New("a site has no name")
	case utf8.RuneCountInString(s.Name) > 60 || strings.ContainsFunc(s.Name, hidden):
		return errors.New("a site's name is too long or has characters that don't show")
	case !s.Fields.whole():
		return fmt.Errorf("%s doesn't say where the name, seeders, and hash or magnet link are", s.Name)
	}
	if err := s.CheckAddress(); err != nil {
		return fmt.Errorf("%s: %w", s.Name, err)
	}
	return nil
}

// CheckAddress says what is wrong with s's address, or nil.
func (s Source) CheckAddress() error {
	if !strings.Contains(s.URL, queryMark) {
		return errors.New("the address has no " + queryMark + " in it, where the search words go")
	}
	u, err := url.Parse(strings.ReplaceAll(s.URL, queryMark, "x"))
	if err != nil || u.Host == "" || u.User != nil || len(s.URL) > 2000 || strings.ContainsFunc(s.URL, hidden) {
		return errors.New("the address isn't one Veil can use")
	}
	if !schemeOK(u) {
		return errors.New("the address must start with https://")
	}
	// The words go after the host, so they can't choose who is asked.
	if at := strings.Index(s.URL, queryMark); at < len(u.Scheme)+len("://")+len(u.Host) {
		return errors.New("the address has " + queryMark + " in the wrong place: it goes after the site's name")
	}
	return nil
}

func schemeOK(u *url.URL) bool {
	return u.Scheme == "https" || AllowHTTP && u.Scheme == "http"
}

// Host is the server s asks, to show the user.
func (s Source) Host() string {
	u, err := url.Parse(strings.ReplaceAll(s.URL, queryMark, "x"))
	if err != nil {
		return s.URL
	}
	return u.Host
}

// address is what s asks for words.
func (s Source) address(words string) string {
	before, after, inQuery := strings.Cut(s.URL, "?")
	before = strings.ReplaceAll(before, queryMark, url.PathEscape(words))
	if !inQuery {
		return before
	}
	return before + "?" + strings.ReplaceAll(after, queryMark, url.QueryEscape(words))
}

// hidden says r doesn't show, or turns the text round it about, as a name
// that means to mislead would use.
func hidden(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == utf8.RuneError
}

// CheckAll says what is wrong with sources read from a file, or nil.
func CheckAll(sources []Source) error {
	if len(sources) == 0 {
		return errors.New("there are no search sites in it")
	}
	if len(sources) > MaxSources {
		return fmt.Errorf("it has more than %d search sites", MaxSources)
	}
	for i, s := range sources {
		if err := s.Check(); err != nil {
			return err
		}
		if Index(sources[:i], s.Name) >= 0 {
			return fmt.Errorf("it has two sites named %s", s.Name)
		}
	}
	return nil
}

// Index is where the site called name is in sources, or -1.
func Index(sources []Source, name string) int {
	return slices.IndexFunc(sources, func(s Source) bool { return strings.EqualFold(s.Name, name) })
}

// Add is sources with more added. One with the name of a site there is
// takes its place.
func Add(sources, more []Source) []Source {
	out := slices.Clone(sources)
	for _, s := range more {
		if i := Index(out, s.Name); i >= 0 {
			out[i] = s
		} else {
			out = append(out, s)
		}
	}
	return out
}

// at finds path, names joined by dots, in v. It returns nil where there is
// nothing.
func at(v any, path string) any {
	if path == "" {
		return v
	}
	for name := range strings.SplitSeq(path, ".") {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[name]
	}
	return v
}

func textOf(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	}
	return ""
}
