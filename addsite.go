package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/search"
)

// Adding a search site by hand, and changing one. The user gives its name
// and address; Veil asks it for a word through the VPN, and works out from
// the answer where the torrents are. Nothing is saved until Save.

// SiteState is what the dialog of one site shows.
type SiteState struct {
	ID int
	// Old is the name of the site being changed, or "" for a new one, and
	// Taken the names the other sites have.
	Old   string
	Taken []string
	Site  search.Source
	// Trying says the site is being asked, and Tries counts what came of
	// it: the dialog takes Site's fields over as it goes up.
	Trying bool
	Tries  int
	// Says is what came of it, and Failed whether that is bad. Samples are
	// some of the torrents found, and Names what each holds.
	Says    string
	Failed  bool
	Samples []string
	Names   []string
}

// siteEdit is the open dialog, or has no ID.
type siteEdit struct {
	SiteState
	stop context.CancelFunc
}

type (
	// EditSite opens the dialog for a site, or for a new one with "".
	EditSite struct{ Name string }
	TrySite  struct {
		ID    int
		Site  search.Source
		Words string
	}
	SaveSite struct {
		ID   int
		Site search.Source
	}
	SiteCancel struct{ ID int }
)

func init() {
	gunim.RegisterType[SiteState]("veil.site")
	gunim.RegisterType[EditSite]("veil.editsite")
	gunim.RegisterType[TrySite]("veil.trysite")
	gunim.RegisterType[SaveSite]("veil.savesite")
	gunim.RegisterType[SiteCancel]("veil.sitecancel")
}

func registerSite(w *gunim.Window) { gunim.RegisterView(w, "site", buildSite, showSite) }

func siteID(id int) gunim.ID { return gunim.ID(fmt.Sprintf("site-%d", id)) }

func (a *app) editSite(name string) {
	if a.locked || a.editing.ID != 0 || !a.hasWindow() {
		return
	}
	s := SiteState{}
	for _, x := range a.s.Sites {
		if name != "" && strings.EqualFold(x.Name, name) {
			s.Old, s.Site = x.Name, x
		} else {
			s.Taken = append(s.Taken, x.Name)
		}
	}
	if name != "" && s.Old == "" {
		return
	}
	if s.Old == "" && len(a.s.Sites) >= search.MaxSources {
		a.notice = fmt.Sprintf("Veil keeps at most %d search sites.", search.MaxSources)
		return
	}
	a.notice = ""
	a.siteSeq++
	s.ID = a.siteSeq
	a.editing = siteEdit{SiteState: s}
	a.openDialog(siteID(s.ID), "site", s)
}

// endEdit forgets the open dialog of a site, and stops asking it.
func (a *app) endEdit() {
	if a.editing.stop != nil {
		a.editing.stop()
	}
	a.editing = siteEdit{}
}

// showEdit shows the open dialog again.
func (a *app) showEdit() {
	id := siteID(a.editing.ID)
	if c, ok := a.dialogs[id]; ok {
		_ = c.Update(id, a.editing.SiteState)
	}
}

// trySite asks a site, off serve's goroutine.
func (a *app) trySite(in TrySite) {
	e := &a.editing
	if e.ID == 0 || e.ID != in.ID || e.Trying {
		return
	}
	e.Site = in.Site
	e.Says, e.Failed, e.Samples, e.Names = "", false, nil, nil
	if a.tun == nil || a.web == nil {
		e.Tries++
		e.Says, e.Failed = "The VPN is off, and Veil asks sites only through it. Turn it on, then try again.", true
		a.showEdit()
		return
	}
	ctx, stop := context.WithCancel(a.ctx)
	e.Trying, e.stop = true, stop
	a.showEdit()
	web, id := a.web, e.ID
	go func() {
		t, err := search.Try(ctx, web, in.Site, in.Words)
		a.post(func(a *app) {
			stop()
			if a.editing.ID != id {
				return
			}
			a.editing.tried(t, err)
			a.showEdit()
		})
	}()
}

// tried notes what came of trying the site.
func (e *siteEdit) tried(t search.Trial, err error) {
	e.Trying, e.stop = false, nil
	e.Tries++
	e.Site, e.Names = t.Source, t.Names
	if err != nil {
		why := err.Error()
		if errors.Is(err, context.Canceled) {
			why = "the VPN went off"
		}
		e.Says, e.Failed = "That didn't work: "+strings.TrimSuffix(why, ".")+".", true
		return
	}
	e.Says = "It works: " + plural(len(t.Hits), "torrent", "torrents") + " found."
	for _, h := range t.Hits[:min(len(t.Hits), 3)] {
		line := h.Name + " · " + plural(h.Seeders, "seeder", "seeders")
		if h.Size > 0 {
			line += " · " + size(h.Size)
		}
		e.Samples = append(e.Samples, line)
	}
}

// saveSite adds the dialog's site, or puts it in the old one's place.
func (a *app) saveSite(in SaveSite) {
	old := a.editing.Old
	if a.editing.ID == 0 || a.editing.ID != in.ID {
		return
	}
	a.endEdit()
	s := in.Site
	if err := s.Check(); err != nil {
		a.notice = "Nothing was saved: " + err.Error() + "."
		return
	}
	sites := slices.Clone(a.s.Sites)
	at := -1
	if old != "" {
		at = search.Index(sites, old)
	}
	if other := search.Index(sites, s.Name); other >= 0 && other != at {
		a.notice = "Nothing was saved: you have a site named " + sites[other].Name + " already."
		return
	}
	if at >= 0 {
		s.Off = sites[at].Off
		sites[at] = s
		a.notice = s.Name + " is changed."
	} else {
		s.Off = false
		sites = append(sites, s)
		a.notice = s.Name + " is added to your search sites."
	}
	a.s.Sites = sites
	a.sitesChanged()
}

// The dialog.

// siteParts are the open dialogs' parts. Only the UI goroutine touches it.
var siteParts = map[*widget.Dialog]*siteDialog{}

// siteDialog is the dialog's words and fields. It tells the dialog of the
// fields, so it opens with the first focused and Tab goes through them.
type siteDialog struct {
	*widget.Flex
	state                SiteState
	name, address, words *widget.TextField
	try                  *widget.Button
	busy                 *widget.Fold
	says, found          *widget.Label
	saysF, foundF        *widget.Fold
	more                 *widget.Section
	// use is what the site is asked for, one of siteUses.
	use    *widget.Dropdown
	holds  *widget.Label
	holdsF *widget.Fold
	// fields are the places in the answer, in the order of siteFields.
	fields []*widget.TextField
	tries  int
}

// siteUses are what a site can be asked for.
var siteUses = []struct{ label, is string }{
	{"Films, shows and music", ""}, {"Films and shows only", search.ForVideo}, {"Music only", search.ForMusic},
}

// siteFields are the places in an answer the user can fill in by hand.
var siteFields = []struct {
	label, hint string
	of          func(s *search.Source) *string
}{
	{"List of torrents", "Empty if the answer is the list itself", func(s *search.Source) *string { return &s.Results }},
	{"Name", "Needed", func(s *search.Source) *string { return &s.Fields.Name }},
	{"Infohash", "Needed, unless there is a magnet link", func(s *search.Source) *string { return &s.Fields.Hash }},
	{"Magnet link", "Optional with an infohash", func(s *search.Source) *string { return &s.Fields.Magnet }},
	{"Seeders", "Needed", func(s *search.Source) *string { return &s.Fields.Seeders }},
	{"Leechers", "Optional", func(s *search.Source) *string { return &s.Fields.Leechers }},
	{"Size in bytes", "Optional", func(s *search.Source) *string { return &s.Fields.Size }},
}

// Focusables is what Tab goes through.
func (v *siteDialog) Focusables() []gunim.Node {
	out := []gunim.Node{v.name, v.address, v.words, v.try, v.use}
	if v.more.Open() {
		for _, f := range v.fields {
			out = append(out, f)
		}
	}
	return out
}

// source is the site as the fields say, its address made ready to ask.
func (v *siteDialog) source() search.Source {
	s := search.Source{Name: strings.TrimSpace(v.name.Text()),
		URL: search.TidyAddress(v.address.Text(), strings.TrimSpace(v.words.Text())), For: siteUses[v.use.Selected()].is}
	for i, f := range siteFields {
		*f.of(&s) = strings.TrimSpace(v.fields[i].Text())
	}
	return s
}

// check says what stands in the way of saving, or "".
func (v *siteDialog) check() string {
	s := v.source()
	switch {
	case s.Name == "":
		return "Give the site a name."
	case slices.ContainsFunc(v.state.Taken, func(n string) bool { return strings.EqualFold(n, s.Name) }):
		return "You have a site with that name already."
	}
	if err := s.CheckAddress(); err != nil {
		return sentence(err)
	}
	if f := s.Fields; f.Name == "" || f.Seeders == "" || f.Hash == "" && f.Magnet == "" {
		return "Press Try it first, so Veil can learn to read the site's answer."
	}
	if err := s.Check(); err != nil {
		return sentence(err)
	}
	return ""
}

// sentence makes a sentence of err.
func sentence(err error) string {
	s := err.Error()
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

func buildSite(s SiteState) *widget.Dialog {
	title, ok := "Add a search site", "Add"
	if s.Old != "" {
		title, ok = "Change “"+s.Old+"”", "Save"
	}
	d := widget.NewDialog(title)
	d.Icon = icon.Globe
	about := widget.NewLabel("Veil can use a site that answers searches as JSON, which is data for programs. Many have an address for that, often called their API. A site with web pages only won't work.\n\nWrite {query} where the search words go, or paste the address of a search for the word you try it with.")
	about.Color, about.LineHeight = faintInk, 20

	v := &siteDialog{state: s}
	field := func(hint, text string) *widget.TextField {
		f := widget.NewTextField()
		f.Placeholder = hint
		f.SetText(text, nil)
		return f
	}
	v.name = field("What to call it", s.Site.Name)
	v.address = field("https://search.example/api?q={query}", s.Site.URL)
	v.words = field("", "ubuntu")
	v.try = widget.NewButton("Try it")
	v.try.Icon = icon.ScanSearch
	v.try.OnClick = func(u *gunim.UI) gunim.Intent { return v.ask(u) }
	onEnter := func(_ string, u *gunim.UI) gunim.Intent { return v.ask(u) }
	v.address.OnCommit, v.words.OnCommit = onEnter, onEnter
	tryRow := widget.Row(v.words, v.try).Grow(v.words, 1)
	tryRow.Cross = widget.CrossCenter
	var uses []string
	at := 0
	for i, x := range siteUses {
		uses = append(uses, x.label)
		if x.is == s.Site.For {
			at = i
		}
	}
	v.use = widget.NewDropdown(widget.Labels(uses...))
	v.use.Label = "Use it for"
	v.use.SetSelected(at, nil)
	form := widget.NewForm()
	form.Add("Name", v.name).Add("Address", v.address).Add("Try it with", tryRow).Add("Use it for", v.use)

	bar := widget.NewProgressBar()
	bar.Indeterminate = true
	v.busy = widget.NewFold(bar, false)
	v.says = widget.NewLabel("")
	v.says.LineHeight, v.says.Fades = 20, true
	v.saysF = widget.NewFold(v.says, false)
	v.found = widget.NewLabel("")
	v.found.Size, v.found.Color, v.found.LineHeight = smallText, faintInk, 18
	v.foundF = widget.NewFold(v.found, false)

	parts := widget.NewForm()
	for _, f := range siteFields {
		t := field(f.hint, *f.of(&s.Site))
		v.fields = append(v.fields, t)
		parts.Add(f.label, t)
	}
	how := widget.NewLabel("Veil fills these in when you try the site. Each is the name the site gives that part of its answer, with dots between names inside each other, as in data.items.")
	how.Size, how.Color, how.LineHeight = smallText, faintInk, 18
	v.holds = widget.NewLabel("")
	v.holds.Size, v.holds.Color, v.holds.LineHeight = smallText, faintInk, 18
	v.holdsF = widget.NewFold(v.holds, false)
	partsCol := widget.Column(how, v.holdsF, parts)
	partsCol.Cross, partsCol.PartGaps = widget.CrossStretch, true
	v.more = widget.NewSection("How Veil reads the answer", partsCol, false)

	v.Flex = widget.Column(about, form, v.busy, v.saysF, v.foundF, v.more)
	v.Flex.Cross, v.Flex.PartGaps = widget.CrossStretch, true
	d.Body = v
	d.Width = 600
	d.GrowDown = true
	d.SetButtons(ok, "Cancel")
	d.Check = v.check
	d.OnAccept = func(*gunim.UI) gunim.Intent {
		delete(siteParts, d)
		return SaveSite{ID: s.ID, Site: v.source()}
	}
	d.OnDismiss = func(*gunim.UI) gunim.Intent {
		delete(siteParts, d)
		return SiteCancel{ID: s.ID}
	}
	siteParts[d] = v
	return d
}

// ask has the application try the site.
func (v *siteDialog) ask(u *gunim.UI) gunim.Intent {
	if v.state.Trying {
		return nil
	}
	s := v.source()
	words := strings.TrimSpace(v.words.Text())
	err := s.CheckAddress()
	switch {
	case strings.TrimSpace(v.address.Text()) == "":
		v.tell("Type the site's address first.", true, u)
	case words == "":
		v.tell("Type a word to try it with.", true, u)
	case err != nil:
		v.tell(sentence(err), true, u)
	default:
		v.address.SetText(s.URL, u)
		return TrySite{ID: v.state.ID, Site: s, Words: words}
	}
	return nil
}

func (v *siteDialog) tell(says string, bad bool, u *gunim.UI) {
	if says != "" {
		v.says.Text, v.says.Color = says, goodInk
		if bad {
			v.says.Color = badInk
		}
	}
	v.saysF.SetOpen(says != "", u)
	if bad || says == "" {
		v.foundF.SetOpen(false, u)
	}
	u.Invalidate()
}

func showSite(d *widget.Dialog, s SiteState, u *gunim.UI) {
	v := siteParts[d]
	if v == nil {
		return
	}
	v.state = s
	v.busy.SetOpen(s.Trying, u)
	v.try.Disabled, v.try.Why = s.Trying, "Waiting for the site"
	if s.Trying {
		v.tell("", false, u)
		return
	}
	if s.Tries == v.tries {
		return
	}
	v.tries = s.Tries
	v.tell(s.Says, s.Failed, u)
	if len(s.Samples) > 0 {
		v.found.Text = strings.Join(s.Samples, "\n")
		v.foundF.SetOpen(true, u)
	}
	for i, f := range siteFields {
		v.fields[i].SetText(*f.of(&s.Site), u)
	}
	if len(s.Names) > 0 {
		v.holds.Text = "Each torrent in the answer has: " + strings.Join(s.Names[:min(len(s.Names), 30)], ", ")
	}
	v.holdsF.SetOpen(len(s.Names) > 0, u)
	if s.Failed && len(s.Names) > 0 {
		// The user can fill in by hand what Veil couldn't tell.
		v.more.SetOpen(true, u)
	}
	u.Invalidate()
}
