package search

import (
	"strings"
	"testing"
)

// Veil works out where the torrents are in answers of many shapes.
func TestGuess(t *testing.T) {
	row := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "HA", hashA), "HB", hashB) }
	for _, c := range []struct {
		what, answer, results string
		fields                Fields
	}{
		{"a bare list", `[{"id":"7","name":"One","info_hash":"HA","leechers":"2","seeders":"9","size":"1500"},{"id":"8","name":"Two","info_hash":"HB","leechers":"0","seeders":"0","size":"9"}]`,
			"", Fields{Name: "name", Hash: "info_hash", Size: "size", Seeders: "seeders", Leechers: "leechers"}},
		{"inside, beside another list", `{"tags":[{"name":"a"},{"name":"b"},{"name":"c"}],"data":{"total":1,"items":[{"title":"One","category":"x","btih":"HA","stats":{"Seeds":4,"Leeches":1},"sizeBytes":3000,"size":"3 kB"}]}}`,
			"data.items", Fields{Name: "title", Hash: "btih", Size: "sizeBytes", Seeders: "stats.Seeds", Leechers: "stats.Leeches"}},
		{"a magnet link alone", `{"torrents":[{"title":"One","dl":"magnet:?xt=urn:btih:HA&dn=One","seeds":4}]}`,
			"torrents", Fields{Name: "title", Magnet: "dl", Seeders: "seeds"}},
		{"a hash by another name", `[{"title":"One","key":"HA","seed_count":4}]`,
			"", Fields{Name: "title", Hash: "key", Seeders: "seed_count"}},
	} {
		got, err := Source{Name: "A"}.try([]byte(row(c.answer)))
		if err != nil || got.Source.Results != c.results || got.Source.Fields != c.fields {
			t.Errorf("%s: %v\n got %q %+v\nwant %q %+v", c.what, err, got.Source.Results, got.Source.Fields, c.results, c.fields)
			continue
		}
		if len(got.Hits) == 0 || got.Hits[0].Name != "One" || got.Hits[0].Hash != hashA {
			t.Errorf("%s: read %+v", c.what, got.Hits)
		}
	}
}

func TestGuessFails(t *testing.T) {
	for _, c := range []struct{ what, answer, says string }{
		{"a web page", "\n<!DOCTYPE html><html>", "web page"},
		{"words", "Too many requests", "isn't JSON"},
		{"nothing found", `{"items":[]}`, "found nothing"},
		{"no list", `{"error":"no"}`, "no list"},
		{"no seeders", `[{"name":"One","hash":"` + hashA + `","votes":3}]`, "the number of seeders is"},
		{"films, not torrents", `[{"name":"One","year":2020}]`, "the infohash or magnet link and the number of seeders are"},
	} {
		got, err := Source{}.try([]byte(c.answer))
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v %+v", c.what, err, got)
		}
	}
	// What the user filled in stands where it works, and gives way where not.
	s := site("A", "")
	answer := []byte(`{"data":{"items":[{"title":"One","other":"Two","id":{"hash":"` + hashA + `"},"up":3}]}}`)
	s.Fields.Name = "other"
	if got, err := s.try(answer); err != nil || got.Hits[0].Name != "Two" || got.Source != s {
		t.Errorf("%+v %v", got, err)
	}
	s.Fields.Seeders, s.Results = "seeds", "gone"
	if got, err := s.try([]byte(strings.ReplaceAll(string(answer), `"up"`, `"seeds"`))); err != nil || got.Source.Results != "data.items" || got.Hits[0].Name != "One" {
		t.Errorf("%+v %v", got, err)
	}
}

func TestTidyAddress(t *testing.T) {
	for in, want := range map[string]string{
		" https://a.example/s?q={query} ":          "https://a.example/s?q={query}",
		"a.example/s?q=%s":                         "https://a.example/s?q={query}",
		"https://a.example/{searchTerms}":          "https://a.example/{query}",
		"https://a.example/s?n=5&q=big+buck":       "https://a.example/s?n=5&q={query}",
		"https://a.example/s/Big%20Buck/1?n=2":     "https://a.example/s/{query}/1?n=2",
		"https://big.example/s?q=something":        "https://big.example/s?q=something",
		"https://a.example/big buck/?q=big%20buck": "https://a.example/big buck/?q={query}",
		"": "",
	} {
		if got := TidyAddress(in, "big buck"); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if got := TidyAddress("https://a.example/?q=", ""); got != "https://a.example/?q=" {
		t.Errorf("no words: %q", got)
	}
}
