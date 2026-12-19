package main

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/marrasen/gunim"

	"github.com/marrasen/veil/settings"
)

// Notes: lists of things to look for later, such as a film that isn't out
// yet, each with the words to search for. They are saved with the settings,
// and so encrypted with the PIN or password. A note deleted leaves nothing.

const (
	// maxNote is the longest note and maxListName the longest name of a
	// list, in characters.
	maxNote     = 500
	maxListName = 60
)

// What the dialog about notes asks.
const (
	noteNewList    = "new"
	noteRenameList = "rename"
	noteDeleteList = "delete"
	noteEdit       = "edit"
)

type (
	// NotesState is what the notes page shows.
	NotesState struct {
		Lists []NoteTab
		// List is the ID of the list shown, or 0 with none there.
		List     int
		HideDone bool
		// Notes are the notes to show, and Done how many of the list's
		// are ticked, shown or not.
		Notes []settings.Note
		Done  int
	}

	// NoteTab is a list to pick, and how many of its notes aren't ticked.
	NoteTab struct {
		ID   int
		Name string
		Open int
		// Music says its notes search for music.
		Music bool
	}

	// NoteDialog is what the dialog about a list or a note shows.
	NoteDialog struct {
		ID   int
		Kind string
		// List is the list it is about or the note is in, Name its name,
		// Count the notes it holds and Taken the other lists' names.
		List  int
		Name  string
		Music bool
		Count int
		Taken []string
		Note  settings.Note
		Lists []NoteTab
	}
)

// Intents of the notes page.
type (
	OpenNotes    struct{}
	PickNoteList struct{ List int }
	HideTicked   struct {
		List int
		On   bool
	}
	AddNote struct {
		List         int
		Text, Search string
	}
	TickNote struct {
		Note int
		On   bool
	}
	DeleteNote   struct{ Note int }
	DeleteTicked struct{ List int }
	SearchNote   struct{ Note int }

	// AskNote opens the dialog of a kind, about a list or a note.
	AskNote struct {
		Kind       string
		List, Note int
	}
	// NoteAnswer is the dialog's answer. List is where an edited note
	// goes.
	NoteAnswer struct {
		ID           int
		Name         string
		Music        bool
		Text, Search string
		List         int
	}
	NoteCancel struct{ ID int }
)

func init() {
	gunim.RegisterType[NotesState]("veil.notes")
	gunim.RegisterType[NoteDialog]("veil.notedialog")
	gunim.RegisterType[OpenNotes]("veil.opennotes")
	gunim.RegisterType[PickNoteList]("veil.picknotelist")
	gunim.RegisterType[HideTicked]("veil.hideticked")
	gunim.RegisterType[AddNote]("veil.addnote")
	gunim.RegisterType[TickNote]("veil.ticknote")
	gunim.RegisterType[DeleteNote]("veil.deletenote")
	gunim.RegisterType[DeleteTicked]("veil.deleteticked")
	gunim.RegisterType[SearchNote]("veil.searchnote")
	gunim.RegisterType[AskNote]("veil.asknote")
	gunim.RegisterType[NoteAnswer]("veil.noteanswer")
	gunim.RegisterType[NoteCancel]("veil.notecancel")
}

func registerNote(w *gunim.Window) { gunim.RegisterView(w, "note", buildNote, nil) }

func noteID(id int) gunim.ID { return gunim.ID(fmt.Sprintf("note-%d", id)) }

// listAt is where list id is, or -1.
func (a *app) listAt(id int) int {
	return slices.IndexFunc(a.s.Notes, func(l settings.NoteList) bool { return l.ID == id })
}

// noteAt is the list note id is in and its place there, or -1 and -1.
func (a *app) noteAt(id int) (list, at int) {
	for i, l := range a.s.Notes {
		if j := slices.IndexFunc(l.Notes, func(n settings.Note) bool { return n.ID == id }); j >= 0 {
			return i, j
		}
	}
	return -1, -1
}

// openNotes is how many notes aren't ticked, in every list.
func (a *app) openNotes() int {
	n := 0
	for _, l := range a.s.Notes {
		n += l.Open()
	}
	return n
}

func (a *app) noteTabs() []NoteTab {
	var out []NoteTab
	for _, l := range a.s.Notes {
		out = append(out, NoteTab{ID: l.ID, Name: l.Name, Open: l.Open(), Music: l.Music})
	}
	return out
}

func (a *app) notesState() NotesState {
	s := NotesState{Lists: a.noteTabs()}
	if len(a.s.Notes) == 0 {
		return s
	}
	l := a.s.Notes[max(a.listAt(a.noteList), 0)]
	s.List, s.HideDone = l.ID, l.HideDone
	for _, n := range l.Notes {
		if n.Done {
			s.Done++
		}
		if !n.Done || !l.HideDone {
			s.Notes = append(s.Notes, n)
		}
	}
	return s
}

// tidyNote is what the user typed, on one line and at most most characters.
func tidyNote(s string, most int) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	if utf8.RuneCountInString(s) > most {
		s = strings.TrimSpace(string([]rune(s)[:most]))
	}
	return s
}

// changeNotes has change work on a copy of the lists, and saves it. Those a
// window shows are never written to.
func (a *app) changeNotes(change func()) {
	a.s.Notes = settings.CloneNotes(a.s.Notes)
	change()
	a.notice = ""
	a.save()
}

// handleNotes handles the notes page's intents, and reports whether in was
// one.
func (a *app) handleNotes(in gunim.Intent) bool {
	switch in := in.(type) {
	case OpenNotes:
		a.openTab(tabNotes)
	case PickNoteList:
		a.noteList = in.List
	case HideTicked:
		if i := a.listAt(in.List); i >= 0 {
			a.changeNotes(func() { a.s.Notes[i].HideDone = in.On })
		}
	case AddNote:
		a.addNote(in)
	case TickNote:
		if i, j := a.noteAt(in.Note); i >= 0 {
			a.changeNotes(func() { a.s.Notes[i].Notes[j].Done = in.On })
		}
	case DeleteNote:
		if i, j := a.noteAt(in.Note); i >= 0 {
			a.changeNotes(func() { a.s.Notes[i].Notes = slices.Delete(a.s.Notes[i].Notes, j, j+1) })
		}
	case DeleteTicked:
		if i := a.listAt(in.List); i >= 0 {
			a.changeNotes(func() {
				a.s.Notes[i].Notes = slices.DeleteFunc(a.s.Notes[i].Notes, func(n settings.Note) bool { return n.Done })
			})
		}
	case SearchNote:
		if i, j := a.noteAt(in.Note); i >= 0 {
			a.searchFor(a.s.Notes[i].Notes[j].Words(), a.s.Notes[i].Music)
		}
	case AskNote:
		a.askNote(in)
	case NoteAnswer:
		if a.noting.ID == in.ID && in.ID != 0 {
			d := a.noting
			a.noting = NoteDialog{}
			a.noteAnswered(d, in)
		}
	case NoteCancel:
		if a.noting.ID == in.ID {
			a.noting = NoteDialog{}
		}
	default:
		return false
	}
	a.publish()
	return true
}

func (a *app) addNote(in AddNote) {
	i, text := a.listAt(in.List), tidyNote(in.Text, maxNote)
	if i < 0 || text == "" {
		return
	}
	if len(a.s.Notes[i].Notes) >= settings.MaxNotes {
		a.notice = fmt.Sprintf("A list holds at most %d notes. Delete some, or start another list.", settings.MaxNotes)
		return
	}
	n := settings.Note{ID: a.s.NextNoteID(), Text: text, Search: noteWords(text, in.Search), Added: time.Now().Truncate(time.Second)}
	a.changeNotes(func() { a.s.Notes[i].Notes = slices.Insert(a.s.Notes[i].Notes, 0, n) })
}

// noteWords are the search words to keep with a note: none where they are
// the note itself, so they follow it as it changes.
func noteWords(text, words string) string {
	if words = tidyWords(words); words == text {
		return ""
	}
	return words
}

// searchFor searches for words in a tab: the one that has them already, or
// a new one.
func (a *app) searchFor(words string, music bool) {
	words = tidyWords(words)
	for id, f := range a.finds {
		if strings.EqualFold(f.words, words) && f.music == music {
			a.openTab(id)
			a.startSearch(id, f.words, music)
			return
		}
	}
	a.openSearch()
	a.startSearch(a.lastTab, words, music)
}

// askNote opens a dialog about a list or a note.
func (a *app) askNote(in AskNote) {
	if a.locked || a.noting.ID != 0 || !a.hasWindow() {
		return
	}
	d := NoteDialog{Kind: in.Kind, List: in.List, Lists: a.noteTabs()}
	i, j := a.listAt(in.List), -1
	switch in.Kind {
	case noteNewList:
		if len(a.s.Notes) >= settings.MaxNoteLists {
			a.notice = fmt.Sprintf("Veil keeps at most %d lists of notes.", settings.MaxNoteLists)
			return
		}
		i, d.List = -1, 0
	case noteEdit:
		if i, j = a.noteAt(in.Note); i < 0 {
			return
		}
		d.List, d.Note = a.s.Notes[i].ID, a.s.Notes[i].Notes[j]
	case noteRenameList, noteDeleteList:
		if i < 0 {
			return
		}
	default:
		return
	}
	for k, l := range a.s.Notes {
		if k == i {
			d.Name, d.Music, d.Count = l.Name, l.Music, len(l.Notes)
		} else {
			d.Taken = append(d.Taken, l.Name)
		}
	}
	a.noteSeq++
	d.ID = a.noteSeq
	a.noting = d
	a.openDialog(noteID(d.ID), "note", d)
}

// noteAnswered does what the user said yes to in dialog d.
func (a *app) noteAnswered(d NoteDialog, in NoteAnswer) {
	name := tidyNote(in.Name, maxListName)
	i := a.listAt(d.List)
	switch d.Kind {
	case noteNewList, noteRenameList:
		if name == "" || slices.ContainsFunc(a.s.Notes, func(l settings.NoteList) bool { return l.ID != d.List && strings.EqualFold(l.Name, name) }) {
			return // the dialog's check says so already
		}
		a.changeNotes(func() {
			if d.Kind == noteNewList {
				a.noteList = a.s.NextNoteID()
				a.s.Notes = append(a.s.Notes, settings.NoteList{ID: a.noteList, Name: name, Music: in.Music})
			} else if i >= 0 {
				a.s.Notes[i].Name, a.s.Notes[i].Music = name, in.Music
			}
		})
	case noteDeleteList:
		if i < 0 {
			return
		}
		a.changeNotes(func() { a.s.Notes = slices.Delete(a.s.Notes, i, i+1) })
		if len(a.s.Notes) > 0 {
			a.noteList = a.s.Notes[min(i, len(a.s.Notes)-1)].ID
		}
	case noteEdit:
		from, at := a.noteAt(d.Note.ID)
		to, text := a.listAt(in.List), tidyNote(in.Text, maxNote)
		if from < 0 || to < 0 || text == "" {
			return
		}
		if to != from && len(a.s.Notes[to].Notes) >= settings.MaxNotes {
			a.notice = fmt.Sprintf("Nothing was changed: %s holds %d notes already, the most a list can.", a.s.Notes[to].Name, settings.MaxNotes)
			return
		}
		a.changeNotes(func() {
			n := &a.s.Notes[from].Notes[at]
			n.Text, n.Search = text, noteWords(text, in.Search)
			if to != from {
				moved := *n
				a.s.Notes[from].Notes = slices.Delete(a.s.Notes[from].Notes, at, at+1)
				a.s.Notes[to].Notes = slices.Insert(a.s.Notes[to].Notes, 0, moved)
			}
		})
	}
}
