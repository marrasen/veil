package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/gunimtest"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/search"
	"github.com/marrasen/veil/settings"
)

// notesApp has two lists, Films and Music, and saves nothing to disk.
func notesApp() *app {
	a := testApp()
	a.cold = true
	for _, name := range []string{"Films", "Music"} {
		a.noteAnswered(NoteDialog{Kind: noteNewList}, NoteAnswer{Name: name})
	}
	return a
}

// told is the lists, each with its notes, ticked ones with an x.
func told(a *app) string {
	var out []string
	for _, l := range a.s.Notes {
		s := l.Name + ":"
		for _, n := range l.Notes {
			s += " " + n.Text
			if n.Search != "" {
				s += "=" + n.Search
			}
			if n.Done {
				s += "x"
			}
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

func wantNotes(t *testing.T, a *app, want string) {
	t.Helper()
	if got := told(a); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestNotes(t *testing.T) {
	a := notesApp()
	films, music := a.s.Notes[0].ID, a.s.Notes[1].ID
	if a.noteList != music {
		t.Error("the new list isn't the one shown")
	}
	a.handle(PickNoteList{List: films})
	a.handle(AddNote{List: films, Text: "  Ferry "})
	a.handle(AddNote{List: films, Text: "Harbor", Search: "harbor 2027"})
	a.handle(AddNote{List: films, Text: "Same", Search: "Same"})
	a.handle(AddNote{List: films, Text: "  "})
	wantNotes(t, a, "Films: Same Harbor=harbor 2027 Ferry; Music:")

	before := a.notesState()
	harbor := a.s.Notes[0].Notes[1].ID
	a.handle(TickNote{Note: harbor, On: true})
	if before.Notes[1].Done {
		t.Error("what a window shows was written to")
	}
	if n := a.openNotes(); n != 2 {
		t.Errorf("%d open", n)
	}
	a.handle(HideTicked{List: films, On: true})
	if s := a.notesState(); len(s.Notes) != 2 || s.Done != 1 || !s.HideDone {
		t.Errorf("hidden: %+v", s)
	}
	a.handle(HideTicked{List: films})
	if s := a.notesState(); len(s.Notes) != 3 {
		t.Errorf("shown: %+v", s)
	}

	// Changing a note, and moving it to another list.
	edit := NoteDialog{Kind: noteEdit, List: films, Note: a.s.Notes[0].Notes[2]}
	a.noteAnswered(edit, NoteAnswer{Text: "Night ferry", Search: "ferry", List: music})
	wantNotes(t, a, "Films: Same Harbor=harbor 2027x; Music: Night ferry=ferry")
	a.noteAnswered(NoteDialog{Kind: noteRenameList, List: music}, NoteAnswer{Name: "films"})
	a.noteAnswered(NoteDialog{Kind: noteRenameList, List: music}, NoteAnswer{Name: "Boats"})
	a.handle(DeleteTicked{List: films})
	wantNotes(t, a, "Films: Same; Boats: Night ferry=ferry")

	a.handle(DeleteNote{Note: a.s.Notes[0].Notes[0].ID})
	a.noteAnswered(NoteDialog{Kind: noteDeleteList, List: films}, NoteAnswer{})
	wantNotes(t, a, "Boats: Night ferry=ferry")
	if a.notesState().List != music {
		t.Error("no list is shown after the one shown was deleted")
	}
	// An answer from a dialog that is gone changes nothing.
	a.handle(NoteAnswer{ID: 9, Name: "Late"})
	wantNotes(t, a, "Boats: Night ferry=ferry")
}

// A note's search opens in a tab of its own, and the same one again after.
func TestSearchNote(t *testing.T) {
	a := notesApp()
	a.s.Sites = []search.Source{{Name: "x"}}
	films := a.s.Notes[0].ID
	a.handle(OpenNotes{})
	a.handle(AddNote{List: films, Text: "Harbor", Search: "harbor 2027"})
	a.handle(AddNote{List: films, Text: "Ferry"})
	for range 2 {
		for _, n := range a.s.Notes[0].Notes {
			a.handle(SearchNote{Note: n.ID})
			if f := a.finds[a.lastTab]; f == nil || f.words != n.Words() {
				t.Errorf("%q: the tab in front is %q", n.Text, a.lastTab)
			}
		}
	}
	if len(a.finds) != 2 {
		t.Errorf("%d searches", len(a.finds))
	}
}

// The page follows its lists and notes, and its fields add a note.
func TestNotesPage(t *testing.T) {
	a := notesApp()
	films := a.s.Notes[0].ID
	a.noteList = films
	w := gunimtest.New(t, geom.Sz(380, 600), widget.NewSurface())
	w.RegisterTheme(widget.Dark())
	var v *notesView
	gunim.RegisterView(w, "notes", func(NotesState) *notesView { v = newNotes(); return v }, (*notesView).show)
	c := w.Client()
	_ = c.Mount(gunim.Root, "notes", "notes", a.notesState())
	run := func() {
		_ = c.Update("notes", a.notesState())
		for range 60 {
			w.Frame(time.Second / 60)
		}
	}
	run()
	if !v.tools.Open() || v.first.Open() || !v.noneF.Open() || len(v.picks) != 2 {
		t.Error("an empty list shows wrong")
	}
	for i := range 3 {
		a.handle(AddNote{List: films, Text: fmt.Sprint("Note ", i)})
	}
	a.handle(TickNote{Note: a.s.Notes[0].Notes[0].ID, On: true})
	a.handle(HideTicked{List: films, On: true})
	run()
	if v.list.Len() != 2 || !v.hidden.Open() || v.reveal.Text != "Show 1 ticked note" || v.noneF.Open() {
		t.Errorf("%d rows, reveal %v %q", v.list.Len(), v.hidden.Open(), v.reveal.Text)
	}
	if got := v.picks[films].Label; got != "Films · 2" {
		t.Errorf("label %q", got)
	}
	a.s.Notes = nil
	run()
	if !v.first.Open() || v.tools.Open() || len(v.picks) != 0 {
		t.Error("with no lists the page doesn't offer the first")
	}
}

func TestNoteDialog(t *testing.T) {
	d := buildNote(NoteDialog{Kind: noteNewList, Taken: []string{"Films"}})
	name := d.Body.(*askBody).Focusables()[0].(*widget.TextField)
	for text, want := range map[string]string{"": "name", " films ": "already", "Music": ""} {
		name.SetText(text, nil)
		if got := d.Check(); !strings.Contains(got, want) || want == "" && got != "" {
			t.Errorf("%q: %q", text, got)
		}
	}
	d = buildNote(NoteDialog{ID: 3, Kind: noteEdit, List: 2, Note: settings.Note{Text: "Ferry"}, Lists: []NoteTab{{ID: 1, Name: "Films"}, {ID: 2, Name: "Music"}}})
	if got := d.OnAccept(nil); got != (NoteAnswer{ID: 3, Text: "Ferry", List: 2}) {
		t.Errorf("%+v", got)
	}
}
