package settings

import (
	"bytes"
	"os"
	"testing"
)

func noted() Settings {
	return Settings{Notes: []NoteList{
		{ID: 1, Name: "Films", HideDone: true, Notes: []Note{{ID: 4, Text: "Night ferry", Search: "night ferry 2027"}, {ID: 3, Text: "Old one", Done: true}}},
		{ID: 2, Name: "Music"},
	}}
}

// Notes are encrypted with the PIN, on disk and in a backup, and come back.
func TestNotesAreEncrypted(t *testing.T) {
	path := home(t)
	want := sample()
	want.Notes = noted().Notes
	l, err := NewLock("2468")
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(want, l); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	backup, err := Backup(want, "a long password")
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"file": file, "vault": openedVault(t, path), "backup": backup} {
		if bytes.Contains(bytes.ToLower(b), []byte("ferry")) || bytes.Contains(b, []byte("Films")) {
			t.Errorf("a note is in the clear in the %s", name)
		}
	}
	got, _, err := Unlock("2468")
	if err != nil {
		t.Fatal(err)
	}
	same(t, got, want)
	if got, err = ReadBackup(backup, "a long password"); err != nil || len(got.Notes) != 2 || got.Notes[0].Notes[0].Words() != "night ferry 2027" {
		t.Errorf("from the backup: %+v %v", got.Notes, err)
	}
}

func TestNoteCounts(t *testing.T) {
	s := noted()
	if s.NextNoteID() != 5 || (Settings{}).NextNoteID() != 1 {
		t.Error("next ID", s.NextNoteID())
	}
	if s.Notes[0].Open() != 1 || s.Notes[0].Notes[1].Words() != "Old one" {
		t.Error("open or words")
	}
	c := s.Clone()
	c.Notes[0].Notes[0].Text = "changed"
	if s.Notes[0].Notes[0].Text != "Night ferry" {
		t.Error("a clone shares its notes")
	}
}
