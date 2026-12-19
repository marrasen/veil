package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/driver"

	"github.com/marrasen/veil/ranking"
	"github.com/marrasen/veil/search"
	"github.com/marrasen/veil/settings"
)

// Searching: Veil asks the search sites the user imported, all at once and
// only through the VPN, and shows what they list as titles. What was
// searched for stays in memory until the next search, the lock, or the end
// of the run; only a search the user stars is saved.

// maxWords is the longest search, in characters.
const maxWords = 200

// sameSearch is how long the answers to a search are used again when the
// same words are asked for, to spare the sites.
const sameSearch = 2 * time.Minute

// shareExt is what a file of search sites ends in.
const shareExt = ".veilsearch"

// finder is the search under way, or the last one.
type finder struct {
	words string
	// gen tells the answers of this search from a replaced one's, and
	// stop ends it.
	gen     int
	stop    context.CancelFunc
	running int
	sites   []SiteAnswer
	lists   [][]search.Hit
	hits    map[string]search.Hit
	ranked  ranking.Search
	done    time.Time
	says    string
}

// SiteAnswer is how one site's part of a search went.
type SiteAnswer struct {
	Name  string
	Phase Phase
	// Count is the torrents it listed, and Problem what went wrong.
	Count   int
	Problem string
}

// The search page's and the site page's state.
type (
	SearchState struct {
		Words   string
		Running bool
		// Says is why nothing was searched, or "".
		Says     string
		Notice   string
		Answers  []SiteAnswer
		HasSites bool
		// Favorites are the searches the user keeps.
		Favorites []string
		Titles    []SearchTitle
		// Seq goes up with every search, so the page starts over.
		Seq int
	}

	// SearchTitle is a film, an episode or a season, and its copies.
	SearchTitle struct {
		Key, Label, Why string
		Fold            string
		// Lines are the copies to choose from, and Rest the others.
		Lines, Rest []SearchCopy
	}

	// SearchCopy is one torrent.
	SearchCopy struct {
		Hash, Name string
		// Tag is "Best", "Smaller file" or the like, or "".
		Tag string
		// Good says the tag recommends it.
		Good bool
		// Head is its quality, size and seeders, and Detail where the
		// picture and sound come from.
		Head, Detail string
		Sites        string
		InVeil       bool
	}

	SitesState struct {
		Sites    []search.Source
		Prefer4K bool
		Notice   string
	}

	// ImportState is what the import dialog shows.
	ImportState struct {
		ID    int
		Sites []search.Source
		// Replaces are the names of those that take a site's place.
		Replaces []string
	}
)

// Intents of the search pages.
type (
	OpenSearch     struct{}
	CloseSearch    struct{}
	StartSearch    struct{ Words string }
	FavoriteSearch struct {
		Words string
		On    bool
	}
	GetHit     struct{ Hash string }
	OpenSites  struct{}
	CloseSites struct{}
	SwitchSite struct {
		Name string
		On   bool
	}
	RemoveSite   struct{ Name string }
	Prefer4K     struct{ On bool }
	ImportSites  struct{}
	ImportAccept struct{ ID int }
	ImportCancel struct{ ID int }
)

func init() {
	gunim.RegisterType[SearchState]("veil.search")
	gunim.RegisterType[SitesState]("veil.sites")
	gunim.RegisterType[ImportState]("veil.import")
	gunim.RegisterType[OpenSearch]("veil.opensearch")
	gunim.RegisterType[CloseSearch]("veil.closesearch")
	gunim.RegisterType[StartSearch]("veil.startsearch")
	gunim.RegisterType[FavoriteSearch]("veil.favoritesearch")
	gunim.RegisterType[GetHit]("veil.gethit")
	gunim.RegisterType[OpenSites]("veil.opensites")
	gunim.RegisterType[CloseSites]("veil.closesites")
	gunim.RegisterType[SwitchSite]("veil.switchsite")
	gunim.RegisterType[RemoveSite]("veil.removesite")
	gunim.RegisterType[Prefer4K]("veil.prefer4k")
	gunim.RegisterType[ImportSites]("veil.importsites")
	gunim.RegisterType[ImportAccept]("veil.importaccept")
	gunim.RegisterType[ImportCancel]("veil.importcancel")
}

func registerSearch(w *gunim.Window) {
	registerScreen(w, "search", depthPage, buildSearch, (*searchView).show)
	registerScreen(w, "sites", depthSubpage, buildSites, (*sitesView).show)
	gunim.RegisterView(w, "import", buildImport, nil)
}

// handleSearch handles the search pages' intents, and reports whether in
// was one.
func (a *app) handleSearch(in gunim.Intent) bool {
	switch in := in.(type) {
	case OpenSearch, CloseSites:
		a.notice = ""
		a.mount("search")
		return true
	case CloseSearch:
		a.notice = ""
		a.mount("main")
		return true
	case OpenSites:
		a.notice = ""
		a.mount("sites")
		return true
	case ImportSites:
		a.choose(driver.ChooseOptions{
			Title:   "Choose a file of search sites",
			Filters: []driver.FileFilter{{Name: "Veil search sites", Patterns: []string{"*" + shareExt}}, {Name: "All files", Patterns: []string{"*"}}},
		}, func(a *app, paths []string) { a.importSites(paths[0]) })
		return true
	case StartSearch:
		a.startSearch(in.Words)
	case FavoriteSearch:
		a.favorite(tidyWords(in.Words), in.On)
	case GetHit:
		if h, ok := a.find.hits[in.Hash]; ok {
			detail := plural(h.Seeders, "seeder", "seeders") + " · listed on " + strings.Join(h.Sites, ", ")
			if h.Size > 0 {
				detail = size(h.Size) + " · " + detail
			}
			a.queueOffer(offer{link: h.Magnet, hash: h.Hash, name: h.Name, detail: detail})
		}
	case SwitchSite:
		if i := search.Index(a.s.Sites, in.Name); i >= 0 {
			a.s.Sites = slices.Clone(a.s.Sites)
			a.s.Sites[i].Off = !in.On
			a.sitesChanged()
		}
	case RemoveSite:
		if i := search.Index(a.s.Sites, in.Name); i >= 0 {
			a.s.Sites = slices.Delete(slices.Clone(a.s.Sites), i, i+1)
			a.sitesChanged()
		}
	case Prefer4K:
		a.s.Prefer4K = in.On
		a.save()
		a.rank()
	case ImportAccept:
		if a.importing.ID == in.ID && in.ID != 0 {
			n := len(a.importing.Sites)
			all := search.Add(a.s.Sites, a.importing.Sites)
			a.importing = ImportState{}
			if len(all) > search.MaxSources {
				a.notice = fmt.Sprintf("Nothing was added: Veil keeps at most %d search sites.", search.MaxSources)
				break
			}
			a.s.Sites = all
			a.notice = plural(n, "search site", "search sites") + " imported."
			a.sitesChanged()
		}
	case ImportCancel:
		if a.importing.ID == in.ID {
			a.importing = ImportState{}
		}
	default:
		return false
	}
	a.publish()
	return true
}

// sitesChanged saves the sites. The next search asks them anew, whatever
// was found before.
func (a *app) sitesChanged() {
	a.find.done = time.Time{}
	a.save()
}

// tidyWords is what the user typed, with single spaces and not too long.
func tidyWords(s string) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	if utf8.RuneCountInString(s) > maxWords {
		s = strings.TrimSpace(string([]rune(s)[:maxWords]))
	}
	return s
}

func (a *app) favorite(words string, on bool) {
	if words == "" {
		return
	}
	i := a.s.FavoriteIndex(words)
	switch {
	case on && i < 0:
		if len(a.s.Favorites) >= settings.MaxFavorites {
			a.notice = fmt.Sprintf("Veil keeps at most %d favorite searches.", settings.MaxFavorites)
			return
		}
		a.s.Favorites = append(slices.Clone(a.s.Favorites), words)
		slices.SortFunc(a.s.Favorites, func(x, y string) int { return strings.Compare(strings.ToLower(x), strings.ToLower(y)) })
	case !on && i >= 0:
		a.s.Favorites = slices.Delete(slices.Clone(a.s.Favorites), i, i+1)
	default:
		return
	}
	a.save()
}

// startSearch asks every site that is on for words.
func (a *app) startSearch(words string) {
	words = tidyWords(words)
	if words == "" {
		return
	}
	a.notice = ""
	if words == a.find.words && a.find.says == "" && (a.find.running > 0 || time.Since(a.find.done) < sameSearch) {
		return
	}
	a.stopSearch("")
	a.find = finder{words: words, gen: a.find.gen + 1}
	gen := a.find.gen
	var sites []search.Source
	for _, s := range a.s.Sites {
		if !s.Off {
			sites = append(sites, s)
		}
	}
	switch {
	case len(a.s.Sites) == 0:
		return // the page says how to import some
	case len(sites) == 0:
		a.find.says = "Every search site is switched off. Switch one on under Sites."
		return
	case a.tun == nil || a.web == nil:
		// a.tun is set once Mullvad has confirmed the address; until then
		// nothing is asked.
		a.find.says = "The VPN is off, and Veil searches only through it. Turn it on, then search again."
		if a.vpn == PhaseWorking {
			a.find.says = "The VPN is still connecting. Search again in a moment."
		}
		return
	}
	ctx, stop := context.WithCancel(a.ctx)
	a.find.stop, a.find.running = stop, len(sites)
	a.find.lists = make([][]search.Hit, len(sites))
	web := a.web
	for i, s := range sites {
		a.find.sites = append(a.find.sites, SiteAnswer{Name: s.Name, Phase: PhaseWorking})
		go func() {
			hits, err := search.Ask(ctx, web, s, words)
			a.post(func(a *app) {
				if a.find.gen != gen || a.find.sites[i].Phase != PhaseWorking {
					return
				}
				an := &a.find.sites[i]
				an.Phase, an.Count = PhaseDone, len(hits)
				if err != nil {
					an.Phase, an.Problem = PhaseFailed, err.Error()
				}
				a.find.lists[i] = hits
				a.find.running--
				if a.find.running == 0 {
					stop()
					// With a site missing, the same words ask again.
					if !slices.ContainsFunc(a.find.sites, func(s SiteAnswer) bool { return s.Phase == PhaseFailed }) {
						a.find.done = time.Now()
					}
				}
				a.rank()
				if a.view == "search" {
					a.publish()
				}
			})
		}()
	}
}

// stopSearch ends the search under way. Sites that hadn't answered show
// why.
func (a *app) stopSearch(why string) {
	if a.find.stop != nil {
		a.find.stop()
	}
	if a.find.running == 0 {
		return
	}
	a.find.running = 0
	a.find.sites = slices.Clone(a.find.sites)
	for i := range a.find.sites {
		if a.find.sites[i].Phase == PhaseWorking {
			a.find.sites[i].Phase, a.find.sites[i].Problem = PhaseFailed, why
		}
	}
}

// forgetSearch leaves nothing of what was searched for.
func (a *app) forgetSearch() {
	a.stopSearch("")
	a.find = finder{gen: a.find.gen + 1}
}

// rank makes titles of what the sites have answered so far.
func (a *app) rank() {
	found := search.Merge(a.find.lists...)
	r := ranking.Search{Query: a.find.words, Hits: make([]ranking.Hit, len(found))}
	a.find.hits = make(map[string]search.Hit, len(found))
	for i, h := range found {
		a.find.hits[h.Hash] = h
		r.Hits[i] = ranking.Hit{Hash: h.Hash, Name: h.Name, Size: h.Size, Seeds: h.Seeders}
	}
	ranking.Rank(&r, ranking.Options{Prefer4K: a.s.Prefer4K})
	a.find.ranked = r
}

// setWeb gives the search its way out, the VPN's, or takes it away with nil.
func (a *app) setWeb(c *http.Client) {
	if a.web != nil {
		a.stopSearch("the VPN went off")
		a.web.CloseIdleConnections()
	}
	a.web = nil
	if c != nil {
		a.web = search.Client(c)
	}
}

func (a *app) searchState() SearchState {
	s := SearchState{Words: a.find.words, Running: a.find.running > 0, Says: a.find.says, Notice: a.notice,
		Answers: slices.Clone(a.find.sites), HasSites: len(a.s.Sites) > 0, Favorites: slices.Clone(a.s.Favorites), Seq: a.find.gen}
	read := make(map[string]ranking.Hit, len(a.find.ranked.Hits))
	for _, h := range a.find.ranked.Hits {
		read[h.Hash] = h
	}
	for _, w := range a.find.ranked.Works {
		t := SearchTitle{Key: w.Key, Label: w.Label, Why: w.WhyNot, Fold: w.Fold}
		first := map[string]bool{}
		line := func(hash, tag string, good bool, note string) {
			if hash == "" || first[hash] {
				return
			}
			first[hash] = true
			c := a.searchCopy(read[hash], note)
			c.Tag, c.Good = tag, good
			t.Lines = append(t.Lines, c)
		}
		if w.Best != "" {
			tag := w.BestNote
			if tag == "" {
				tag = "Best"
			}
			line(w.Best, tag, w.BestNote == "", "")
			line(w.Alt, "Smaller file", false, w.AltNote)
		}
		for _, r := range w.Rungs {
			line(r.Hash, "", false, "")
		}
		for _, h := range w.Hashes {
			if !first[h] {
				t.Rest = append(t.Rest, a.searchCopy(read[h], ""))
			}
		}
		s.Titles = append(s.Titles, t)
	}
	return s
}

// searchCopy puts one torrent in words. note says how its picture
// compares, where the ranking's own words for that would repeat it.
func (a *app) searchCopy(r ranking.Hit, note string) SearchCopy {
	h := a.find.hits[r.Hash]
	var head, detail []string
	quality := r.Quality
	if r.HDR {
		quality += " HDR"
	}
	if r.Atmos {
		quality += " Atmos"
	}
	if quality = strings.TrimSpace(quality); quality != "" {
		head = append(head, quality)
	}
	if h.Size > 0 {
		head = append(head, size(h.Size))
	}
	head = append(head, plural(h.Seeders, "seeder", "seeders"))
	if note == "" {
		note = r.Soft
	}
	for _, d := range []string{r.From, r.Sound, r.Langs, note} {
		if d != "" {
			detail = append(detail, d)
		}
	}
	// "no seeders" is in the head already.
	if r.Note != "" && h.Seeders > 0 {
		detail = append(detail, r.Note)
	}
	return SearchCopy{Hash: h.Hash, Name: h.Name, Head: strings.Join(head, " · "), Detail: strings.Join(detail, " · "),
		Sites: strings.Join(h.Sites, ", "), InVeil: a.knows(h.Hash)}
}

// Files of search sites.

// importSites reads a file of search sites, and asks before adding them.
func (a *app) importSites(path string) {
	if a.locked {
		a.notice = "Veil was locked when a file of search sites was opened. Import it again."
		return
	}
	b, err := readShareFile(path)
	if err != nil {
		a.notice = "Couldn't read " + filepath.Base(path) + ": " + err.Error() + "."
		return
	}
	sites, err := settings.ReadShare(b, "")
	switch {
	case errors.Is(err, settings.ErrNeedsPassword):
		a.ask(AskState{Kind: askOpenSites, File: path})
	case err != nil:
		a.notice = "Couldn't import " + filepath.Base(path) + ": " + err.Error() + "."
	default:
		a.offerSites(sites)
	}
}

func readShareFile(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, errors.New("the file can't be opened")
	}
	if !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return nil, errors.New("that isn't a file of Veil search sites")
	}
	return os.ReadFile(path)
}

// offerSites shows which addresses the sites would have Veil ask.
func (a *app) offerSites(sites []search.Source) {
	if a.locked || a.importing.ID != 0 {
		return
	}
	a.show()
	if !a.hasWindow() {
		return
	}
	a.importSeq++
	s := ImportState{ID: a.importSeq, Sites: sites}
	for _, x := range sites {
		if search.Index(a.s.Sites, x.Name) >= 0 {
			s.Replaces = append(s.Replaces, x.Name)
		}
	}
	a.importing = s
	a.notice = ""
	_ = a.c.Mount(gunim.Root, importID(s.ID), "import", s)
	_ = a.c.Focus(importID(s.ID))
}

func importID(id int) gunim.ID { return gunim.ID(fmt.Sprintf("import-%d", id)) }
