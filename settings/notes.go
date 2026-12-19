package settings

import (
	"slices"
	"time"
)

// NoteList is a list of things the user wants to look for, such as films
// that aren't out yet.
type NoteList struct {
	// ID tells the list from every other there is.
	ID   int    `json:"id"`
	Name string `json:"name"`
	// Music has the list's notes search for music, not video.
	Music bool `json:"music,omitempty"`
	// HideDone leaves the ticked notes out of the list as it shows.
	HideDone bool `json:"hide_done,omitempty"`
	// Notes are the list's notes, the newest first.
	Notes []Note `json:"notes,omitempty"`
}

// Note is one thing to look for.
type Note struct {
	// ID tells the note from every other, in any list.
	ID   int    `json:"id"`
	Text string `json:"text"`
	// Search is the words to search for, or "" to search for Text.
	Search string    `json:"search,omitempty"`
	Done   bool      `json:"done,omitempty"`
	Added  time.Time `json:"added,omitzero"`
}

// Words are what to search for.
func (n Note) Words() string {
	if n.Search != "" {
		return n.Search
	}
	return n.Text
}

// Open is how many of the list's notes aren't ticked.
func (l NoteList) Open() int {
	n := 0
	for _, x := range l.Notes {
		if !x.Done {
			n++
		}
	}
	return n
}

// The most lists Veil keeps, and the most notes in one.
const (
	MaxNoteLists = 50
	MaxNotes     = 1000
)

// CloneNotes copies lists, notes and all.
func CloneNotes(lists []NoteList) []NoteList {
	lists = slices.Clone(lists)
	for i := range lists {
		lists[i].Notes = slices.Clone(lists[i].Notes)
	}
	return lists
}

// NextNoteID is an ID that no list or note has.
func (s Settings) NextNoteID() int {
	top := 0
	for _, l := range s.Notes {
		top = max(top, l.ID)
		for _, n := range l.Notes {
			top = max(top, n.ID)
		}
	}
	return top + 1
}
