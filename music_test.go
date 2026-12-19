package main

import (
	"testing"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/gunimtest"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/search"
)

// musicHits are made-up answers with both music and video in them.
func musicHits() []search.Hit {
	const mb = 1e6
	return []search.Hit{
		{Hash: "a", Name: "The Veils - Harbour Lights (2024) [FLAC]", Seeders: 64, Size: 380 * mb, Sites: []string{"x"}},
		{Hash: "b", Name: "The Veils - Harbour Lights (2024) Mp3 320kbps", Seeders: 230, Size: 110 * mb, Sites: []string{"x"}},
		{Hash: "c", Name: "The Veils - Discography (2009-2025) [FLAC]", Seeders: 27, Size: 6400 * mb, Sites: []string{"x"}},
		{Hash: "d", Name: "The Veils 2024 1080p WEB-DL H264-GRP", Seeders: 500, Size: 5000 * mb, Sites: []string{"x"}},
	}
}

// answered is a search that has been answered with musicHits.
func answered(a *app, music bool) (tab string, f *finder) {
	a.s.Sites = []search.Source{{Name: "x"}, {Name: "films", For: search.ForVideo, Off: true}}
	a.openSearch()
	tab = a.lastTab
	a.startSearch(tab, "the veils", music)
	f = a.finds[tab]
	f.says, f.done, f.lists = "", time.Now(), [][]search.Hit{musicHits()}
	f.rank(a.taste())
	return tab, f
}

// Going from video to music reads the same answers again, and asks the
// sites anew only where others are to be asked.
func TestSearchKind(t *testing.T) {
	a := testApp()
	a.cold = true
	tab, f := answered(a, false)
	if s := a.searchState(tab); s.Music || s.Titles[0].Label != "The Veils (2024)" {
		t.Errorf("video: %+v", s.Titles)
	}
	a.handle(SearchKind{Tab: tab, Music: true})
	if a.finds[tab] != f {
		t.Error("the sites were asked again")
	}
	s := a.searchState(tab)
	if !s.Music || s.Titles[0].Label != "The Veils – Harbour Lights (2024)" {
		t.Fatalf("music: %+v", s.Titles)
	}
	if l := s.Titles[0].Lines; l[0].Hash != "a" || l[0].Tag != "Best" || l[1].Hash != "b" || l[1].Tag != "Smaller file" {
		t.Errorf("lines %+v", l)
	}
	a.handle(PreferMP3{On: true})
	if l := a.searchState(tab).Titles[0].Lines; l[0].Hash != "b" || l[0].Tag != "Best" {
		t.Errorf("MP3 first: %+v", l)
	}
	a.handle(SearchKind{Tab: tab})
	a.s.Sites[1].Off = false
	a.finds[tab].asked = []string{"x", "films"}
	a.handle(SearchKind{Tab: tab, Music: true})
	if a.finds[tab] == f {
		t.Error("with other sites to ask, they weren't")
	}
	// A new search is of the kind used last.
	if !a.finds[a.newSearch()].music {
		t.Error("a new search forgot the kind")
	}
	a.s.Sites = []search.Source{{Name: "films", For: search.ForVideo}}
	a.startSearch(tab, "another", true)
	if a.finds[tab].says == "" {
		t.Error("it doesn't say that no site is for music")
	}
}

// A list of music searches for music, in a tab apart from the same words'
// video.
func TestMusicNotes(t *testing.T) {
	a := testApp()
	a.cold = true
	a.s.Sites = []search.Source{{Name: "x"}}
	a.noteAnswered(NoteDialog{Kind: noteNewList}, NoteAnswer{Name: "Albums", Music: true})
	a.handle(AddNote{List: a.noteList, Text: "Harbour Lights"})
	a.searchFor("harbour lights", false)
	a.handle(SearchNote{Note: a.s.Notes[0].Notes[0].ID})
	if f := a.finds[a.lastTab]; !f.music || len(a.finds) != 2 {
		t.Errorf("music %v, %d searches", f.music, len(a.finds))
	}
	a.noteAnswered(NoteDialog{Kind: noteRenameList, List: a.noteList}, NoteAnswer{Name: "Albums"})
	if a.s.Notes[0].Music {
		t.Error("the list still searches for music")
	}
}

func TestMusicPage(t *testing.T) {
	a := testApp()
	a.cold = true
	tab, _ := answered(a, true)
	w := gunimtest.New(t, geom.Sz(900, 700), widget.NewSurface())
	w.RegisterTheme(widget.Dark())
	var v *searchView
	gunim.RegisterView(w, "search", func(SearchState) *searchView { v = newSearchView(tab); return v }, (*searchView).show)
	c := w.Client()
	_ = c.Mount(gunim.Root, "search", "search", a.searchState(tab))
	_ = c.Update("search", a.searchState(tab))
	for range 60 {
		w.Frame(time.Second / 60)
	}
	if v.kind.Selected() != 1 || v.main.Len() != 1 || len(v.collections.titles) != 1 || len(v.others.titles) != 1 {
		t.Errorf("kind %d, %d main, %d collections, %d others", v.kind.Selected(), v.main.Len(), len(v.collections.titles), len(v.others.titles))
	}
	if got := v.start("x"); got != (StartSearch{Tab: tab, Words: "x", Music: true}) {
		t.Errorf("%+v", got)
	}
}
