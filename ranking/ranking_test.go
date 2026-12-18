package ranking

import (
	"strings"
	"testing"
)

// Release names in the shapes sites use. The titles are made up; tags,
// brackets and separators are as real ones have them.

func TestReadRelease(t *testing.T) {
	for _, c := range []struct {
		name, res, source, codec string
		ep                       int
		dub, odd                 bool
	}{
		{"Copper Vale Part Two (2024) [1080p] [BluRay]", "1080p", "BluRay", "", 0, false, false},
		{"Copper Vale: Part Two 2024 2160p web YTS", "2160p", "WEB", "", 0, false, false},
		{"Night Ferry 2014 PROPER 1080p UHD BluRay DD7 1 HDR x265-CtrlHD", "1080p", "BluRay", "x265", 0, false, false},
		{"Night.Ferry.2014.2160p.UHD.BluRay.HEVC.10bit.HDR.TrueHD.7.1.Atmos", "2160p", "BluRay", "x265", 0, false, false},
		{"Quarry.2023.HDTS.c1nem4.x264-SUNSCREEN[TGx]", "", "CAM", "x264", 0, false, false},
		{"copper.vale.part.two.2024.french.bdrip.x264-lypsg", "", "BluRay", "x264", 0, true, false},
		{"Copper Vale Part Two 2024 ITA ENG 1080p x265 Paso77", "1080p", "", "x265", 0, false, false},
		{"Copper Vale Part Two 2024 1080p 3D FULL SBS HEVC ENG HUN iFA AI3D", "1080p", "", "x265", 0, false, true},
		{"Quarry.2023.IMAX.2160P.Ai Upscaled.BluRay.60FPS.H265.SDR", "2160p", "BluRay", "x265", 0, false, true},
		{"Undertow S02E05 Low Tide 1080p ATVP WEB DL DDP5 1 H 264 NTb EZTV", "1080p", "WEB-DL", "x264", 5, false, false},
		{"Undertow.S02E10.1080p.WEB.H264-SuccessfulCrab", "1080p", "WEB", "x264", 10, false, false},
		{"Undertow S02 Complete 1080p WEBRip 10bit DDP5 1 x265 HODL", "1080p", "WEBRip", "x265", 0, false, false},
		// Episode ranges are season packs.
		{"The.Baker.S03E01-10.2024.DLMux.1080p.E-AC3-AC3.ITA.ENG.SUBS", "1080p", "", "", 0, false, false},
		{"The Baker S03E01 10 2024 DLMux 1080p E AC3 AC3 ITA ENG SUBS", "1080p", "", "", 0, false, false},
		// A film called Cam is not a camera copy: only words after the title count.
		{"Cam 2018 1080p WEBRip x264", "1080p", "WEBRip", "x264", 0, false, false},
	} {
		h := Hit{Name: c.name}
		r := readRelease(&h)
		if r.res != c.res || r.source != c.source || r.codec != c.codec || r.episode != c.ep || r.dub != c.dub || r.odd != c.odd {
			t.Errorf("%q\n got  res=%q source=%q codec=%q ep=%d dub=%v odd=%v", c.name, r.res, r.source, r.codec, r.episode, r.dub, r.odd)
		}
	}
}

func TestReleaseScore(t *testing.T) {
	score := func(name string, seeds int, gb float64) *reading {
		h := &Hit{Name: name, Seeds: seeds, Size: int64(gb * 1e9)}
		r := readRelease(h)
		releaseScore(r)
		return r
	}
	good := score("Film 2024 1080p BluRay x264", 200, 8)
	// More seeders win, but not by raw count: 4× the seeders is +24.
	if d := score("Film 2024 1080p BluRay x264", 800, 8).score - good.score; d != 24 {
		t.Errorf("4× seeders = %+d, want +24", d)
	}
	for _, c := range []struct {
		name  string
		seeds int
		gb    float64
		note  string
	}{
		{"Film 2024 HDCAM x264", 5000, 1.5, "camera copy"},
		{"Film 2024 1080p BluRay x264", 0, 8, "no seeders"},
		{"Film 2024 1080p BluRay x264", 200, 0.1, "far too small"},
		{"Film 2024 FRENCH 1080p BluRay x264", 2000, 8, "dubbed"},
		{"Film 2024 1080p 3D SBS BluRay", 2000, 8, "3D"},
	} {
		r := score(c.name, c.seeds, c.gb)
		if !strings.Contains(r.note, c.note) {
			t.Errorf("%q: note %q, want %q", c.name, r.note, c.note)
		}
	}
	// A camera copy is never a rung's release while a real one exists, and never Best.
	cs := Search{Query: "film", Hits: []Hit{
		{Hash: "cam", Name: "Film 2024 1080p HDCAM x264", Seeds: 50000, Size: 1.5e9},
		{Hash: "web", Name: "Film 2024 1080p WEBRip x264", Seeds: 5, Size: 2e9},
	}}
	Rank(&cs, Options{})
	if w := cs.Works[0]; len(w.Rungs) != 1 || w.Rungs[0].Hash != "web" || w.Best != "web" {
		t.Errorf("camera copy on the ladder: %+v", w)
	}
	cs.Hits = cs.Hits[:1]
	cs.Works = nil
	Rank(&cs, Options{})
	if w := cs.Works[0]; len(w.Rungs) != 1 || w.Best != "" {
		t.Errorf("a work of only a camera copy shows it, never Best: %+v", w)
	}
	// x265 is neutral: the same release in x265 at a smaller size scores the same.
	if a, b := score("Film 2024 1080p BluRay x264", 200, 8).score, score("Film 2024 1080p BluRay x265", 200, 3).score; a != b {
		t.Errorf("x264 %d vs x265 %d", a, b)
	}
	// An absurd size costs: a 60 GB 1080p.
	if big := score("Film 2024 1080p BluRay x264", 200, 60); big.score >= good.score-20 {
		t.Errorf("60 GB 1080p %d vs normal %d", big.score, good.score)
	}
	// REPACK/PROPER only break a tie.
	if d := score("Film 2024 REPACK 1080p BluRay x264", 200, 8).score - good.score; d != 1 {
		t.Errorf("REPACK = %+d", d)
	}
}

func TestTitleMatch(t *testing.T) {
	w := func(kind, title string, year, season, ep int) *Work {
		return &Work{Kind: kind, Title: title, Year: year, Season: season, Episode: ep}
	}
	for _, c := range []struct {
		q    string
		w    *Work
		want int
	}{
		{"night ferry", w("movie", "Night Ferry", 2014, 0, 0), 100},
		{"night ferry", w("movie", "Night Ferry Chapter 4", 2023, 0, 0), 92},
		{"night ferry 4", w("movie", "Night Ferry Chapter 4", 2023, 0, 0), 100},
		{"copper vale part two", w("movie", "Copper Vale Part Two", 2024, 0, 0), 100},
		{"copper vale part 2", w("movie", "Copper Vale: Part Two", 2024, 0, 0), 100},
		{"copper vale part two", w("movie", "Copper Vale", 2021, 0, 0), 32},
		{"the baker s03e01", w("show", "The Baker", 0, 3, 1), 115},
		{"the baker s03e01", w("show", "The Baker", 0, 3, 0), 108},
		{"the baker s03e01", w("show", "The Baker", 0, 3, 2), 50},
		{"the baker s03e01", w("show", "The Baker", 0, 2, 1), 50},
		{"slow harbors s04", w("show", "Slow Harbors", 0, 4, 0), 115},
		{"slow harbors s04", w("show", "Slow Harbors", 0, 4, 3), 105},
		{"slow harbors s04", w("show", "Slow Harbors", 0, 3, 0), 50},
		{"kozan", w("show", "Kōzan", 0, 1, 0), 100},
		{"velora 2018", w("movie", "Velora", 2018, 0, 0), 110},
		{"velora 2018", w("movie", "Velora", 1960, 0, 0), 70},
	} {
		if got := titleMatch(readQueries(c.q), c.w); got != c.want {
			t.Errorf("%q vs %+v = %d, want %d", c.q, *c.w, got, c.want)
		}
	}
}

func TestQueryYears(t *testing.T) {
	for _, c := range []struct {
		q     string
		hits  []Hit
		first string
	}{
		{"1917", []Hit{{Hash: "a", Name: "1917.2019.1080p.BluRay.x264", Seeds: 500, Size: 3e9},
			{Hash: "b", Name: "Junk 1917 Documentary 720p", Seeds: 900, Size: 1e9}}, "1917 (2019)"},
		{"harbor light 2049", []Hit{{Hash: "a", Name: "Harbor.Light.2049.2017.1080p.BluRay.x264", Seeds: 300, Size: 8e9},
			{Hash: "b", Name: "Harbor.Light.1982.Final.Cut.1080p.BluRay.x264", Seeds: 600, Size: 8e9}}, "Harbor Light 2049 (2017)"},
		{"2001 a long crossing", []Hit{{Hash: "a", Name: "2001.A.Long.Crossing.1968.1080p.BluRay.x264", Seeds: 300, Size: 8e9},
			{Hash: "b", Name: "Long Crossing 2004 Voyage to the Islands 720p", Seeds: 300, Size: 3e9}}, "2001 A Long Crossing (1968)"},
		{"2012", []Hit{{Hash: "a", Name: "2012.2009.1080p.BluRay.x264", Seeds: 300, Size: 8e9},
			{Hash: "b", Name: "Rainfall 2012 1080p BluRay x264", Seeds: 3000, Size: 8e9}}, "2012 (2009)"},
		{"1984", []Hit{{Hash: "a", Name: "1984.1984.1080p.BluRay.x264", Seeds: 100, Size: 8e9},
			{Hash: "b", Name: "Copper Vale 1984 1080p BluRay x264", Seeds: 900, Size: 8e9}}, "1984 (1984)"},
		{"copper vale 2021", []Hit{{Hash: "a", Name: "Copper.Vale.1984.1080p.BluRay.x264", Seeds: 900, Size: 8e9},
			{Hash: "b", Name: "Copper.Vale.2021.1080p.BluRay.x264", Seeds: 300, Size: 8e9}}, "Copper Vale (2021)"},
		{"us 2017", []Hit{{Hash: "a", Name: "Us.Chapter.Two.2019.1080p.BluRay.x264", Seeds: 900, Size: 8e9},
			{Hash: "b", Name: "Us.2017.1080p.BluRay.x264", Seeds: 300, Size: 8e9}}, "Us (2017)"},
	} {
		s := Search{Query: c.q, Hits: c.hits}
		Rank(&s, Options{})
		if s.Works[0].Label != c.first {
			t.Errorf("%q: first %q, want %q", c.q, s.Works[0].Label, c.first)
		}
	}
}

func TestFilmMerges(t *testing.T) {
	s := Search{Query: "night ferry", Hits: []Hit{
		{Hash: "a", Name: "Night.Ferry.2014.1080p.BluRay.x264", Seeds: 300, Size: 8e9},
		{Hash: "b", Name: "Night Ferry 3 2019 1080p BluRay x264", Seeds: 16, Size: 8e9},
		{Hash: "c", Name: "Night Ferry Chapter 3 Homeward 2019 1080p BluRay x264", Seeds: 73, Size: 6e9},
		{Hash: "d", Name: "Night Ferry Chapter Three 2019 720p WEBRip", Seeds: 5, Size: 1e9},
		{Hash: "e", Name: "Night.Ferry.Chapter.2.2017.1080p.BluRay", Seeds: 133, Size: 7e9},
		{Hash: "f", Name: "Night Ferry - Capitolo 2 (2017) WEBRip 1080p ITA ENG", Seeds: 15, Size: 4e9},
		{Hash: "g", Name: "Velora - Sci-Fi 2018 1080p", Seeds: 50, Size: 6e9}, // another film entirely
	}}
	Rank(&s, Options{})
	labels := map[string]int{}
	for _, w := range s.Works {
		labels[w.Label] = len(w.Hashes)
	}
	if labels["Night Ferry 3 (2019)"] != 3 || labels["Night Ferry Chapter 2 (2017)"] != 2 || labels["Night Ferry (2014)"] != 1 {
		t.Errorf("merges: %v", labels)
	}
	a := Search{Query: "velora 2018", Hits: []Hit{
		{Hash: "a", Name: "Velora (2018) [BluRay] [1080p] [YTS]", Seeds: 296, Size: 1.8e9},
		{Hash: "b", Name: "Velora - Sci-Fi 2018 Eng Swe Multi-Subs 1080p", Seeds: 17, Size: 6e9},
		{Hash: "c", Name: "Velora Rotta Sul Mare (2018) 1080p BluRay", Seeds: 13, Size: 5e9},
	}}
	Rank(&a, Options{})
	if len(a.Works) != 1 || a.Works[0].Label != "Velora (2018)" {
		t.Errorf("velora: %+v", a.Works)
	}
}

func TestReleaseTagsAndCams(t *testing.T) {
	for _, c := range []struct {
		name, note string
	}{
		{"Night.Ferry.4.2023.TSRip.1080p", "camera copy"},
		{"Night Ferry 4 2023 HDTSRip x264", "camera copy"},
		{"Night.Ferry.Chapter.4.2023.PreDVDRip.x264", "camera copy"},
		{"Night Ferry 4 2023 HQ-HDTC 1080p", "camera copy"},
		{"Night Ferry 4 2023 HDCAM 1080p", "camera copy"},
		{"Night Ferry 4 2023 TELECINE 1080p", "camera copy"},
		{"Night Ferry 4 2023 SCREENER 1080p", "camera copy"},
		{"Night Ferry 4 2023 WORKPRINT 1080p", "camera copy"},
		{"Copper Vale Part Two 2024 Trailer 1080p", "trailer or sample"},
		{"Copper Vale Part Two 2024 1080p sample", "trailer or sample"},
		{"Copper Vale Part Two 2024 epub", "a book"},
		{"[YTS] The Italian Clock 2003 1080p BluRay", ""},
		{"www.UIndex.org - The Italian Clock 2003 1080p BluRay x264", ""},
		{"[ www.Torrenting.com ] - Cam 2018 1080p WEBRip", ""},
		{"The French Lantern 2021 1080p WEB-DL", ""},
	} {
		h := Hit{Name: c.name, Seeds: 100, Size: 3e9}
		r := readRelease(&h)
		releaseScore(r)
		if (c.note == "") != (r.note == "") || !strings.Contains(r.note, c.note) {
			t.Errorf("%q: note %q, want %q", c.name, r.note, c.note)
		}
	}
}

func TestBestNote(t *testing.T) {
	r := &reading{}
	for _, c := range []struct {
		res  string
		reps map[string]*reading
		want string
	}{
		{"1080p", map[string]*reading{"1080p": r}, ""},
		{"2160p", map[string]*reading{"2160p": r, "720p": r}, ""},
		{"720p", map[string]*reading{"720p": r}, "720p only"},
		{"SD", map[string]*reading{"SD": r}, "SD only"},
		{"", map[string]*reading{"": r}, "No 1080p listed"},
		{"720p", map[string]*reading{"1080p": r, "720p": r}, "Below 1080p"},
	} {
		if got := bestNote(c.res, c.reps); got != c.want {
			t.Errorf("%s %v: got %q want %q", c.res, c.reps, got, c.want)
		}
	}
}

func TestBestPrefersEnglishOrUnnamed(t *testing.T) {
	s := Search{Query: "Lantern Hill", Hits: []Hit{
		{Hash: "flux", Name: "Lantern Hill 2022 1080p AMZN WEB-DL DDP5 1 H 264-GRP", Seeds: 5, Size: 4.2e9},
		{Hash: "pt", Name: "Lantern Hill (2023) WEB-DL [Dublado Portugues] GRP", Seeds: 6, Size: 1.3e9},
		{Hash: "pt1080", Name: "Lantern Hill (2023) 1080p WEB-DL [Dublado Portugues] GRP", Seeds: 5, Size: 4.4e9},
		{Hash: "ru", Name: "Lantern Hill 2022 BDRip 1080p от Some-Team", Seeds: 1, Size: 9e9},
		{Hash: "pt720", Name: "Lantern Hill (2023) 720p WEB-DL [Dublado Portugues] GRP", Seeds: 0, Size: 1.7e9},
	}}
	Rank(&s, Options{})
	for _, w := range s.Works {
		if w.Best != "" && w.Best != "flux" {
			t.Errorf("work %q: Best = %q (%s), want the release that names no language", w.Title, w.Best, w.Why)
		}
	}
	found := false
	for _, w := range s.Works {
		found = found || w.Best == "flux"
	}
	if !found {
		t.Errorf("no work has the unnamed-language release as Best: %+v", s.Works)
	}
	for _, c := range []struct {
		name string
		dub  bool
	}{
		{"Film (2023) 1080p WEB-DL [Dublado Portugues] GRP", true},
		{"Film 2023 1080p WEB-DL PT-BR x264", true},
		{"Film 2023 1080p WEB-DL DUAL Portugues English x264", false},
		{"Film 2022 BDRip 1080p от Some-Team", true},
		{"Film 2023 1080p WEB-DL DDP5 1 H 264-GRP", false},
		{"Nacional 2023 1080p WEB-DL x264", false}, // the title's own word
	} {
		h := Hit{Name: c.name, Seeds: 100, Size: 4e9}
		if r := readRelease(&h); r.dub != c.dub {
			t.Errorf("%q: dub = %v, want %v", c.name, r.dub, c.dub)
		}
	}
}

func TestPlainWords(t *testing.T) {
	cases := []struct{ name, from, sound, langs string }{
		{"Kite Harbor S01 1080p NF WEB-DL DUAL DDP5.1 H.264-GRP (Dual-Audio, Multi-Subs, Batch)",
			"Straight from Netflix", "5.1 sound", "English + another language"},
		{"Kite Harbor S01 Season 1 2026 1080p NF WEBRip Dual Audio AAC5.1 10bits x265-GRP",
			"Re-compressed from Netflix", "5.1 sound", "English + another language"},
		{"Kite Harbor S01 1080p NF WEB-DL MULTi DDP5.1 H.264-GRP (Multi-Audio, Multi-Subs, Batch)",
			"Straight from Netflix", "5.1 sound", "Several languages"},
		{"Kite Harbor S01 MULTi AD 1080p NF WEB-DL DDP5.1 AV1-GRP (VF, FRENCH, SUBFRENCH)",
			"Straight from Netflix", "5.1 sound", "French + another language"},
		{"Kite Harbor S01 MULTi AD 1080p NF WEB-DL DDP5.1 x264-GRP (VF, FRENCH, SUBFRENCH)",
			"Re-compressed from Netflix", "5.1 sound", "French + another language"},
		{"Kite Harbor S01E03 1080p WEB H264-GRP EZTV", "Straight from the streaming service", "", ""},
		{"Kite Harbor S01E01 1080p HEVC x265-GRP EZTV", "Re-compressed copy", "", ""},
		// x265 on a WEB-DL: the group compressed it; H.265 is the service's own.
		{"Undertow (2022) Season 2 S02 (2160p ATVP WEB-DL x265 HEVC 10bit DDP 5.1 Vyndros)", "Re-compressed from Apple TV+", "5.1 sound", ""},
		{"The Baker S03E01 Tomorrow 2160p HULU WEB-DL DDP5 1 H 265-GRP", "Straight from Hulu", "5.1 sound", ""},
		{"Copper Vale Part Two 2024 1080p BluRay DoVi HDR10 TrueHD Atmos 7 1 x265-GeneMige", "From the Blu-ray", "7.1 sound", ""},
		{"Copper Vale Part Two 2024 UHD BluRay 2160p DV HEVC HDR10 TrueHD Atmos 7 1", "From the 4K Blu-ray", "7.1 sound", ""},
		{"Morwen 2024 Theatrical Cut BluRay 1080p TrueHD Atmos 7 1 AVC REMUX-FraMe", "The whole Blu-ray, untouched", "7.1 sound", ""},
		{"Undertow.S02E03.720p.10bit.WEBRip.2CH.x265.HEVC-PSA", "Re-compressed from a stream", "Stereo", ""},
		{"Some Show S01E01 1080p AMZN WEB-DL AAC2.0 H.264-GRP", "Straight from Amazon", "Stereo", ""},
		{"Some Show S01E01 720p HDTV x264-GRP", "Recorded from TV", "", ""},
		{"Undertow (S01-S02) AV1 O5.1 1080p 7RIP", "Re-compressed copy", "5.1 sound", ""},
		{"Undertow - Season 2 - Mp4 x264 AC3 1080p", "Re-compressed copy", "", ""},
		// Two sounds, then subtitles — against an original language whose
		// English is the subtitles.
		{"Night Ferry 4 (2023) WEBRip 1080p x264 EAC3 ITA ENG SUB ITA ENG - Lullozzo", "Re-compressed from a stream", "", "Italian + English"},
		{"Some Drama S01 1080p WEB-DL Korean Eng Sub H.264", "Straight from the streaming service", "", "Korean audio"},
		{"Some Anime S01 1080p CR WEB-DL JPN ENG AAC2.0 H.264-GRP", "Straight from Crunchyroll", "Stereo", "Japanese + English"},
		{"Some Film 2020 1080p BluRay English Dubbed x264", "From the Blu-ray", "", "English dub"},
		{"Velora (2018) [BluRay] [1080p] [YTS] [YIFY]", "From the Blu-ray", "", ""},
		{"Old Film 1967 CRiTERiON DVDRip x264-Tree", "From a DVD", "", ""},
	}
	for _, c := range cases {
		h := Hit{Name: c.name, Seeds: 50, Size: 4 << 30}
		r := readRelease(&h)
		if got := [3]string{fromWords(r), soundWords(r), r.langs}; got != [3]string{c.from, c.sound, c.langs} {
			t.Errorf("%s\n got  %q\n want %q", c.name, got, [3]string{c.from, c.sound, c.langs})
		}
	}
}

func TestPictureGrades(t *testing.T) {
	gb := func(n float64) int64 { return int64(n * (1 << 30)) }
	s := Search{Query: "some film", Hits: []Hit{
		{Hash: "web", Name: "Some Film 2021 1080p AMZN WEB-DL DDP5.1 H.264-AAA", Seeds: 40, Size: gb(8)},
		{Hash: "same", Name: "Some Film 2021 1080p BluRay x265 10bit DDP5.1-BBB", Seeds: 300, Size: gb(4)},
		{Hash: "soft", Name: "Some Film 2021 1080p WEBRip x265-CCC", Seeds: 500, Size: gb(2.2)},
		{Hash: "tiny", Name: "Some Film 2021 1080p WEBRip x264-DDD", Seeds: 900, Size: gb(1.5)},
		{Hash: "disc", Name: "Some Film 2021 1080p BluRay REMUX AVC DTS-HD MA 5.1-EEE", Seeds: 80, Size: gb(31)},
	}}
	Rank(&s, Options{})
	w := s.Works[0]
	soft := map[string]string{}
	for _, h := range s.Hits {
		soft[h.Hash] = h.Soft
	}
	if soft["web"] != "" || soft["same"] != "" || soft["soft"] != "a little softer" || soft["tiny"] != "noticeably softer" || soft["disc"] != "" {
		t.Errorf("grades in words: %v", soft)
	}
	// web and same are both full quality: the score (seeders) decides — and
	// then nothing clearly smaller is left that is not softer than "a little".
	if w.Best != "same" || w.Alt != "soft" || w.AltNote != "a little softer" {
		t.Errorf("best %q alt %q %q", w.Best, w.Alt, w.AltNote)
	}
}

func TestParseRelease(t *testing.T) {
	cases := []struct {
		in     string
		kind   string
		title  string
		year   int
		season int
		multi  bool
	}{
		{"Harbor (2023) Season 2 S02 (2160p ATVP WEB-DL x265 HEVC 10bit DDP 5.1 Vyndros)", "show", "Harbor", 2023, 2, false},
		{"Granite Coast (2017) Season 3 S03 (1080p BluRay x265 HEVC 10bit EAC3 5.1 German Ghost)", "show", "Granite Coast", 2017, 3, false},
		{"Driftwood (2017) Season 1-6 S01-S06 (1080p AMZN WEB-DL x265 HEVC 10bit EAC3 5.1 Silence)", "show", "Driftwood", 2017, 0, true},
		{"Copper.Lanterns.S02.2160p.NF.WEB-DL.DDP5.1.DV.HDR.HEVC-NTb", "show", "Copper Lanterns", 0, 2, false},
		{"Until.S01.1080p.ITA-ENG.WEBRip.x265.AAC-V3SP4EV3R", "show", "Until", 0, 1, false},
		{"Marlow.County.S01.1080p.BluRay.x265[eztv.re]", "show", "Marlow County", 0, 1, false},
		{"Kiri - The Lantern of Glass (2012) S01 [1080p x265 HEVC 10bit BluRay Dual Audio AAC] [Prof]", "show", "Kiri - The Lantern of Glass", 2012, 1, false},
		{"[Trix] Embers of Morning S01 [WEB-DL 1080p AV1] (Dual Audio, Multi Subs)", "show", "Embers of Morning", 0, 1, false},
		{"Quorum - Season 1", "show", "Quorum", 0, 1, false},
		{"House of Reeds S04", "show", "House of Reeds", 0, 4, false},
		{"Harbor.S02E03.1080p.WEB.h264-ETHEL", "show", "Harbor", 0, 2, false},
		{"the.bakery.us.s03e01.720p", "show", "The Bakery Us", 0, 3, false},
		{"The.Ferry.Complete.Series.1080p", "show", "The Ferry", 0, 0, true},
		{"Copper.Vale.Part.Two.2024.2160p.WEB-DL.DDP5.1.Atmos.DV.HDR.H.265-GRP[TGx]", "movie", "Copper Vale Part Two", 2024, 0, false},
		{"Moth-Man (2002) (2160p BluRay x265 HEVC 10bit HDR AAC 7.1 Tigole)", "movie", "Moth-Man", 2002, 0, false},
		{"Baker's Dozen (2001) (2160p BluRay x265 10bit HDR DTS-HD MA 5.1 r00t)", "movie", "Baker's Dozen", 2001, 0, false},
		{"Left Fork [2003] 1080p BluRay HEVC x265 10Bit DTS AC3 (UKBandit)", "movie", "Left Fork", 2003, 0, false},
		{"Lakefront (2013)-Some Actor-1080p-H264-AC 3 (DolbyDigital-5.1) & uploader", "movie", "Lakefront", 2013, 0, false},
		{"Ferry Pilot 1976 REMASTERED 1080p BluRay HEVC x265 5.1 BONE.mkv", "movie", "Ferry Pilot", 1976, 0, false},
		{"www.UIndex.org    -    Blue Hall 2016 1080p BluRay x264-OFT", "movie", "Blue Hall", 2016, 0, false},
		{"Lagoon (2026) 2160p H265 HDR DV iTA EnG AC3 Sub iTA EnG-MIRCrew.mkv", "movie", "Lagoon", 2026, 0, false},
		{"Harbor.Light.2049.2017.1080p.BluRay", "movie", "Harbor Light 2049", 2017, 0, false},
		{"2001.A.Long.Crossing.1968.2160p", "movie", "2001 A Long Crossing", 1968, 0, false},
		{"Monsoon.Road.1979.Theatrical.HDR.2160p.UHD.BluRay.x265.HEVC.EAC3-SARTRE", "movie", "Monsoon Road", 1979, 0, false},
		{"M.A.P.S.2024.S01E01.1080p.WEB.mkv", "show", "M.A.P.S.", 2024, 1, false},
		{"Q.T.the.Extra-Ordinary.1982.1080p", "movie", "Q.T. the Extra-Ordinary", 1982, 0, false},
		{"The.Lamplighter.PROPER.2015.Bluray.2160p.AV1.HDR10.DV.TrueHD.7.1-UH", "movie", "The Lamplighter", 2015, 0, false},
		{"Frost.EXTENDED.REPACK.1995.1080p.BluRay.x264-GRP", "movie", "Frost", 1995, 0, false},
		{"The.Proper.Thing.2019.1080p.WEB-DL", "movie", "The Proper Thing", 2019, 0, false},
		{"Show.S01.S02.COMPLETE.1080p", "show", "Show", 0, 0, true},
		{"Jonah Brightwater and the Cartographers 2023 Seasons 1 and 2 Complete 1080p WEB x264 [i_", "show", "Jonah Brightwater and the Cartographers", 2023, 0, true},
		{"Jonah Brightwater And The Cartographers - Season 03 (2026) [COMPLETE] 1080p DSNP Rip x265 ita eng AAC Sub ita eng[Pir8]", "show", "Jonah Brightwater And The Cartographers", 0, 3, false},
		{"Some Show (2019) Season 1 & 2 1080p", "show", "Some Show", 2019, 0, true},
		{"Some.Show.Seasons.1.to.3.720p", "show", "Some Show", 0, 0, true},
		{"Some.Show.S01.+.S02.1080p", "show", "Some Show", 0, 0, true},
		{"Some Show Seasons 2 1080p", "show", "Some Show", 0, 2, false},
		{"Him and Her and Everyone They Know 2005 1080p BluRay", "movie", "Him and Her and Everyone They Know", 2005, 0, false},
		{"Baker's 11 and 12 2004 1080p", "movie", "Baker's 11 and 12", 2004, 0, false},
		{"1931.S02.1080p", "show", "1931", 0, 2, false},
		{"Old Cartoons Collection v2", "", "", 0, 0, false},
		{"ubuntu-24.04.1-desktop-amd64.iso", "", "", 0, 0, false},
		{"", "", "", 0, 0, false},
	}
	for _, c := range cases {
		r := parseRelease(c.in)
		if r.Kind != c.kind || r.Title != c.title || r.Year != c.year || r.Season != c.season || r.Multi != c.multi {
			t.Errorf("%q\n got  %+v\n want {Kind:%s Title:%s Year:%d Season:%d Multi:%v}", c.in, r, c.kind, c.title, c.year, c.season, c.multi)
		}
	}
}
