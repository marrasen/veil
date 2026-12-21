package ranking

import (
	"fmt"
	"strings"
	"testing"
)

func hit(hash, name string, seeds int, gb float64) Hit {
	return Hit{Hash: hash, Name: name, Seeds: seeds, Size: int64(gb * 1e9)}
}

// Which copy is Best: the wanted resolution first, and HDR and Dolby Atmos
// only among copies with plenty of seeders.
func TestBest(t *testing.T) {
	uhd, hd := Options{Prefer4K: true}, Options{}
	for _, c := range []struct {
		what      string
		o         Options
		want, why string
		hits      []Hit
	}{
		{"1080p comes first", hd, "hd", "1080p, enough seeders",
			[]Hit{hit("hd", "Film 2024 1080p BluRay x264", 25, 9), hit("uhd", "Film 2024 2160p WEB-DL HDR x265", 900, 14)}},
		{"with 4K preferred, 2160p does", uhd, "uhd", "2160p, enough seeders",
			[]Hit{hit("hd", "Film 2024 1080p BluRay HDR10 TrueHD Atmos x265", 5000, 9), hit("uhd", "Film 2024 2160p WEB-DL x265", 25, 14)}},
		{"a 1080p with too few seeders gives way to 2160p", hd, "uhd", "the 1080p has only 5 seeders; 2160p HDR, plenty of seeders",
			[]Hit{hit("hd", "Film 2024 1080p WEB-DL H264", 5, 6), hit("uhd", "Film 2024 2160p WEB-DL HDR H265", 100, 14)}},
		{"a 4K with too few seeders gives way to 1080p", uhd, "hd", "the 2160p has only 5 seeders; 1080p, plenty of seeders",
			[]Hit{hit("uhd", "Film 2024 2160p WEB-DL DV HDR H265", 5, 16), hit("hd", "Film 2024 1080p BluRay x264", 2000, 8)}},
		{"HDR with few seeders doesn't win", hd, "plain", "1080p, plenty of seeders",
			[]Hit{hit("hdr", "Film 2024 1080p WEB-DL HDR DDP5.1 H265", 29, 6), hit("plain", "Film 2024 1080p WEB-DL DDP5.1 H264", 2000, 6)}},
		{"HDR with plenty does", hd, "hdr", "1080p HDR, plenty of seeders",
			[]Hit{hit("hdr", "Film 2024 1080p WEB-DL HDR DDP5.1 H265", 60, 6), hit("plain", "Film 2024 1080p WEB-DL DDP5.1 H264", 2000, 6)}},
		{"HDR counts before Atmos", uhd, "hdr", "2160p HDR",
			[]Hit{hit("atmos", "Film 2024 2160p WEB-DL DDP5.1 Atmos SDR H265", 900, 15), hit("hdr", "Film 2024 2160p WEB-DL HDR DDP5.1 H265", 60, 15)}},
		{"a whole disc doesn't win on HDR", uhd, "web", "2160p",
			[]Hit{hit("disc", "Film 2024 2160p UHD BluRay REMUX HDR TrueHD Atmos 7.1 HEVC", 79, 69), hit("web", "Film 2024 2160p WEB-DL DDP5.1 H265", 70, 15)}},
		{"a program is never Best", hd, "film", "1080p",
			[]Hit{hit("program", "Film 2024 1080p WEB-DL H264.exe", 9000, 4), hit("film", "Film 2024 1080p WEB-DL H264 [www.site.com]", 100, 4)}},
		{"a camera copy is never Best", hd, "uhd", "no good 1080p; 2160p",
			[]Hit{hit("cam", "Film 2024 1080p HDCAM x265", 9000, 2), hit("uhd", "Film 2024 2160p BluRay x265", 100, 14)}},
	} {
		s := Search{Query: "film", Hits: c.hits}
		Rank(&s, c.o)
		if len(s.Works) != 1 {
			t.Errorf("%s: works %+v", c.what, s.Works)
			continue
		}
		w := s.Works[0]
		if w.Best != c.want || !strings.HasPrefix(w.Why, c.why) {
			t.Errorf("%s: Best %q, %q; want %q, %q", c.what, w.Best, w.Why, c.want, c.why)
		}
		if w.Rungs[0].Hash != w.Best {
			t.Errorf("%s: Best isn't the first line: %+v", c.what, w.Rungs)
		}
	}
}

// A show searched by season: the pack first, its episodes tucked away in
// episode order, and what isn't the show in the other group.
func TestFolds(t *testing.T) {
	s := Search{Query: "undertow season 2", Hits: []Hit{
		hit("p", "Undertow S02 1080p WEB-DL x264", 500, 30),
		hit("e2", "Undertow S02E02 1080p WEB H264", 900, 3),
		hit("e10", "Undertow S02E10 1080p WEB H264", 700, 3),
		hit("e1", "Undertow S02E01 1080p WEB H264", 200, 3),
		hit("o", "Undertow Season 2 Soundtrack FLAC", 30, 0.5),
		hit("x", "Undertow the novel epub", 90, 0.002),
	}}
	Rank(&s, Options{})
	if w := s.Works[0]; w.Label != "Undertow · Season 2" || w.Fold != "" || w.Best != "p" {
		t.Errorf("first: %+v", w)
	}
	var eps []int
	for _, w := range s.Works[1:] {
		switch {
		case w.Fold == FoldEpisodes:
			eps = append(eps, w.Episode)
		case w.Fold != FoldOther || w.Best != "" && w.Kind == "other":
			t.Errorf("not tucked away: %+v", w)
		}
	}
	if fmt.Sprint(eps) != "[1 2 10]" {
		t.Errorf("episodes %v", eps)
	}
}

// Something that is neither a film nor a show still shows.
func TestOther(t *testing.T) {
	s := Search{Query: "ubuntu", Hits: []Hit{hit("a", "ubuntu-26.04-desktop-amd64.iso", 102, 6.5)}}
	Rank(&s, Options{})
	if len(s.Works) != 1 || s.Works[0].Fold != "" || len(s.Works[0].Rungs) != 1 || s.Works[0].Best != "" {
		t.Errorf("%+v", s.Works)
	}
}

// Names come from anyone, so reading one must never panic.
func FuzzRank(f *testing.F) {
	f.Add("film", "Film.2024.1080p.WEB-DL.DDP5.1.x264-GRP")
	f.Add("", "S01E01-")
	f.Add("2049", "[[[]]] (2049) ..-- \uE000")
	f.Fuzz(func(t *testing.T, q, name string) {
		s := Search{Query: q, Hits: []Hit{hit("a", name, 30, 2), hit("b", "Film 2024 1080p", 30, 2)}}
		Rank(&s, Options{})
	})
}

// FLAC or MP3 is music only when nothing in the name points to a picture.
func TestFLACSoundInFilm(t *testing.T) {
	for name, audio := range map[string]bool{
		"Harbor Lights 2019 1080p BluRay FLAC 2.0 x264-GRP": false,
		"Harbor Lights 2019 2160p WEB-DL DDP5.1 HEVC":       false,
		"Harbor Lights 2019 720p BRRip MP3 x264":            false,
		"Harbor Lights 2019 FLAC 24bit":                     true,
		"Harbor Lights 2019 1080p Soundtrack FLAC":          true,
		"Harbor Lights (Original Score) 2019 MP3 320kbps":   true,
	} {
		h := hit("a", name, 10, 1)
		if r := readRelease(&h); r.audio != audio {
			t.Errorf("%s: music %v, want %v", name, r.audio, audio)
		}
	}
	s := Search{Query: "harbor lights", Hits: []Hit{
		hit("f", "Harbor Lights 2019 1080p BluRay FLAC 2.0 x264-GRP", 300, 9),
		hit("m", "Harbor Lights 2019 FLAC", 300, 0.4),
	}}
	Rank(&s, Options{})
	if s.Works[0].Best != "f" {
		t.Errorf("the film with FLAC sound isn't Best: %+v", s.Works[0])
	}
}
