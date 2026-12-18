package settings

import (
	"bytes"
	"errors"
	"testing"

	"github.com/marrasen/veil/search"
)

var testSites = []search.Source{
	{Name: "Made-up site", URL: "https://search.example/?q={query}", Results: "items", Off: true,
		Fields: search.Fields{Name: "n", Hash: "h", Seeders: "s"}},
	{Name: "Another", URL: "https://other.example/{query}", Fields: search.Fields{Name: "n", Hash: "h", Seeders: "s"}},
}

func TestShare(t *testing.T) {
	home(t)
	for _, password := range []string{"", "a long password"} {
		b, err := Share(testSites, password)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte("search.example")) != (password == "") {
			t.Errorf("password %q: the file holds %s", password, b)
		}
		got, err := ReadShare(b, password)
		if err != nil || len(got) != 2 || got[0].Name != "Made-up site" || got[0].Off {
			t.Errorf("password %q: %+v %v", password, got, err)
		}
		if password == "" {
			continue
		}
		if _, err := ReadShare(b, ""); !errors.Is(err, ErrNeedsPassword) {
			t.Errorf("without its password: %v", err)
		}
		if _, err := ReadShare(b, "another password"); !errors.Is(err, ErrWrongPassword) {
			t.Errorf("with a wrong one: %v", err)
		}
	}
	if !testSites[0].Off {
		t.Error("Share changed the sites it was given")
	}
	for _, b := range []string{"", "{}", `{"kind":"veil backup"}`, `{"kind":"veil search sites","version":1}`, `{"kind":"veil search sites","version":9}`,
		`{"kind":"veil search sites","version":1,"sites":[{"name":"x","url":"http://x/{query}","fields":{"name":"n","hash":"h","seeders":"s"}}]}`} {
		if _, err := ReadShare([]byte(b), ""); err == nil {
			t.Errorf("read %s", b)
		}
	}
}

// The search settings come back from a backup, sites and favorites too.
func TestBackupHasSearch(t *testing.T) {
	home(t)
	s := Settings{Sites: testSites, Favorites: []string{"night ferry"}, Prefer4K: true}
	b, err := Backup(s, "a long password")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("ferry")) {
		t.Error("a favorite is in the clear")
	}
	got, err := ReadBackup(b, "a long password")
	if err != nil || len(got.Sites) != 2 || !got.Sites[0].Off || got.FavoriteIndex("Night Ferry") != 0 || !got.Prefer4K {
		t.Errorf("%+v %v", got, err)
	}
}
