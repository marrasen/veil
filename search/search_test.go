package search

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/anacrolix/torrent/metainfo"
)

const (
	hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func site(name, url string) Source {
	return Source{Name: name, URL: url, Results: "data.items",
		Fields: Fields{Name: "title", Hash: "id.hash", Magnet: "link", Size: "bytes", Seeders: "up", Leechers: "down"}}
}

func TestCheck(t *testing.T) {
	ok := site("A", "https://a.example/s?q={query}")
	if err := ok.Check(); err != nil {
		t.Fatal(err)
	}
	for what, change := range map[string]func(*Source){
		"no name":            func(s *Source) { s.Name = " " },
		"hidden characters":  func(s *Source) { s.Name = "A\u202eB" },
		"no query":           func(s *Source) { s.URL = "https://a.example/s" },
		"http":               func(s *Source) { s.URL = "http://a.example/s?q={query}" },
		"a file":             func(s *Source) { s.URL = "file:///etc/passwd?{query}" },
		"a login":            func(s *Source) { s.URL = "https://me:pw@a.example/?q={query}" },
		"query in the host":  func(s *Source) { s.URL = "https://{query}.example/" },
		"query is the host":  func(s *Source) { s.URL = "https://{query}/" },
		"no hash or magnet":  func(s *Source) { s.Fields.Hash, s.Fields.Magnet = "", "" },
		"no seeders field":   func(s *Source) { s.Fields.Seeders = "" },
		"not an address":     func(s *Source) { s.URL = "https://%zz/{query}" },
		"control characters": func(s *Source) { s.URL = "https://a.example/\n{query}" },
	} {
		s := ok
		change(&s)
		if s.Check() == nil {
			t.Errorf("%s: no error for %+v", what, s)
		}
	}
	if CheckAll(nil) == nil || CheckAll([]Source{ok, site("a", ok.URL)}) == nil {
		t.Error("no sites, or two with one name, passed")
	}
}

func TestAddress(t *testing.T) {
	for url, want := range map[string]string{
		"https://a.example/s?q={query}&n=1": "https://a.example/s?q=a%26b+%23%3F&n=1",
		"https://a.example/{query}/1":       "https://a.example/a&b%20%23%3F/1",
	} {
		if got := site("A", url).address("a&b #?"); got != want {
			t.Errorf("address = %s, want %s", got, want)
		}
	}
}

func TestAdd(t *testing.T) {
	a, b := site("Alpha", "https://a.example/{query}"), site("Beta", "https://b.example/{query}")
	a2 := site("ALPHA", "https://new.example/{query}")
	got := Add([]Source{a}, []Source{b, a2})
	if len(got) != 2 || got[0].Host() != "new.example" || got[1].Name != "Beta" {
		t.Errorf("%+v", got)
	}
}

func TestRead(t *testing.T) {
	s := site("A", "https://a.example/{query}")
	hits, err := s.read([]byte(`{"data":{"items":[
		{"title":"One \u202e\n two","id":{"hash":"` + strings.ToUpper(hashA) + `"},"bytes":"1500","up":"12","down":3,
		 "link":"magnet:?xt=urn:btih:` + hashA + `&tr=udp%3A%2F%2Ft.example%3A1&ws=http%3A%2F%2Fbad.example&x.pe=1.2.3.4:5"},
		{"title":"Other torrent's link","id":{"hash":"` + hashB + `"},"bytes":-5,"up":1e3,"link":"magnet:?xt=urn:btih:` + hashA + `&tr=udp%3A%2F%2Ft.example"},
		{"title":"No hash","id":{"hash":null},"up":99},
		{"title":"No results returned","id":{"hash":"` + strings.Repeat("0", 40) + `"},"up":"0"},
		{"title":"","id":{"hash":"` + hashB + `"}}, 7, null]}}`))
	if err != nil || len(hits) != 2 {
		t.Fatalf("%v %+v", err, hits)
	}
	if h := hits[0]; h.Name != "One two" || h.Hash != hashA || h.Size != 1500 || h.Seeders != 12 || h.Leechers != 3 {
		t.Errorf("%+v", h)
	}
	m, err := metainfo.ParseMagnetUri(hits[0].Magnet)
	if err != nil || m.InfoHash.HexString() != hashA || len(m.Trackers) != 1 || len(m.Params) != 0 {
		t.Errorf("magnet %s: %+v %v", hits[0].Magnet, m, err)
	}
	if h := hits[1]; h.Size != 0 || h.Seeders != 1000 || strings.Contains(h.Magnet, "t.example") || !strings.Contains(h.Magnet, hashB) {
		t.Errorf("%+v", h)
	}

	for what, c := range map[string]struct {
		body string
		ok   bool
	}{
		"empty":           {`{"data":{"items":[]}}`, true},
		"null":            {`{"data":{"items":null}}`, true},
		"a page":          {`<html>`, false},
		"another shape":   {`{"results":[]}`, false},
		"a single marker": {`{"data":{"items":[{"title":"No results"}]}}`, true},
		"other fields":    {`{"data":{"items":[{"n":1},{"n":2}]}}`, false},
	} {
		if h, err := s.read([]byte(c.body)); (err == nil) != c.ok || len(h) != 0 {
			t.Errorf("%s: %v %v", what, h, err)
		}
	}
	top := s
	top.Results = ""
	if h, err := top.read([]byte(`[{"title":"x","id":{"hash":"` + hashA + `"}}]`)); err != nil || len(h) != 1 {
		t.Errorf("a list at the top: %v %v", h, err)
	}
}

func TestMerge(t *testing.T) {
	got := Merge(
		[]Hit{{Hash: hashA, Name: "few", Seeders: 2, Size: 10, Magnet: "m", Sites: []string{"A"}}, {Hash: hashB, Name: "b", Seeders: 5, Sites: []string{"A"}}},
		[]Hit{{Hash: hashA, Name: "many", Seeders: 9, Magnet: "magnet", Sites: []string{"B"}}})
	if len(got) != 2 || got[0].Name != "many" || got[0].Size != 10 || got[0].Magnet != "magnet" || strings.Join(got[0].Sites, "+") != "A+B" {
		t.Errorf("%+v", got)
	}
}

func TestAsk(t *testing.T) {
	AllowHTTP = true
	defer func() { AllowHTTP = false }()
	mux := http.NewServeMux()
	mux.HandleFunc("/s", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != "two words" || r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" {
			t.Errorf("asked %s %v", r.URL, r.Header)
		}
		w.Write([]byte(`{"data":{"items":[{"title":"x","id":{"hash":"` + hashA + `"},"up":4}]}}`))
	})
	mux.HandleFunc("/busy", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(429) })
	mux.HandleFunc("/away", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "ftp://a.example/", 302) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := Client(srv.Client())
	if h, err := Ask(context.Background(), c, site("A", srv.URL+"/s?q={query}"), "two words"); err != nil || len(h) != 1 || h[0].Sites[0] != "A" {
		t.Errorf("%v %v", h, err)
	}
	for _, path := range []string{"/busy", "/away", "/none"} {
		_, err := Ask(context.Background(), c, site("A", srv.URL+path+"?q={query}"), "secret")
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func FuzzRead(f *testing.F) {
	f.Add([]byte(`{"data":{"items":[{"title":"x","id":{"hash":"` + hashA + `"},"bytes":1e400,"up":"-1"}]}}`))
	s := site("A", "https://a.example/{query}")
	f.Fuzz(func(t *testing.T, b []byte) {
		hits, _ := s.read(b)
		for _, h := range hits {
			if h.Size < 0 || h.Seeders < 0 || len(h.Hash) != 40 {
				t.Errorf("%+v", h)
			}
		}
	})
}

// Where there is more than fits, what is preferred comes first, and sites
// can be kept to one kind.
func TestMergePreferring(t *testing.T) {
	var l []Hit
	for i := range MaxHits + 10 {
		l = append(l, Hit{Hash: strconv.Itoa(i), Name: "film", Seeders: 1000})
	}
	l = append(l, Hit{Hash: "m", Name: "music", Seeders: 1})
	got := MergePreferring(func(n string) bool { return n == "music" }, l)
	if len(got) != MaxHits || got[0].Hash != "m" {
		t.Errorf("%d hits, first %+v", len(got), got[0])
	}
	for _, c := range []struct {
		is           string
		video, music bool
	}{{"", true, true}, {ForVideo, true, false}, {ForMusic, false, true}} {
		if s := (Source{For: c.is}); s.Suits(false) != c.video || s.Suits(true) != c.music {
			t.Errorf("%q", c.is)
		}
	}
}
