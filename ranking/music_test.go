package ranking

import (
	"fmt"
	"testing"
)

// Names of made-up music, as the sites write them, and what Veil reads.
func TestReadSong(t *testing.T) {
	for _, c := range []struct {
		name string
		mb   int64
		want string // artist | title | year | kind | format | from | edition
	}{
		{"Made Up Band - Blue Harbour (2024) [FLAC] 24-96", 900, "Made Up Band|Blue Harbour|2024||FLAC 24-bit||"},
		{"Made Up Band - Blue Harbour (2024) Mp3 320kbps [PMEDIA] ⭐️", 110, "Made Up Band|Blue Harbour|2024||MP3 320||"},
		{"Made.Up.Band-Blue.Harbour-WEB-2024-GRP", 90, "Made Up Band|Blue Harbour|2024|||web|"},
		{"Made_Up_Band-Blue_Harbour-(CAT012)-24BIT-WEB-FLAC-2024-GRP", 700, "Made Up Band|Blue Harbour|2024||FLAC 24-bit|web|"},
		{"Made_Up_Band_-_Blue_Harbour-2CD-FLAC-1998-GRP", 700, "Made Up Band|Blue Harbour|1998||FLAC|cd|"},
		{"Made Up Band - Blue Harbour (Deluxe Edition) 2024 FLAC 16BITS 44.1KHZ", 500, "Made Up Band|Blue Harbour|2024||FLAC||Deluxe edition"},
		{"Made Up Band - 2024 - Blue Harbour [FLAC]", 400, "Made Up Band|Blue Harbour|2024||FLAC||"},
		{"Made Up Band - (2024) Blue Harbour [V0]", 90, "Made Up Band|Blue Harbour|2024||MP3 V0||"},
		{"(Indie Rock) [LP] [24/96] Made Up Band – Blue Harbour – 2024, FLAC (tracks+.cue), lossless", 900, "Made Up Band|Blue Harbour|2024||FLAC 24-bit|vinyl|"},
		{"Made Up Band Discography 1998-2024 FLAC", 9000, "|Made Up Band||collection|FLAC||"},
		{"Made Up Band - Discography (1998 - 2024) [FLAC] 88", 9000, "|Made Up Band||collection|FLAC||"},
		{"Made Up Band - Blue Harbour - Single (2024) AAC", 9, "Made Up Band|Blue Harbour|2024|single|AAC||"},
		{"Made Up Band - Blue Harbour EP (2024) [FLAC]", 150, "Made Up Band|Blue Harbour|2024|ep|FLAC||"},
		{"Made Up Band - Harbour Light (feat. Someone Else) [2023] 320", 9, "Made Up Band|Harbour Light|2023|single|MP3 320||"},
		{"Made Up Band - Blue Harbour 2024 [Vinyl] [FLAC]", 400, "Made Up Band|Blue Harbour|2024||FLAC|vinyl|"},
		{"Some Singer - 1989 (2014) [FLAC]", 400, "Some Singer|1989|2014||FLAC||"},
		{"Some Singer - 21 [MP3 320]", 100, "Some Singer|21|||MP3 320||"},
		{"Some Singer - Blue Harbour (2011 Remaster) [FLAC]", 400, "Some Singer|Blue Harbour|2011||FLAC||Remastered"},
		{"Harbour Film (Original Motion Picture Soundtrack) 2024 FLAC", 400, "|Harbour Film|2024|soundtrack|FLAC||"},
		{"Some Singer - Live at the Harbour (2019) FLAC", 400, "Some Singer|Live at the Harbour|2019||FLAC||"},
		{"Some Singer - Harbour Light.mp3", 8, "Some Singer|Harbour Light||single|MP3||"},
		{"Some Singer - Harbour Light MP3 128kbps", 3, "Some Singer|Harbour Light||single|MP3 128||"},
	} {
		r := readSong(&Hit{Name: c.name, Size: c.mb * 1e6, Seeds: 9})
		year := ""
		if r.year > 0 {
			year = fmt.Sprint(r.year)
		}
		got := fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s", r.artist, r.title, year, r.kind, r.says, r.from, r.edition)
		if got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

// musicSearch is what RankMusic makes of names, each with its seeders and
// size in MB, as a line for each work.
func musicSearch(q string, o Options, rows ...Hit) (Search, []string) {
	s := Search{Query: q, Hits: rows}
	for i := range s.Hits {
		s.Hits[i].Hash, s.Hits[i].Size = fmt.Sprint(i), s.Hits[i].Size*1e6
	}
	RankMusic(&s, o)
	var out []string
	for _, w := range s.Works {
		out = append(out, fmt.Sprintf("%s|%s|best %s|alt %s|%s|%v", w.Label, w.Fold, w.Best, w.Alt, w.BestNote, w.Hashes))
	}
	return s, out
}

func wantWorks(t *testing.T, got []string, want ...string) {
	t.Helper()
	if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		t.Errorf("got")
		for _, g := range got {
			t.Errorf("  %s", g)
		}
		t.Errorf("want")
		for _, g := range want {
			t.Errorf("  %s", g)
		}
	}
}

func TestRankMusic(t *testing.T) {
	rows := func() []Hit {
		return []Hit{
			{Name: "Made Up Band - Blue Harbour (2024) [FLAC] 24-96", Seeds: 90, Size: 900},
			{Name: "Made Up Band - Blue Harbour (2024) Mp3 320kbps [PMEDIA]", Seeds: 200, Size: 110},
			{Name: "Made.Up.Band-Blue.Harbour-WEB-2024-GRP", Seeds: 70, Size: 90},
			{Name: "Made Up Band - Blue Harbour (Deluxe Edition) 2024 FLAC", Seeds: 12, Size: 400},
			{Name: "Made Up Band - Blue Harbour 2024 [Vinyl] [FLAC]", Seeds: 40, Size: 420},
			{Name: "Made Up Band Discography 1998-2024 FLAC", Seeds: 30, Size: 9000},
			{Name: "Made Up Band - Night Ferry - Single (2023) AAC", Seeds: 20, Size: 9},
			{Name: "Made Up Band Live in Oslo 2024 1080p BluRay x264 FLAC", Seeds: 50, Size: 12000},
			{Name: "Blue Harbour 2024 1080p WEB-DL H264-GRP", Seeds: 900, Size: 5000},
			{Name: "Made Up Band - Setup.exe", Seeds: 500, Size: 5},
		}
	}
	s, got := musicSearch("made up band", Options{}, rows()...)
	wantWorks(t, got,
		"Made Up Band – Blue Harbour (2024)||best 3|alt 1||[3 1 0 2 4]",
		"Made Up Band – Night Ferry (2023) · single|singles|best 6|alt ||[6]",
		"Made Up Band · collection|collections|best 5|alt ||[5]",
		"Made Up Band Live in Oslo (2024)|concerts|best 7|alt ||[7]",
		"Made Up Band – Setup.exe|other|best |alt ||[9]",
		"Blue Harbour (2024)|other|best |alt ||[8]")
	if len(s.Works[0].Rungs) != 3 || s.Hits[8].Note != "a video, not music" || s.Hits[7].Name != rows()[7].Name {
		t.Errorf("rungs %v, hits %+v", s.Works[0].Rungs, s.Hits[7:9])
	}
	s, _ = musicSearch("made up band blue harbour flac", Options{PreferMP3: true}, rows()...)
	if w := s.Works[0]; w.Best != "1" || w.Alt != "" || w.Match != 120 {
		t.Errorf("MP3 first: %+v", w)
	}
	// What was asked for isn't tucked away.
	for q, label := range map[string]string{"made up band discography": "Made Up Band · collection", "made up band live": "Made Up Band Live in Oslo (2024)"} {
		s, _ := musicSearch(q, Options{}, rows()...)
		found := false
		for _, w := range s.Works {
			found = found || w.Label == label && w.Fold == ""
		}
		if !found {
			t.Errorf("%q tucks %q away: %+v", q, label, s.Works)
		}
	}
}

// A FLAC hardly anyone shares gives way to an MP3, and the line says why.
func TestRankMusicFewSeeders(t *testing.T) {
	s, _ := musicSearch("blue harbour", Options{},
		Hit{Name: "Made Up Band - Blue Harbour (2024) [FLAC]", Seeds: 1, Size: 400},
		Hit{Name: "Made Up Band - Blue Harbour (2024) [MP3 320]", Seeds: 60, Size: 110})
	if w := s.Works[0]; w.Best != "1" || w.WhyNot != "the FLAC has only 1 seeder" {
		t.Errorf("%+v", w)
	}
	s, _ = musicSearch("blue harbour", Options{}, Hit{Name: "Made Up Band - Blue Harbour (2024) [MP3 128]", Seeds: 60, Size: 60})
	if w := s.Works[0]; w.BestNote != "Low quality only" || w.Fold != "" {
		t.Errorf("%+v", w)
	}
	s, _ = musicSearch("made up band", Options{}, Hit{Name: "Made Up Band - Night Ferry - Single (2023) FLAC", Seeds: 20, Size: 30})
	if s.Works[0].Fold != "" {
		t.Error("the only result is tucked away")
	}
}

func TestLooksLikeMusic(t *testing.T) {
	for name, want := range map[string]bool{
		"Made Up Band - Blue Harbour (2024) [FLAC]":          true,
		"Made.Up.Band-Blue.Harbour-WEB-2024-GRP":             true,
		"Made Up Band Live in Oslo 1080p":                    true,
		"Blue.Harbour.2024.1080p.WEB-DL.DDP5.1.H264-GRP":     false,
		"Harbour.S01E02.720p.WEB.H264-GRP":                   false,
		"The Harbour Novel (Unabridged Audiobook) MP3":       false,
		"Harbour Synth VST x64 v1.2":                         false,
		"Blue Harbour 2024 1080p BluRay FLAC 2.0 x264-GRP":   false,
		"Made Up Band - Blue Harbour [Blu-ray Audio] [FLAC]": true,
	} {
		if LooksLikeMusic(name) != want {
			t.Errorf("%q: not %v (%+v)", name, want, readSong(&Hit{Name: name, Seeds: 1}))
		}
	}
}

func BenchmarkReadSong(b *testing.B) {
	for b.Loop() {
		readSong(&Hit{Name: "(Indie Rock) [LP] [24/96] Made Up Band – Blue Harbour – 2024, FLAC (tracks+.cue), lossless"})
	}
}
