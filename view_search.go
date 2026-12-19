package main

import (
	"slices"
	"strings"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/theme"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/ranking"
	"github.com/marrasen/veil/search"
)

// searchView is the search page: the words, how each site answered, and
// the titles found.
type searchView struct {
	*widget.Flex
	words *widget.TextField
	// kind picks between films and shows, and music.
	kind      *widget.Segmented
	star      *widget.IconButton
	favorites *widget.MenuButton
	kept      []string
	answers   *widget.Label
	busy      *widget.Fold
	says      *widget.Label
	empty     *widget.Label
	emptyFold *widget.Fold
	get       *widget.Fold
	main      *widget.List
	episodes  *titleGroup
	// singles, collections and concerts are for music.
	singles, collections, concerts *titleGroup
	others                         *titleGroup
	seq                            int
	shown                          bool
	// tab is the tab it is in, and cur what it shows.
	tab string
	cur *SearchState
}

func newSearchView(tab string) *searchView {
	v := &searchView{seq: -1, tab: tab}
	v.words = widget.NewTextField()
	v.words.Placeholder = "Search for a film, a show or anything else"
	v.words.Icon, v.words.Clearable = icon.Search, true
	v.words.OnCommit = func(text string, _ *gunim.UI) gunim.Intent { return v.start(text) }
	v.words.OnChange = func(string, *gunim.UI) gunim.Intent { v.lightStar(); return nil }
	v.star = widget.NewIconButton(icon.Star, "")
	v.star.OnClick = func(*gunim.UI) gunim.Intent {
		return FavoriteSearch{Words: v.words.Text(), On: !v.star.Active}
	}
	v.favorites = widget.NewMenuButton("", nil)
	v.favorites.Icon, v.favorites.Tooltip = icon.Bookmark, "Favorites"
	v.favorites.OnPick = func(i int, u *gunim.UI) gunim.Intent {
		if i >= len(v.kept) {
			return nil
		}
		v.words.SetText(v.kept[i], u)
		v.lightStar()
		return v.start(v.kept[i])
	}
	goBtn := widget.NewButton("Search")
	goBtn.Kind = widget.ButtonPrimary
	goBtn.OnClick = func(*gunim.UI) gunim.Intent { return v.start(v.words.Text()) }
	sites := widget.NewIconButton(icon.Globe, "Search sites: add, import, share, switch on and off")
	sites.OnClick = widget.Sends(OpenSites{})
	row := widget.Row(v.words, v.star, v.favorites, goBtn, sites).Grow(v.words, 1)
	row.Cross = widget.CrossCenter

	v.kind = widget.NewSegmented()
	v.kind.SetItems(kindItems(), nil)
	v.kind.OnChange = func(i int, _ *gunim.UI) gunim.Intent {
		if words := v.words.Text(); v.cur != nil && v.cur.Words != "" && tidyWords(words) != "" {
			return v.start(words)
		}
		return SearchKind{Tab: v.tab, Music: i == 1}
	}

	v.answers = widget.NewLabel("")
	v.answers.Size, v.answers.Color, v.answers.LineHeight = smallText, faintInk, 18
	v.answers.Fades = true
	bar := widget.NewProgressBar()
	bar.Indeterminate = true
	v.busy = widget.NewFold(bar, false)
	v.says = widget.NewLabel("")
	v.says.Size, v.says.Color, v.says.Fades = smallText, warnInk, true

	v.empty = widget.NewLabel("")
	v.empty.Color, v.empty.Align, v.empty.LineHeight = faintInk, 1, 20
	v.empty.Fades = true
	v.emptyFold = widget.NewFold(widget.NewPad(v.empty), true)
	get := primary("Import sites from a file…", icon.FileInput, ImportSites{})
	byHand := plain("Add a site…", icon.Plus, EditSite{})
	left, right := widget.NewSpacer(), widget.NewSpacer()
	v.get = widget.NewFold(widget.Row(left, get, byHand, right).Grow(left, 1).Grow(right, 1), false)

	v.main = newTitleList()
	v.episodes = newTitleGroup(tab, "Single episodes")
	v.singles = newTitleGroup(tab, "Singles")
	v.collections = newTitleGroup(tab, "Discographies and collections")
	v.concerts = newTitleGroup(tab, "Concerts and music videos")
	v.others = newTitleGroup(tab, "Other results")
	col := widget.Column(v.emptyFold, v.get, v.main, v.episodes, v.singles, v.collections, v.concerts, v.others)
	col.Cross, col.PartGaps = widget.CrossStretch, true
	scroll := widget.NewScroll(col)

	second := widget.Row(v.kind, v.answers).Grow(v.answers, 1)
	second.Cross = widget.CrossCenter
	body := widget.Column(row, second, v.busy, v.says, scroll).Grow(scroll, 1)
	body.Cross, body.PartGaps = widget.CrossStretch, true
	pad := widget.NewPad(body)
	v.Flex = widget.Column(pad).Grow(pad, 1)
	v.Flex.Cross = widget.CrossStretch
	return v
}

// start searches for words, of the kind picked.
func (v *searchView) start(words string) gunim.Intent {
	return StartSearch{Tab: v.tab, Words: words, Music: v.kind.Selected() == 1}
}

// kindItems are the kinds of search there are, video first.
func kindItems() []widget.SegmentedItem {
	return []widget.SegmentedItem{{Label: "Video", Icon: icon.Film}, {Label: "Music", Icon: icon.Music}}
}

// lightStar lights the star when the words in the field are a favorite.
func (v *searchView) lightStar() {
	words := tidyWords(v.words.Text())
	v.star.Disabled = words == ""
	v.star.Active = slices.ContainsFunc(v.kept, func(k string) bool { return strings.EqualFold(k, words) })
	v.star.Tooltip = "Add this search to your favorites"
	if v.star.Active {
		v.star.Tooltip = "Remove this search from your favorites"
	}
}

// groups are the titles tucked away, by fold.
func (v *searchView) groups() map[string]*titleGroup {
	return map[string]*titleGroup{ranking.FoldEpisodes: v.episodes, ranking.FoldSingles: v.singles,
		ranking.FoldCollections: v.collections, ranking.FoldConcerts: v.concerts, ranking.FoldOther: v.others}
}

func (v *searchView) show(s SearchState, u *gunim.UI) {
	if s.Seq != v.seq {
		v.seq = s.Seq
		v.words.SetText(s.Words, u)
		for _, g := range v.groups() {
			g.fold.SetOpen(false, u)
		}
	}
	if !v.shown {
		v.shown = true
		u.FocusFirstLaidOut(v.words)
	}
	at := 0
	v.words.Placeholder = "Search for a film, a show or anything else"
	if s.Music {
		at, v.words.Placeholder = 1, "Search for an artist, an album or a song"
	}
	v.kind.SetSelected(at, u)
	v.kept = s.Favorites
	v.lightStar()
	if !v.favorites.IsOpen() {
		v.favorites.Disabled = len(s.Favorites) == 0
		v.favorites.Why = "Star a search to keep it here"
		v.favorites.SetItems(widget.Labels(s.Favorites...))
	}

	var parts []string
	for _, a := range s.Answers {
		switch a.Phase {
		case PhaseWorking:
			parts = append(parts, a.Name+": searching…")
		case PhaseFailed:
			parts = append(parts, a.Name+": "+a.Problem)
		default:
			parts = append(parts, a.Name+": "+plural(a.Count, "result", "results"))
		}
	}
	v.answers.Text = strings.Join(parts, " · ")
	v.says.Text = s.Says

	v.busy.SetOpen(s.Running, u)
	empty := ""
	switch {
	case !s.HasSites:
		empty = "Veil comes with no search sites. Import a file of them, such as one a friend shared from their Veil, or add one by its address."
	case len(s.Titles) > 0 || s.Says != "":
	case s.Running:
		empty = "Searching through the VPN…"
	case len(s.Answers) > 0:
		empty = "Nothing found for “" + s.Words + "”."
	default:
		empty = "Veil asks your search sites through the VPN. It keeps no list of what you search for, only the searches you star."
	}
	if empty != "" {
		// Otherwise the words stay while the fold shuts over them.
		v.empty.Text = empty
	}
	v.emptyFold.SetOpen(empty != "", u)
	v.get.SetOpen(!s.HasSites, u)

	titles := map[string][]SearchTitle{}
	for _, t := range s.Titles {
		titles[t.Fold] = append(titles[t.Fold], t)
	}
	syncTitles(v.main, v.tab, titles[""], u)
	for fold, g := range v.groups() {
		g.show(titles[fold], u)
	}
	u.Invalidate()
}

func newTitleList() *widget.List {
	l := widget.NewList()
	l.NoHover = true
	return l
}

func syncTitles(l *widget.List, tab string, titles []SearchTitle, u *gunim.UI) {
	widget.Sync(l, u, titles, func(t SearchTitle) widget.Key { return widget.Key(t.Key) }, func(t SearchTitle) *titleCard { return newTitleCard(tab, t) }, (*titleCard).set)
}

// titleGroup is titles tucked away behind a line that says how many. They
// are built once they are asked for.
type titleGroup struct {
	*widget.Flex
	tab    string
	name   string
	head   *widget.Fold
	link   *widget.Link
	fold   *widget.Fold
	list   *widget.List
	titles []SearchTitle
}

func newTitleGroup(tab, name string) *titleGroup {
	g := &titleGroup{tab: tab, name: name, link: widget.NewLink(""), list: newTitleList()}
	g.fold = widget.NewFold(g.list, false)
	g.link.OnClick = func(u *gunim.UI) gunim.Intent {
		g.fold.SetOpen(!g.fold.Open(), u)
		g.show(g.titles, u)
		return nil
	}
	g.head = widget.NewFold(g.link, false)
	g.Flex = widget.Column(g.head, g.fold)
	g.Flex.Cross, g.Flex.PartGaps = widget.CrossStretch, true
	g.Flex.Align(g.head, widget.CrossStart)
	return g
}

func (g *titleGroup) show(titles []SearchTitle, u *gunim.UI) {
	g.titles = titles
	g.head.SetOpen(len(titles) > 0, u)
	g.link.Icon, g.link.Text = icon.ChevronRight, g.name+": "+plural(len(titles), "title", "titles")
	if g.fold.Open() {
		g.link.Icon = icon.ChevronDown
		syncTitles(g.list, g.tab, titles, u)
	} else {
		syncTitles(g.list, g.tab, nil, u)
	}
	u.Invalidate()
}

// titleCard is one title with the copies to choose from.
type titleCard struct {
	*widget.Card
	tab   string
	label *widget.Label
	why   *widget.Label
	whyIn *widget.Fold
	lines *widget.List
	more  *widget.Link
	moreF *widget.Fold
	fold  *widget.Fold
	rest  *widget.List
	copys []SearchCopy
}

func newTitleCard(tab string, t SearchTitle) *titleCard {
	c := &titleCard{tab: tab, label: widget.NewLabel(""), why: widget.NewLabel(""), lines: newTitleList(), rest: newTitleList(), more: widget.NewLink("")}
	c.label.MaxLines, c.label.Size = 2, widget.HeadingSize
	c.why.Size, c.why.Color, c.why.Fades = smallText, faintInk, true
	c.whyIn = widget.NewFold(c.why, false)
	c.more.Size = smallText
	c.fold = widget.NewFold(c.rest, false)
	c.more.OnClick = func(u *gunim.UI) gunim.Intent {
		c.fold.SetOpen(!c.fold.Open(), u)
		c.showRest(u)
		return nil
	}
	c.moreF = widget.NewFold(c.more, false)
	col := widget.Column(c.label, c.whyIn, c.lines, c.moreF, c.fold)
	col.Cross, col.PartGaps = widget.CrossStretch, true
	col.Align(c.moreF, widget.CrossStart)
	c.Card = widget.NewCard(col)
	c.set(t, nil)
	return c
}

func (c *titleCard) set(t SearchTitle, u *gunim.UI) {
	c.label.Text = t.Label
	if t.Why != "" {
		c.why.Text = strings.ToUpper(t.Why[:1]) + t.Why[1:] + "."
	}
	c.whyIn.SetOpen(t.Why != "", u)
	syncCopies(c.lines, c.tab, t.Lines, u)
	c.copys = t.Rest
	c.showRest(u)
}

func (c *titleCard) showRest(u *gunim.UI) {
	c.moreF.SetOpen(len(c.copys) > 0, u)
	if c.fold.Open() {
		c.more.Text = "Show fewer"
		syncCopies(c.rest, c.tab, c.copys, u)
		return
	}
	c.more.Text = plural(len(c.copys), "more copy", "more copies")
	syncCopies(c.rest, c.tab, nil, u)
}

func syncCopies(l *widget.List, tab string, copies []SearchCopy, u *gunim.UI) {
	widget.Sync(l, u, copies, func(c SearchCopy) widget.Key { return widget.Key(c.Hash) }, func(c SearchCopy) *copyLine { return newCopyLine(tab, c) }, (*copyLine).set)
}

// copyLine is one torrent: what it is, and a button to download it.
type copyLine struct {
	*widget.Pad
	hash   string
	tag    *widget.Badge
	head   *widget.Label
	name   *widget.Label
	detail *widget.Label
	get    *widget.Button
}

func newCopyLine(tab string, c SearchCopy) *copyLine {
	l := &copyLine{tag: widget.NewBadge("x"), head: widget.NewLabel(""), name: widget.NewLabel(""), detail: widget.NewLabel("")}
	l.head.Features, l.head.MaxLines = "tnum", 1
	l.detail.Size, l.detail.Color, l.detail.MaxLines = smallText, faintInk, 2
	l.name.Size, l.name.MaxLines = smallText, 3
	l.head.Fades, l.detail.Fades = true, true
	top := widget.Row(l.head, l.tag)
	top.Cross, top.PartGaps = widget.CrossCenter, true
	words := widget.Column(top, l.name, l.detail)
	words.Cross = widget.CrossStretch
	l.get = widget.NewButton("Download")
	l.get.Icon, l.get.Small = icon.Download, true
	l.get.OnClick = func(*gunim.UI) gunim.Intent { return GetHit{Tab: tab, Hash: l.hash} }
	row := widget.Row(words, l.get).Grow(words, 1)
	row.Cross = widget.CrossCenter
	l.Pad = widget.NewPad(row)
	l.Pad.Padding = theme.Fixed(geom.Insets{Top: 5, Bottom: 5})
	l.set(c, nil)
	return l
}

func (l *copyLine) set(c SearchCopy, u *gunim.UI) {
	l.hash = c.Hash
	if c.Tag != "" {
		l.tag.Text = c.Tag
	}
	l.tag.Ink = faintInk
	if c.Good {
		l.tag.Ink = goodInk
	}
	l.tag.SetHidden(c.Tag == "", u)
	l.head.Text = c.Head
	l.name.Text = c.Name
	l.detail.Text = "Found on " + c.Sites
	if c.Detail != "" {
		l.detail.Text = c.Detail + " · found on " + c.Sites
	}
	l.get.Label, l.get.Icon, l.get.Disabled, l.get.Why = "Download", icon.Download, c.InVeil, ""
	if c.InVeil {
		l.get.Label, l.get.Icon, l.get.Why = "In Veil", icon.Check, "It is in your downloads already"
	}
}

// sitesView lists the search sites.
type sitesView struct {
	*widget.Flex
	list  *widget.List
	empty *widget.Fold
	share *widget.Button
	uhd   *widget.Checkbox
	mp3   *widget.Checkbox
}

func newSites() *sitesView {
	v := &sitesView{}
	title := widget.NewLabel("Search sites")
	title.Size = titleText
	about := widget.NewLabel("Veil sends the words you search for to each site that is on, through the VPN only. The sites are saved encrypted with your other settings.")
	about.Color, about.LineHeight = faintInk, 20

	none := widget.NewLabel("There are none yet. Import a file of them, such as one a friend shared from their Veil, or add one by its address.")
	none.Color = faintInk
	v.empty = widget.NewFold(none, true)
	v.list = newTitleList()
	listCol := widget.Column(v.empty, v.list)
	listCol.Cross, listCol.PartGaps = widget.CrossStretch, true
	scroll := widget.NewScroll(listCol)

	imp := primary("Import from a file…", icon.FileInput, ImportSites{})
	v.share = plain("Share with a friend…", icon.Share2, AskSecret{Kind: askShare})
	add := plain("Add a site…", icon.Plus, EditSite{})
	buttons := widget.Row(imp, add, v.share)
	v.uhd = widget.NewCheckbox("Recommend 4K copies first")
	v.uhd.Detail = "Without it, Veil recommends 1080p first: far smaller files that more people share."
	v.uhd.OnChange = func(on bool, _ *gunim.UI) gunim.Intent { return Prefer4K{On: on} }
	v.mp3 = widget.NewCheckbox("Recommend MP3 before FLAC")
	v.mp3.Detail = "Without it, Veil recommends FLAC first for music: it keeps all of the CD's sound, in files about three times as large."
	v.mp3.OnChange = func(on bool, _ *gunim.UI) gunim.Intent { return PreferMP3{On: on} }

	col := widget.Column(title, about, buttons, scroll, widget.NewDivider(), v.uhd, v.mp3).Grow(scroll, 1)
	col.Cross = widget.CrossStretch
	v.Flex = widget.Column(widget.NewPad(widget.NewSized(col, 620, 0)))
	v.Flex.Cross = widget.CrossCenter
	v.Flex.Grow(v.Flex.Children()[0], 1)
	return v
}

func (v *sitesView) show(s SitesState, u *gunim.UI) {
	v.empty.SetOpen(len(s.Sites) == 0, u)
	v.share.Disabled, v.share.Why = len(s.Sites) == 0, "Add a site first"
	v.uhd.SetChecked(s.Prefer4K, u)
	v.mp3.SetChecked(s.PreferMP3, u)
	widget.Sync(v.list, u, s.Sites, func(x search.Source) widget.Key { return widget.Key(strings.ToLower(x.Name)) }, newSiteLine, (*siteLine).set)
	u.Invalidate()
}

type siteLine struct {
	*widget.Flex
	on   *widget.Switch
	host *widget.Label
}

func newSiteLine(s search.Source) *siteLine {
	l := &siteLine{on: widget.NewSwitch(s.Name), host: widget.NewLabel("")}
	l.on.OnChange = func(on bool, _ *gunim.UI) gunim.Intent { return SwitchSite{Name: s.Name, On: on} }
	l.host.Size, l.host.Color, l.host.MaxLines = smallText, faintInk, 1
	change := widget.NewIconButton(icon.Pencil, "Change "+s.Name)
	change.OnClick = widget.Sends(EditSite{Name: s.Name})
	remove := widget.NewIconButton(icon.Trash2, "Remove "+s.Name)
	remove.OnClick = widget.Sends(RemoveSite{Name: s.Name})
	spacer := widget.NewSpacer()
	l.Flex = widget.Row(l.on, spacer, l.host, change, remove).Grow(spacer, 1)
	l.Flex.Cross = widget.CrossCenter
	l.set(s, nil)
	return l
}

func (l *siteLine) set(s search.Source, u *gunim.UI) {
	l.on.SetChecked(!s.Off, u)
	l.host.Text = s.Host()
	switch s.For {
	case search.ForVideo:
		l.host.Text += " · films and shows only"
	case search.ForMusic:
		l.host.Text += " · music only"
	}
}

// buildImport shows which addresses a file would have Veil ask, before
// anything is added.
func buildImport(s ImportState) *widget.Dialog {
	d := widget.NewDialog("Add " + plural(len(s.Sites), "search site", "search sites") + "?")
	d.Icon = icon.Globe
	says := widget.NewLabel("Veil will send the words you search for to these addresses, through the VPN. Add them only if you trust whoever gave you the file.")
	says.LineHeight = 20
	parts := []gunim.Node{says}
	for _, x := range s.Sites {
		name, host := widget.NewLabel(x.Name), widget.NewLabel(x.Host())
		if slices.ContainsFunc(s.Replaces, func(r string) bool { return strings.EqualFold(r, x.Name) }) {
			host.Text += " · replaces the one you have"
		}
		host.Size, host.Color = smallText, faintInk
		parts = append(parts, widget.Column(name, host))
	}
	body := widget.Column(parts...)
	body.Cross = widget.CrossStretch
	d.Body = body
	d.Width = 520
	d.SetButtons("Add", "Cancel")
	d.OnAccept = widget.Sends(ImportAccept{ID: s.ID})
	d.OnDismiss = widget.Sends(ImportCancel{ID: s.ID})
	return d
}
