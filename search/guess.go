package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Adding a site by hand: the user gives its address, and Veil asks it for a
// word and works out where in the answer the torrents are.

// Trial is what came of trying a site.
type Trial struct {
	// Source is the site, with what Veil worked out filled in.
	Source Source
	Hits   []Hit
	// Names are what each torrent in the answer holds, to help the user
	// fill in by hand what Veil couldn't work out.
	Names []string
}

// errNoList says the answer is JSON Veil finds no torrents in.
var errNoList = errors.New("there is no list of torrents in its answer that Veil can find")

// Try asks s for words. Where s doesn't say how its answer is read, or what
// it says finds nothing, Veil works it out from the answer. The error is in
// plain words.
func Try(ctx context.Context, c *http.Client, s Source, words string) (Trial, error) {
	if err := s.CheckAddress(); err != nil {
		return Trial{Source: s}, err
	}
	b, err := s.fetch(ctx, c, words)
	if err != nil {
		return Trial{Source: s}, err
	}
	return s.try(b)
}

func (s Source) try(b []byte) (Trial, error) {
	t := Trial{Source: s}
	if s.Fields.whole() {
		if hits, err := s.read(b); err == nil && len(hits) > 0 {
			t.Hits = hits
			return t, nil
		}
	}
	var v any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if d.Decode(&v) != nil {
		if bytes.HasPrefix(bytes.TrimSpace(b), []byte("<")) {
			return t, errors.New("it answered with a web page or a feed, not JSON. Look for the site's API address")
		}
		return t, errors.New("its answer isn't JSON, the only kind Veil can read")
	}
	results, f, names, empty := guess(v)
	t.Names = names
	if names == nil {
		if empty {
			return t, errors.New("it found nothing. Try a word you know it has")
		}
		return t, errNoList
	}
	t.Source.Results, t.Source.Fields = results, f
	if !f.whole() {
		return t, errors.New("Veil couldn't tell where " + lacking(f) + " in its answer")
	}
	hits, err := t.Source.read(b)
	if err == nil && len(hits) == 0 {
		err = errors.New("it found nothing. Try a word you know it has")
	}
	t.Hits = hits
	return t, err
}

// lacking names what f needs and doesn't have.
func lacking(f Fields) string {
	var out []string
	if f.Name == "" {
		out = append(out, "the name")
	}
	if f.Hash == "" && f.Magnet == "" {
		out = append(out, "the infohash or magnet link")
	}
	if f.Seeders == "" {
		out = append(out, "the number of seeders")
	}
	if len(out) == 1 {
		return out[0] + " is"
	}
	return strings.Join(out[:len(out)-1], ", ") + " and " + out[len(out)-1] + " are"
}

// How far into an answer guess looks for the list, and into a row for what
// it holds, and how many rows it looks at.
const (
	guessDepth = 4
	rowDepth   = 3
	guessRows  = 50
)

// guess finds the list of torrents in v, and where in each the fields are.
// names is nil where there is no list. empty says there was one with
// nothing in it.
func guess(v any) (results string, f Fields, names []string, empty bool) {
	best := -1
	var look func(v any, path string, depth int)
	look = func(v any, path string, depth int) {
		switch v := v.(type) {
		case []any:
			if len(v) == 0 {
				empty = true
				return
			}
			cells := cellsOf(v[:min(len(v), guessRows)])
			if len(cells) == 0 {
				return
			}
			g := guessFields(cells)
			score := 0
			for _, x := range []string{g.Name, g.Hash + g.Magnet, g.Seeders} {
				if x != "" {
					score += 1000
				}
			}
			score += min(len(v), 999)
			if score > best {
				best, results, f, names = score, path, g, nil
				for _, c := range cells {
					names = append(names, c.path)
				}
			}
		case map[string]any:
			if depth == guessDepth {
				return
			}
			for _, k := range sortedKeys(v) {
				if !usable(k) {
					continue
				}
				look(v[k], join(path, k), depth+1)
			}
		}
	}
	look(v, "", 0)
	return results, f, names, empty
}

// cell is one thing the rows hold, and what it is in each of them.
type cell struct {
	path string
	// key is the last of its names, in small letters and digits alone.
	key    string
	values []string
	rows   int
}

// cellsOf are the things the rows hold, in order of name, those not inside
// another first.
func cellsOf(rows []any) []cell {
	found := map[string]*cell{}
	depths := map[string]int{}
	var walk func(m map[string]any, path string, depth int)
	walk = func(m map[string]any, path string, depth int) {
		for k, v := range m {
			if !usable(k) {
				continue
			}
			p := join(path, k)
			switch v := v.(type) {
			case map[string]any:
				if depth < rowDepth {
					walk(v, p, depth+1)
				}
			case string, json.Number:
				c := found[p]
				if c == nil {
					c = &cell{path: p, key: plainKey(k), rows: len(rows)}
					found[p], depths[p] = c, depth
				}
				c.values = append(c.values, strings.TrimSpace(textOf(v)))
			}
		}
	}
	for _, r := range rows {
		if m, ok := r.(map[string]any); ok {
			walk(m, "", 1)
		}
	}
	out := make([]cell, 0, len(found))
	for _, c := range found {
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b cell) int {
		if d := depths[a.path] - depths[b.path]; d != 0 {
			return d
		}
		return strings.Compare(a.path, b.path)
	})
	return out
}

// mostly says whether ok is so for at least half the rows.
func (c *cell) mostly(ok func(string) bool) bool {
	n := 0
	for _, v := range c.values {
		if ok(v) {
			n++
		}
	}
	return n > 0 && 2*n >= c.rows
}

// The names sites give each field, the surest first.
var (
	nameKeys    = []string{"title", "name", "torrentname", "torrenttitle", "releasename", "releasetitle", "rawtitle", "release", "filename", "displayname"}
	hashKeys    = []string{"infohash", "infohashv1", "hash", "torrenthash", "btih", "id"}
	sizeKeys    = []string{"sizebytes", "sizeinbytes", "bytes", "size", "filesize", "totalsize", "torrentsize", "contentlength", "length"}
	seederKeys  = []string{"seeders", "seeds", "seeder", "seed", "seederscount", "seedercount", "seedcount", "numseeders", "numseeds", "nseeders", "complete", "se"}
	leecherKeys = []string{"leechers", "leeches", "leecher", "leech", "leecherscount", "leechercount", "numleechers", "numleeches", "nleechers", "incomplete", "le"}
)

func guessFields(cells []cell) Fields {
	// pick is the first cell whose name is in keys and whose values pass.
	pick := func(keys []string, ok func(string) bool) string {
		for _, k := range keys {
			for i := range cells {
				if cells[i].key == k && cells[i].mostly(ok) {
					return cells[i].path
				}
			}
		}
		return ""
	}
	// anyOf is the first cell whose values pass, whatever its name.
	anyOf := func(ok func(string) bool) string {
		for i := range cells {
			if cells[i].mostly(ok) {
				return cells[i].path
			}
		}
		return ""
	}
	isMagnet := func(s string) bool { return strings.HasPrefix(strings.ToLower(s), "magnet:?") }
	f := Fields{
		Name:     pick(nameKeys, func(s string) bool { return s != "" && !isHash(s) && !isMagnet(s) }),
		Hash:     pick(hashKeys, isHash),
		Magnet:   anyOf(isMagnet),
		Size:     pick(sizeKeys, func(s string) bool { n, ok := count(s); return ok && n > 0 }),
		Seeders:  pick(seederKeys, isCount),
		Leechers: pick(leecherKeys, isCount),
	}
	if f.Hash == "" && f.Magnet == "" {
		f.Hash = anyOf(isHash)
	}
	return f
}

func isHash(s string) bool {
	return len(s) == 40 && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.Is(unicode.ASCII_Hex_Digit, r) })
}

func isCount(s string) bool { _, ok := count(s); return ok }

// count reads a number that isn't below nought.
func count(s string) (float64, bool) {
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil && n >= 0 && !math.IsInf(n, 0)
}

// usable says a name can stand in a path: one with a dot would be read as
// two.
func usable(k string) bool {
	return k != "" && len(k) <= 60 && !strings.ContainsFunc(k, func(r rune) bool { return r == '.' || hidden(r) })
}

func plainKey(k string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, k)
}

func join(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// TidyAddress makes a search address of what the user pasted: one with
// {query} in it, or with %s or {searchTerms} as browsers write it, or the
// address of a search for words.
func TidyAddress(addr, words string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	if !strings.Contains(addr, "://") {
		addr = "https://" + addr
	}
	if strings.Contains(addr, queryMark) {
		return addr
	}
	for _, m := range []string{"{searchTerms}", "%7Bquery%7D", "%s"} {
		if strings.Contains(addr, m) {
			return strings.ReplaceAll(addr, m, queryMark)
		}
	}
	if words == "" {
		return addr
	}
	same := func(s string, read func(string) (string, error)) bool {
		v, err := read(s)
		return err == nil && strings.EqualFold(v, words)
	}
	scheme, rest, _ := strings.Cut(addr, "://")
	path, query, asks := strings.Cut(rest, "?")
	if asks {
		parts := strings.Split(query, "&")
		for i, p := range parts {
			if k, v, ok := strings.Cut(p, "="); ok && same(v, url.QueryUnescape) {
				parts[i] = k + "=" + queryMark
				return scheme + "://" + path + "?" + strings.Join(parts, "&")
			}
		}
	}
	steps := strings.Split(path, "/")
	for i := len(steps) - 1; i > 0; i-- {
		if same(steps[i], url.PathUnescape) {
			steps[i] = queryMark
			out := scheme + "://" + strings.Join(steps, "/")
			if asks {
				out += "?" + query
			}
			return out
		}
	}
	return addr
}
