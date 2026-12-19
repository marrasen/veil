package programs

import "testing"

func TestIs(t *testing.T) {
	for name, want := range map[string]bool{
		"Film 2024 1080p.exe": true, "Film.mkv.EXE": true, ".exe": true, "film.mkv.scr. ": true, "Film.mkv.lnk": true,
		"Film 2024 1080p.mkv": false, "film.srt": false, "exe": false, "": false, "The.exe.Story.mp4": false,
	} {
		if Is(name) != want {
			t.Errorf("Is(%q) = %v", name, !want)
		}
	}
}
