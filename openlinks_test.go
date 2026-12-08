package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinkArgs(t *testing.T) {
	dir := t.TempDir()
	tf := filepath.Join(dir, "a.torrent")
	if err := os.WriteFile(tf, []byte("d"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := linkArgs([]string{`C:\Veil.exe`, "-view", "servers", "magnet:?xt=urn:btih:abc", tf, filepath.Join(dir, "missing.torrent"), "notes.txt"})
	if len(got) != 2 || got[0] != "magnet:?xt=urn:btih:abc" || got[1] != tf {
		t.Fatalf("got %q", got)
	}
}
