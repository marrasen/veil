package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/paint"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/settings"
)

// notesView is the notes page: the lists to pick from, and the notes of the
// one picked.
type notesView struct {
	*widget.Flex
	lists *widget.Wrap
	// picks are the lists' buttons, by ID.
	picks  map[int]*widget.Button
	add    *noteAdder
	hide   *widget.Checkbox
	more   *widget.MenuButton
	list   *widget.List
	none   *widget.Label
	noneF  *widget.Fold
	first  *widget.Fold
	tools  *widget.Fold
	reveal *widget.Link
	hidden *widget.Fold
	// cur is the list shown.
	cur int
}

func newNotes() *notesView {
	v := &notesView{picks: map[int]*widget.Button{}}
	title := widget.NewLabel("Notes")
	title.Size = titleText
	fresh := plain("New list…", icon.ListPlus, AskNote{Kind: noteNewList})
	head := widget.Row(title, fresh).Grow(title, 1)
	head.Cross = widget.CrossCenter

	about := widget.NewLabel("Keep what you want to look for later, such as a film that isn't out yet, with the words to search for. Make a list for each kind, such as Films or Music.\n\nNotes are saved encrypted with your other settings, with your PIN or password too if you have set one.")
	about.Color, about.LineHeight = faintInk, 20
	start := primary("Make the first list…", icon.ListPlus, AskNote{Kind: noteNewList})
	firstCol := widget.Column(about, widget.Row(start))
	firstCol.Cross = widget.CrossStretch
	v.first = widget.NewFold(firstCol, false)

	v.lists = widget.NewWrap()
	v.hide = widget.NewCheckbox("Hide ticked")
	v.hide.OnChange = func(on bool, _ *gunim.UI) gunim.Intent { return HideTicked{List: v.cur, On: on} }
	v.more = widget.NewMenuButton("", nil)
	v.more.Icon, v.more.Tooltip = icon.Ellipsis, "Change or delete this list"
	v.more.OnPick = func(i int, _ *gunim.UI) gunim.Intent {
		switch i {
		case 0:
			return AskNote{Kind: noteRenameList, List: v.cur}
		case 1:
			return DeleteTicked{List: v.cur}
		}
		return AskNote{Kind: noteDeleteList, List: v.cur}
	}
	v.add = newNoteAdder(func() int { return v.cur })
	spacer := widget.NewSpacer()
	options := widget.Row(v.hide, spacer, v.more).Grow(spacer, 1)
	options.Cross = widget.CrossCenter
	toolCol := widget.Column(v.lists, v.add, options)
	toolCol.Cross = widget.CrossStretch
	v.tools = widget.NewFold(toolCol, false)

	v.none = widget.NewLabel("")
	v.none.Color, v.none.Align, v.none.Fades = faintInk, 1, true
	v.noneF = widget.NewFold(widget.NewPad(v.none), false)
	v.list = newTitleList()
	v.reveal = widget.NewLink("")
	v.reveal.Size, v.reveal.Icon = smallText, icon.Eye
	v.reveal.OnClick = func(*gunim.UI) gunim.Intent { return HideTicked{List: v.cur} }
	v.hidden = widget.NewFold(widget.Row(v.reveal), false)
	body := widget.Column(v.noneF, v.list, v.hidden)
	body.Cross, body.PartGaps = widget.CrossStretch, true
	scroll := widget.NewScroll(body)
	scroll.Gutter = true

	col := widget.Column(head, v.first, v.tools, scroll).Grow(scroll, 1)
	col.Cross, col.PartGaps = widget.CrossStretch, true
	v.Flex = widget.Column(widget.NewPad(widget.NewSized(col, 760, 0)))
	v.Flex.Cross = widget.CrossCenter
	v.Flex.Grow(v.Flex.Children()[0], 1)
	return v
}

func (v *notesView) show(s NotesState, u *gunim.UI) {
	v.first.SetOpen(len(s.Lists) == 0, u)
	v.tools.SetOpen(len(s.Lists) > 0, u)
	v.showLists(s, u)
	v.cur = s.List
	v.hide.SetChecked(s.HideDone, u)
	if !v.more.IsOpen() {
		v.more.SetItems([]widget.MenuItem{
			{Label: "Change the list…", Icon: icon.Pencil},
			{Label: "Delete " + plural(s.Done, "ticked note", "ticked notes"), Icon: icon.ListX, Disabled: s.Done == 0, Break: true},
			{Label: "Delete the list…", Icon: icon.Trash2, Danger: true},
		})
	}

	hidden := 0
	if s.HideDone {
		hidden = s.Done
	}
	says := ""
	switch {
	case s.List == 0 || len(s.Notes) > 0:
	case hidden > 0:
		says = "Every note in this list is ticked."
	default:
		says = "Nothing here yet. Type a note above and press Enter."
	}
	if says != "" {
		// Otherwise the words stay while the fold shuts over them.
		v.none.Text = says
	}
	v.noneF.SetOpen(says != "", u)
	if hidden > 0 {
		v.reveal.Text = "Show " + plural(hidden, "ticked note", "ticked notes")
	}
	v.hidden.SetOpen(hidden > 0, u)
	widget.Sync(v.list, u, s.Notes, func(n settings.Note) widget.Key { return widget.Key(fmt.Sprint(n.ID)) }, newNoteLine, (*noteLine).set)
	u.Invalidate()
}

// showLists shows a button for each list. New ones come last, so the rest
// stay where they are.
func (v *notesView) showLists(s NotesState, u *gunim.UI) {
	for id, b := range v.picks {
		if !slices.ContainsFunc(s.Lists, func(l NoteTab) bool { return l.ID == id }) {
			delete(v.picks, id)
			u.Remove(b)
		}
	}
	for _, l := range s.Lists {
		b := v.picks[l.ID]
		if b == nil {
			b = widget.NewButton("")
			b.OnClick = widget.Sends(PickNoteList{List: l.ID})
			v.picks[l.ID] = b
			u.Insert(v.lists, b)
		}
		b.Label, b.Active, b.Icon = l.Name, l.ID == s.List, nil
		if l.Music {
			b.Icon = icon.Music
		}
		if l.Open > 0 {
			b.Label += fmt.Sprintf(" · %d", l.Open)
		}
	}
}

// noteAdder is the fields that add a note: side by side, or on two lines
// where there is little room.
type noteAdder struct {
	text, words *widget.TextField
	add         *widget.Button
}

func newNoteAdder(list func() int) *noteAdder {
	r := &noteAdder{text: widget.NewTextField(), words: widget.NewTextField()}
	send := func(u *gunim.UI) gunim.Intent {
		in := AddNote{List: list(), Text: r.text.Text(), Search: r.words.Text()}
		if strings.TrimSpace(in.Text) == "" {
			// The search words alone are a note too.
			in.Text = in.Search
		}
		if strings.TrimSpace(in.Text) == "" {
			return nil
		}
		r.text.SetText("", u)
		r.words.SetText("", u)
		u.Focus(r.text)
		return in
	}
	enter := func(_ string, u *gunim.UI) gunim.Intent { return send(u) }
	r.text.Placeholder, r.text.Icon = "Add a note", icon.Plus
	r.words.Placeholder, r.words.Icon = "Search words, if not the same", icon.Search
	r.text.OnCommit, r.words.OnCommit = enter, enter
	r.add = widget.NewButton("Add")
	r.add.Kind, r.add.OnClick = widget.ButtonPrimary, send
	return r
}

// Children implements [gunim.Composite].
func (r *noteAdder) Children() []gunim.Node { return []gunim.Node{r.text, r.words, r.add} }

// Layout implements [gunim.Node].
func (r *noteAdder) Layout(c gunim.Constraints, f gunim.Frame, kids gunim.Children) geom.Size {
	w, gap := c.Max.W, widget.Gap.Get(f.Theme)
	text, words, add := kids.At(0), kids.At(1), kids.At(2)
	wide := func(x float32) gunim.Constraints {
		x = max(x, 0)
		return gunim.Constraints{Min: geom.Sz(x, 0), Max: geom.Sz(x, c.Max.H)}
	}
	b := add.Layout(gunim.Loose(geom.Sz(w, c.Max.H)))
	rest := w - b.W - gap
	if w < 560 {
		t := text.Layout(wide(w))
		s := words.Layout(wide(rest))
		h := max(s.H, b.H)
		y := t.H + gap
		text.Place(geom.Point{})
		words.Place(geom.Pt(0, y+(h-s.H)/2))
		add.Place(geom.Pt(w-b.W, y+(h-b.H)/2))
		return c.Constrain(geom.Sz(w, y+h))
	}
	first := (rest - gap) * 0.55
	t, s := text.Layout(wide(first)), words.Layout(wide(rest-gap-first))
	h := max(t.H, s.H, b.H)
	text.Place(geom.Pt(0, (h-t.H)/2))
	words.Place(geom.Pt(first+gap, (h-s.H)/2))
	add.Place(geom.Pt(w-b.W, (h-b.H)/2))
	return c.Constrain(geom.Sz(w, h))
}

// Paint implements [gunim.Node].
func (r *noteAdder) Paint(p *paint.Painter, _ gunim.Frame, _ geom.Size, kids gunim.Children) {
	for k := range kids.All {
		k.Paint(p)
	}
}

// noteLine is a note in the list.
type noteLine struct {
	*widget.Flex
	tick        *widget.Checkbox
	text, words *widget.Label
	wordsF      *widget.Fold
}

func newNoteLine(n settings.Note) *noteLine {
	l := &noteLine{tick: widget.NewCheckbox(""), text: widget.NewLabel(""), words: widget.NewLabel("")}
	l.tick.OnChange = func(on bool, _ *gunim.UI) gunim.Intent { return TickNote{Note: n.ID, On: on} }
	l.text.LineHeight, l.text.Fades, l.text.Selectable = 20, true, true
	l.words.Size, l.words.Color, l.words.MaxLines = smallText, faintInk, 2
	l.wordsF = widget.NewFold(l.words, n.Search != "")
	col := widget.Column(l.text, l.wordsF)
	col.Cross, col.PartGaps = widget.CrossStretch, true
	col.Gap = widget.IconGap
	find := widget.NewIconButton(icon.Search, "Search for this in a new tab")
	find.OnClick = widget.Sends(SearchNote{Note: n.ID})
	edit := widget.NewIconButton(icon.Pencil, "Change the note, or move it to another list")
	edit.OnClick = widget.Sends(AskNote{Kind: noteEdit, Note: n.ID})
	remove := widget.NewIconButton(icon.Trash2, "Delete the note")
	remove.OnClick = widget.Sends(DeleteNote{Note: n.ID})
	l.Flex = widget.Row(l.tick, col, find, edit, remove).Grow(col, 1)
	l.Flex.Cross = widget.CrossCenter
	l.set(n, nil)
	return l
}

func (l *noteLine) set(n settings.Note, u *gunim.UI) {
	l.tick.SetChecked(n.Done, u)
	l.tick.Tooltip = "Tick “" + n.Text + "”"
	l.text.Text, l.text.Color = n.Text, widget.Ink
	if n.Done {
		l.tick.Tooltip = "Untick “" + n.Text + "”"
		l.text.Color = faintInk
	}
	if n.Search != "" {
		l.words.Text = "Searches for: " + n.Search
	}
	if u != nil {
		l.wordsF.SetOpen(n.Search != "", u)
	}
}

// buildNote is the dialog that names or deletes a list, or changes a note.
func buildNote(s NoteDialog) *widget.Dialog {
	answer := NoteAnswer{ID: s.ID, List: s.List}
	var d *widget.Dialog
	form := widget.NewForm()
	field := func(label, text, hint string) *widget.TextField {
		f := widget.NewTextField()
		f.Placeholder = hint
		f.SetText(text, nil)
		form.Add(label, f)
		return f
	}
	switch s.Kind {
	case noteDeleteList:
		d = widget.NewDialog("Delete “" + s.Name + "”?")
		d.Danger = true
		says := widget.NewLabel("The list is empty.")
		if s.Count > 0 {
			says.Text = "The " + plural(s.Count, "note", "notes") + " in it go too, ticked or not. This can't be undone."
		}
		says.LineHeight = 20
		d.Body = says
		d.SetButtons("Delete", "Cancel")
		d.OnAccept = widget.Sends(answer)
	case noteEdit:
		d = widget.NewDialog("Change the note")
		d.Icon = icon.Pencil
		text := field("Note", s.Note.Text, "")
		words := field("Search for", s.Note.Search, "The note itself")
		var names []string
		at := 0
		for i, l := range s.Lists {
			names = append(names, l.Name)
			if l.ID == s.List {
				at = i
			}
		}
		list := widget.NewDropdown(widget.Labels(names...))
		list.Label, list.MaxWidth = "List", 320
		list.SetSelected(at, nil)
		form.Add("List", list)
		d.Body = &askBody{Flex: stretched(form), form: form}
		d.SetButtons("Save", "Cancel")
		d.Check = func() string {
			if strings.TrimSpace(text.Text()) == "" {
				return "Write something in the note."
			}
			return ""
		}
		d.OnAccept = func(*gunim.UI) gunim.Intent {
			answer.Text, answer.Search, answer.List = text.Text(), words.Text(), s.Lists[list.Selected()].ID
			return answer
		}
	default:
		title, ok := "New list", "Make the list"
		if s.Kind == noteRenameList {
			title, ok = "Change “"+s.Name+"”", "Save"
		}
		d = widget.NewDialog(title)
		d.Icon = icon.ListTodo
		name := field("Name", s.Name, "Such as Films or Music")
		kind := widget.NewSegmented()
		kind.SetItems(kindItems(), nil)
		if s.Music {
			kind.SetSelected(1, nil)
		}
		form.Add("Searches for", kind)
		d.Body = &askBody{Flex: stretched(form), form: form}
		d.SetButtons(ok, "Cancel")
		d.Check = func() string {
			n := tidyNote(name.Text(), maxListName)
			switch {
			case n == "":
				return "Give the list a name."
			case slices.ContainsFunc(s.Taken, func(t string) bool { return strings.EqualFold(t, n) }):
				return "You have a list with that name already."
			}
			return ""
		}
		d.OnAccept = func(*gunim.UI) gunim.Intent {
			answer.Name, answer.Music = name.Text(), kind.Selected() == 1
			return answer
		}
	}
	d.Width = 480
	d.OnDismiss = widget.Sends(NoteCancel{ID: s.ID})
	return d
}

func stretched(n gunim.Node) *widget.Flex {
	c := widget.Column(n)
	c.Cross = widget.CrossStretch
	return c
}
