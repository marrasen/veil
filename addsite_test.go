package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/gunimtest"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/search"
)

func handSite(name, url string) search.Source {
	return search.Source{Name: name, URL: url, Fields: search.Fields{Name: "n", Hash: "h", Seeders: "s"}}
}

// A saved site joins the list, or takes the place of the one changed, and
// never that of another.
func TestSaveSite(t *testing.T) {
	a := testApp()
	a.cold = true // saves nothing to disk
	save := func(old string, s search.Source) {
		a.editing = siteEdit{SiteState: SiteState{ID: 7, Old: old}}
		a.notice = ""
		a.saveSite(SaveSite{ID: 7, Site: s})
		if a.editing.ID != 0 {
			t.Error("the dialog is still noted as open")
		}
	}
	save("", handSite("One", "https://one.example/{query}"))
	save("", handSite("Two", "https://two.example/{query}"))
	a.s.Sites[0].Off = true
	save("One", handSite("First", "https://new.example/{query}"))
	if len(a.s.Sites) != 2 || a.s.Sites[0].Name != "First" || a.s.Sites[0].Host() != "new.example" || !a.s.Sites[0].Off {
		t.Fatalf("%+v", a.s.Sites)
	}
	for _, s := range []search.Source{handSite("two", "https://x.example/{query}"), handSite("Three", "http://x.example/{query}")} {
		save("", s)
		if len(a.s.Sites) != 2 || a.s.Sites[1].Host() != "two.example" || !strings.HasPrefix(a.notice, "Nothing was saved") {
			t.Errorf("%+v: %q %+v", s, a.notice, a.s.Sites)
		}
	}
	// An answer from a dialog that is gone changes nothing.
	a.saveSite(SaveSite{ID: 7, Site: handSite("Late", "https://x.example/{query}")})
	if len(a.s.Sites) != 2 {
		t.Error("a closed dialog saved a site")
	}
}

// The dialog takes over what trying a site found out, shows what each
// torrent holds where Veil couldn't tell, and won't save a site it can't
// read.
func TestSiteDialog(t *testing.T) {
	w := gunimtest.New(t, geom.Sz(900, 800), widget.NewSurface())
	w.RegisterTheme(widget.Dark())
	var v *siteDialog
	gunim.RegisterView(w, "site", func(s SiteState) *widget.Dialog {
		d := buildSite(s)
		v = siteParts[d]
		return d
	}, showSite)
	c := w.Client()
	run := func() {
		for range 60 {
			w.Frame(time.Second / 60)
		}
	}
	s := SiteState{ID: 1, Taken: []string{"Other"}}
	if err := c.Mount(gunim.Root, "site-1", "site", s); err != nil {
		t.Fatal(err)
	}
	run()
	if got := v.check(); !strings.Contains(got, "name") {
		t.Errorf("empty: %q", got)
	}
	v.name.SetText("other", nil)
	if got := v.check(); !strings.Contains(got, "already") {
		t.Errorf("taken: %q", got)
	}
	v.name.SetText("Mine", nil)
	v.address.SetText("mine.example/s?q=ubuntu", nil)
	if got := v.check(); !strings.Contains(got, "Try it") {
		t.Errorf("not tried: %q", got)
	}

	e := siteEdit{SiteState: s}
	e.tried(search.Trial{Source: v.source(), Names: []string{"title", "votes"}}, errors.New("Veil couldn't tell where the number of seeders is in its answer"))
	_ = c.Update("site-1", e.SiteState)
	run()
	if !v.more.Open() || !strings.Contains(v.holds.Text, "title, votes") || v.check() == "" {
		t.Errorf("after a failure: open %v, %q", v.more.Open(), v.holds.Text)
	}

	src := v.source()
	src.Fields = search.Fields{Name: "n", Hash: "h", Seeders: "s"}
	e.tried(search.Trial{Source: src, Hits: []search.Hit{{Name: "Ubuntu", Seeders: 3, Size: 5 << 30}}}, nil)
	_ = c.Update("site-1", e.SiteState)
	run()
	if got := v.check(); got != "" {
		t.Errorf("after it worked: %q", got)
	}
	if got := v.source(); got.URL != "https://mine.example/s?q={query}" || got.Fields != src.Fields {
		t.Errorf("source %+v", got)
	}
	if !strings.Contains(v.found.Text, "Ubuntu · 3 seeders · 5.00 GB") {
		t.Errorf("found %q", v.found.Text)
	}
}

// Health shows for a download that runs, and not for others.
func TestHealthShown(t *testing.T) {
	h := engine.Health{Level: engine.HealthGood, Seeds: 4, Peers: 9, Reach: 1}
	it := tableItem{Status: engine.Status{HaveInfo: true, Size: 10, Health: h}}
	if it.health() != engine.HealthGood {
		t.Error("none for one that runs")
	}
	it.Offline = true
	if it.health() != engine.HealthUnknown {
		t.Error("shown with the VPN off")
	}
	for l, want := range map[engine.HealthLevel]string{
		engine.HealthGood: "4 of 9 connected peers have all of it",
		engine.HealthPoor: "Only 99% of it",
	} {
		if got := healthSays(l, h); !strings.HasPrefix(got, want) {
			t.Errorf("%d: %q", l, got)
		}
	}
}
