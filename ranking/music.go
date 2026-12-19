package ranking

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/marrasen/veil/programs"
)

// Music. A name says who made it, what it is called, and how the sound is
// stored: "Artist - Album (2024) [FLAC] 24-96", or as release groups write it,
// "Artist-Album-WEB-FLAC-2024-GRP". Copies are grouped by artist and title,
// and inside a title by format, as films are by resolution.

// The formats a copy can have, as Hit.Quality says them.
const (
	musFLAC  = "FLAC"        // and others that lose nothing, at a CD's quality
	musHiRes = "FLAC 24-bit" // finer than a CD, and about three times as large
	musHigh  = "MP3 320"     // and others as good: V0, AAC 256, Opus
	musMP3   = "MP3"         // with no bitrate named
	musLow   = "MP3 low"     // 192 or less
)

// Folds of music, beside FoldOther.
const (
	FoldSingles     = "singles"
	FoldCollections = "collections" // discographies and the like
	FoldConcerts    = "concerts"    // video: concerts and music videos
)

// Seeders enough for music, which fewer people share than films.
const healthyMusic = 5

// musicOrder is the formats Best is picked from, the wanted one first.
func (o Options) musicOrder() []string {
	if o.PreferMP3 {
		return []string{musHigh, musMP3, musFLAC, musHiRes, musLow, ""}
	}
	return []string{musFLAC, musHiRes, musHigh, musMP3, musLow, ""}
}

// song is one hit read as music.
type song struct {
	hit           *Hit
	artist, title string
	year          int
	kind          string // "album" | "ep" | "single" | "soundtrack" | "collection" | "" not said
	format        string // a rung: musFLAC, …, or ""
	says          string // the format as Veil shows it: "AAC 256"
	from          string // "cd" | "web" | "vinyl" | "sacd" | "tape" | ""
	edition       string
	sign          bool // the name says it is music
	video         bool
	concert       bool
	note          string
	score         int
}

var (
	musExtRE    = regexp.MustCompile(`(?i)\.(flac|mp3|m4a|m4b|wav|ape|ogg|opus|torrent|zip|rar|7z)$`)
	musDashRE   = regexp.MustCompile(`[\x{2010}-\x{2015}\x{2212}]`)
	musJoinRE   = regexp.MustCompile(`\s+-+\s+|\s+-+|-+\s+`)
	musLeadRE   = regexp.MustCompile(`^\s*(?:\[[^\]]*\]|\([^)]*\)|【[^】]*】)\s*-?\s*`)
	musRangeRE  = regexp.MustCompile(`[\[(]?\b(?:19|20)\d{2}\s*[-–—]\s*(?:(?:19|20)\d{2}|\d{2}\b|present|now)[\])]?`)
	musVideoRE  = regexp.MustCompile(`(?i)\b(?:2160p|1080[pi]|720p|576p|480p|360p|x\s?26[45]|h\s?26[45]|hevc|avc|xvid|divx|bd-?rip|br-?rip|hdtv|dvd-?rip|hdrip|web-?dl|mkv|mp4|avi|dvd[59]?|ntsc|pal|bdremux|remux)\b`)
	musDiscRE   = regexp.MustCompile(`(?i)\bblu-?ray\b`)
	musEpisode  = regexp.MustCompile(`(?i)\bS\d{1,2}\s?E\d{1,4}\b|\bS\d{1,2}\b.*\bcomplete\b|\bseason \d`)
	musConcert  = regexp.MustCompile(`(?i)\b(?:live|concert|concierto|tour|unplugged|festival|in concert|music videos?|official videos?|videoclips?|mv)\b`)
	musHiResRE  = regexp.MustCompile(`(?i)\b24\s?-?b(?:its?)?\b|\b24\s?[-/ ]\s?(?:44|48|88|96|176|192)(?:\b|[.,k])|\b(?:88|96|176|192)(?:[.,]\d)?\s?khz\b|\bhi-?res\b|\bdsd\d*\b|\bdsf\b|\bdff\b|\bsacd\b`)
	musLosslsRE = regexp.MustCompile(`(?i)\b(flac|alac|wav|ape|wavpack|wv|aiff|lossless)\d*\b`)
	musBitsRE   = regexp.MustCompile(`(?i)\b(\d{2,3})\s?k(?:bps|bits?|b/s)?\b`)
	musRateRE   = regexp.MustCompile(`\b(320|256|224|192|160|128|96|64)\b`)
	musLossyRE  = regexp.MustCompile(`(?i)\b(mp3|aac|m4a|ogg|vorbis|opus)`)
	musVBRRE    = regexp.MustCompile(`(?i)\bv([0-2])\b`)
	musCollRE   = regexp.MustCompile(`(?i)\b(?:discograph\w*|discografia|дискография|complete (?:albums?|studio|works|collection|recordings)|(?:studio |complete )?albums collection|all albums|\d+ (?:studio )?albums)\b`)
	musTrackRE  = regexp.MustCompile(`(?i)\b(?:ost|o\.s\.t|(?:original )?(?:motion picture |television |game |series )?(?:soundtrack|score))\b`)
	musEPRE     = regexp.MustCompile(`\bEP\b|\bE\.P\.|[-(\[ ]ep[-)\] ]`)
	musSingleRE = regexp.MustCompile(`(?i)(?:^|[\s(\[-])(?:cd[ms]|maxi|single|singles)(?:$|[\s)\]-])`)
	musBookRE   = regexp.MustCompile(`(?i)\b(?:audio ?books?|epub|pdf|mobi|azw3|unabridged|abridged|m4b|narrated)\b`)
	musSoftRE   = regexp.MustCompile(`(?i)\b(?:vsti?[23]?|kontakt|sample pack|samples|loops|midi|presets?|aax|serum|keygen|crack(?:ed)?|portable|setup|repack|fitgirl|windows|macos|android|apk|x64|x86|nsw|ps[2345]|xbox|karaoke|multitracks?|stems)\b`)
	musWebRE    = regexp.MustCompile(`(?i)\bweb\b`)
	musVinylRE  = regexp.MustCompile(`(?i)\b(?:vinyl(?:-?rip)?|[2-9]?lp(?:-?rip)?|lp-?rip)\b`)
	musCDRE     = regexp.MustCompile(`(?i)\b(?:[2-9]?x?cd(?:-?rip|da)?|eac|cue|redbook)\b`)
	musTapeRE   = regexp.MustCompile(`(?i)\b(?:cassette|tape-?rip)\b`)
	// Editions, in the order looked for.
	musEditions = []struct {
		re   *regexp.Regexp
		says string
	}{
		{regexp.MustCompile(`(?i)\bsuper deluxe\b`), "Super deluxe edition"},
		{regexp.MustCompile(`(?i)\bdeluxe\b`), "Deluxe edition"},
		{regexp.MustCompile(`(?i)\bexpanded\b`), "Expanded edition"},
		{regexp.MustCompile(`(?i)\banniversary\b`), "Anniversary edition"},
		{regexp.MustCompile(`(?i)\b(?:bonus|japan(?:ese)?) (?:tracks?|edition)\b`), "With bonus tracks"},
		{regexp.MustCompile(`(?i)\bremaster(?:ed)?\b`), "Remastered"},
	}
	// musEditRE is an edition's words at the end of a title, with their
	// brackets: not part of what it is called.
	musEditRE  = regexp.MustCompile(`(?i)[\s\-,]*[(\[]?\s*(?:(?:the\s+)?(?:\d{4}\s+|\d{1,3}(?:st|nd|rd|th)\s+)?(?:super deluxe|deluxe|expanded|anniversary|special|limited|collector'?s|bonus tracks?|japan(?:ese)?|remaster(?:ed)?|explicit|complete|platinum)(?:\s+(?:edition|version|remaster(?:ed)?|deluxe|expanded|\d{4}))*)\s*[)\]]?\s*$`)
	musGuestRE = regexp.MustCompile(`(?i)\s*[(\[]\s*(?:feat|ft|featuring|with)\b[^)\]]*[)\]]`)
	// musHardRE ends a title wherever it stands.
	musHardRE    = regexp.MustCompile(`(?i)\b(?:flac\d*|alac|mp3|aac|m4a|lossless|lossy|\d{2,3}\s?kbps|\d{2,3}k|(?:16|24)\s?-?\s?bits?|\d{2,3}(?:[.,]\d)?\s?khz|hi-?res|dsd\d*|sacd|vinyl-?rip|cd-?rip|web-?(?:flac|rip)|discograph\w*|discografia|дискография|complete studio albums|` + relRealQual + `)\b`)
	musCatalogRE = regexp.MustCompile(`^\s*\([A-Z0-9 ]*\d[A-Z0-9 ]*\)\s*$`)
	musYearAtRE  = regexp.MustCompile(`^\s*[(\[](?:19|20)\d{2}[)\]]\s*`)
	musScoreRE   = regexp.MustCompile(`(?i)\s*[(\[]?\s*(?:(?:the )?(?:original|official) )?(?:motion picture |television |game |series )?(?:soundtrack|score)(?: album)?\s*[)\]]?\s*$`)
	musRoundRE   = regexp.MustCompile(`\(([^)]*)\)`)
	// musTailRE is a word about the release at the very end of a title.
	musTailRE = regexp.MustCompile(`[\s\-,]+(?:EP|E\.P\.|LP|CDS|CDM|CD|\dCD|WEB|OST|VINYL|Vinyl|Single|SINGLE|Album|ALBUM)$`)
)

// musTags are the words a part of a name is made of where it only describes
// the release.
var musTags = map[string]bool{"flac": true, "alac": true, "wav": true, "ape": true, "mp3": true, "aac": true, "m4a": true,
	"ogg": true, "opus": true, "lossless": true, "lossy": true, "web": true, "cd": true, "cds": true, "cdm": true, "cdr": true, "2cd": true,
	"3cd": true, "4cd": true, "5cd": true, "cdrip": true, "cdda": true, "vinyl": true, "lp": true, "2lp": true, "3lp": true, "ep": true, "single": true,
	"album": true, "ost": true, "bit": true, "bits": true, "16bit": true, "24bit": true, "16bits": true, "24bits": true, "khz": true, "kbps": true,
	"320kbps": true, "256kbps": true, "v0": true, "v2": true, "vbr": true, "cbr": true, "eac": true, "log": true, "cue": true, "tracks": true,
	"image": true, "hi": true, "res": true, "hires": true, "dsd": true, "sacd": true, "retail": true, "promo": true, "advance": true,
	"reissue": true, "remastered": true, "deluxe": true, "edition": true, "discography": true, "torrent": true, "16": true, "24": true,
	"320": true, "256": true, "192": true, "44": true, "48": true, "88": true, "96": true, "proper": true, "repack": true, "bluray": true,
	"full": true, "soundtrack": true, "remaster": true, "reissued": true, "digital": true, "media": true}

func musYear(s string) int {
	if len(s) != 4 {
		return 0
	}
	y, err := strconv.Atoi(s)
	if err != nil || y < 1900 || y > time.Now().Year()+1 {
		return 0
	}
	return y
}

// allTags says every word of s describes a release, rather than naming it.
func allTags(s string) bool {
	ws := tokens(s)
	for _, w := range ws {
		if !musTags[w] && musYear(w) == 0 && !(len(w) == 1 && w >= "0" && w <= "9") {
			return false
		}
	}
	return true
}

// cutTags is the part of s before the words that describe the release, and
// whether there were any.
func cutTags(s string) (string, bool) {
	end := len(s)
	if i := strings.IndexAny(s, "[{【"); i > 0 {
		end = i
	}
	if m := musHardRE.FindStringIndex(s); m != nil && m[0] < end {
		end = m[0]
	}
	for _, m := range musRoundRE.FindAllStringSubmatchIndex(s, -1) {
		if m[0] > 0 && m[0] < end && allTags(s[m[2]:m[3]]) {
			end = m[0]
			break
		}
	}
	// A year with nothing but tags after it.
	for _, m := range yearsIn(s[:end]) {
		if m[0] > 0 && allTags(s[m[1]:end]) {
			end = m[0]
			break
		}
	}
	return s[:end], end < len(s)
}

// tidyTitle takes editions, guests and tags off the end of a title.
func tidyTitle(s string) string {
	s = musGuestRE.ReplaceAllString(s, "")
	for range 4 {
		was := s
		s = strings.TrimRight(s, " -_.,([{+&")
		for _, re := range []*regexp.Regexp{musEditRE, musScoreRE, musTailRE} {
			if t := re.ReplaceAllString(s, ""); strings.TrimSpace(t) != "" {
				s = t
			}
		}
		if s == was {
			break
		}
	}
	return strings.TrimSpace(s)
}

// readSong reads a name as music.
func readSong(h *Hit) *song {
	r := &song{hit: h}
	ext := strings.ToLower(strings.TrimPrefix(musExtRE.FindString(strings.TrimSpace(h.Name)), "."))
	raw := strings.TrimSpace(musExtRE.ReplaceAllString(strings.TrimSpace(h.Name), ""))
	raw = strings.TrimSpace(relSiteRE.ReplaceAllString(raw, ""))
	raw = musDashRE.ReplaceAllString(raw, "-")
	scene := !strings.Contains(raw, " ")
	s := raw
	if m := musRangeRE.FindStringIndex(s); m != nil && m[0] > 0 {
		// "1998-2024" is everything from those years.
		r.kind = "collection"
		s = s[:m[0]] + " [] " + s[m[1]:]
	}
	s = strings.ReplaceAll(s, "_", " ")
	if scene {
		s = strings.NewReplacer(".", " ", "-", " - ").Replace(s)
	}
	s = relSpaceRE.ReplaceAllString(s, " ")
	for range 4 {
		m := musLeadRE.FindStringIndex(s)
		if m == nil || m[1] >= len(s) {
			break
		}
		s = s[m[1]:]
	}
	s = strings.TrimSpace(s)

	var parts []string
	spare := ""
	for _, p := range musJoinRE.Split(s, -1) {
		if len(parts) > 1 && musCatalogRE.MatchString(p) {
			continue
		}
		// "Artist - (2024) Album".
		if m := musYearAtRE.FindStringIndex(p); m != nil && m[1] < len(p) && !allTags(p[m[1]:]) {
			p = p[m[1]:]
		}
		cut, more := cutTags(p)
		cut = strings.TrimSpace(cut)
		if strings.TrimSpace(p) == "" {
			continue
		}
		if allTags(p) {
			if spare == "" && len(parts) == 1 {
				spare = cut // an album may be called "1989"
			}
			if len(parts) > 1 {
				break
			}
			continue
		}
		if cut != "" {
			parts = append(parts, cut)
		}
		if more {
			break
		}
	}
	if len(parts) == 1 && spare != "" && r.kind == "" {
		parts = append(parts, spare)
	}
	switch len(parts) {
	case 0:
		r.title = cleanTitle(s)
	case 1:
		r.title = cleanTitle(tidyTitle(parts[0]))
	default:
		r.artist, r.title = cleanTitle(parts[0]), cleanTitle(tidyTitle(strings.Join(parts[1:], " - ")))
	}
	if r.title == "" {
		r.title = cleanTitle(h.Name)
	}

	// What describes the release is looked for in the rest of the name.
	rest := relSpaceRE.ReplaceAllString(strings.ReplaceAll(raw, "_", " "), " ")
	if scene {
		rest = strings.ReplaceAll(rest, ".", " ")
	}
	for _, p := range parts {
		p, _ = strings.CutSuffix(tidyTitle(p), " ")
		if p != "" {
			rest = strings.Replace(rest, p, " ", 1)
		}
	}
	if musLosslsRE.MatchString(ext) || musLossyRE.MatchString(ext) {
		rest += " " + ext
	}
	// The year: one in brackets, else the last that isn't the title.
	for _, m := range regexpYears.FindAllStringSubmatch(rest, -1) {
		if y := musYear(m[2]); y > 0 && (r.year == 0 || m[1] != "") {
			r.year = y
			if m[1] != "" {
				break
			}
		}
	}
	if r.kind == "collection" {
		r.year = 0
	}
	r.readFormat(rest)
	r.readKind(rest, raw)
	for _, e := range musEditions {
		if e.re.MatchString(rest) {
			r.edition = e.says
			break
		}
	}
	r.judge(raw)
	return r
}

// regexpYears finds years, with the bracket before one.
var regexpYears = regexp.MustCompile(`([\[(]?)\b((?:19|20)\d{2})\b`)

func (r *song) readFormat(rest string) {
	lossy := strings.ToUpper(musLossyRE.FindString(rest))
	if lossy == "M4A" {
		lossy = "AAC"
	}
	if lossy == "VORBIS" {
		lossy = "OGG"
	}
	if lossy == "OPUS" {
		lossy = "Opus"
	}
	hires := musHiResRE.MatchString(rest)
	lossless := strings.ToUpper(musLosslsRE.FindString(rest))
	switch {
	case lossless != "" || hires && lossy == "":
		name := strings.TrimRight(lossless, "0123456789")
		if name == "" || name == "LOSSLESS" {
			name = "Lossless"
			if strings.Contains(strings.ToLower(rest), "dsd") || strings.Contains(strings.ToLower(rest), "sacd") {
				name = "DSD"
			}
		}
		r.format, r.says = musFLAC, name
		if hires {
			r.format = musHiRes
			if name != "DSD" {
				r.says += " 24-bit"
			}
		}
	default:
		rate := 0
		if m := musBitsRE.FindStringSubmatch(rest); m != nil {
			rate, _ = strconv.Atoi(m[1])
		} else if m := musRateRE.FindStringSubmatch(rest); m != nil && (lossy != "" || m[1] == "320") {
			rate, _ = strconv.Atoi(m[1])
		}
		if rate < 32 || rate > 500 {
			rate = 0
		}
		v := musVBRRE.FindStringSubmatch(rest)
		if lossy == "" && rate == 0 && (v == nil || v[1] != "0") {
			return
		}
		if lossy == "" {
			lossy = "MP3"
		}
		r.says = lossy
		switch {
		case rate > 0:
			r.says += " " + strconv.Itoa(rate)
		case v != nil:
			r.says += " V" + v[1]
		}
		switch {
		case rate >= 256, rate == 0 && v != nil && v[1] == "0", rate == 0 && lossy != "MP3", rate >= 128 && lossy != "MP3":
			r.format = musHigh
		case rate == 0:
			r.format = musMP3
		default:
			r.format = musLow
		}
	}
	r.sign = true
}

func (r *song) readKind(rest, raw string) {
	switch {
	case musVinylRE.MatchString(rest):
		r.from = "vinyl"
	case strings.Contains(strings.ToLower(rest), "sacd"):
		r.from = "sacd"
	case musWebRE.MatchString(rest):
		r.from = "web"
	case musCDRE.MatchString(rest):
		r.from = "cd"
	case musTapeRE.MatchString(rest):
		r.from = "tape"
	}
	r.sign = r.sign || r.from != ""
	switch {
	case r.kind == "collection" || musCollRE.MatchString(raw):
		r.kind = "collection"
		r.sign = r.sign || musCollRE.MatchString(raw)
	case musTrackRE.MatchString(raw):
		r.kind, r.sign = "soundtrack", true
	case musEPRE.MatchString(rest):
		r.kind, r.sign = "ep", true
	case musSingleRE.MatchString(rest):
		r.kind, r.sign = "single", true
	}
	if r.kind == "" && r.format != "" && r.hit.Size > 0 {
		// One song is a tenth of an album: the size tells them apart.
		one := map[string]int64{musFLAC: 75e6, musHiRes: 160e6}[r.format]
		if one == 0 {
			one = 22e6
		}
		if r.hit.Size < one {
			r.kind = "single"
		}
	}
	// "WEB" beside a picture's size is a film's word.
	disc := musDiscRE.MatchString(raw) && r.format == ""
	r.video = musVideoRE.MatchString(raw) || disc || musEpisode.MatchString(raw)
	if musHighResAudio(raw, r) {
		r.video = false
	}
	r.concert = r.video && !musEpisode.MatchString(raw) && musConcert.MatchString(raw)
}

// musHighResAudio says a name with a disc's words is sound all the same:
// "DVD-Audio", or a Blu-ray's sound as FLAC with no picture size.
func musHighResAudio(raw string, r *song) bool {
	l := strings.ToLower(raw)
	return strings.Contains(l, "dvd-audio") || strings.Contains(l, "dvd-a ") || strings.Contains(l, "blu-ray audio") ||
		r.format == musFLAC && !musPictureRE.MatchString(raw)
}

var musPictureRE = regexp.MustCompile(`(?i)\b(?:\d{3,4}[pi]|x\s?26[45]|h\s?26[45]|hevc|avc|xvid|divx|mkv|mp4|avi|hdtv|(?:bd|br|dvd|hd)-?rip|web-?dl|dvd[59]?|ntsc|pal|bdremux|remux)\b`)

// judge scores a copy, and says why it can never be Best.
func (r *song) judge(raw string) {
	h := r.hit
	s := 12 * math.Log2(1+float64(max(h.Seeds, 0)))
	if h.Seeds <= 0 {
		s -= 20
	}
	if r.from == "vinyl" || r.from == "tape" {
		s -= 6 // a record's own noise comes along
	}
	switch {
	case programs.Is(h.Name) && !strings.HasSuffix(strings.ToLower(h.Name), ".com"):
		r.note = "a program, not music — likely malware"
	case r.video:
		r.note = "a video, not music"
	case musBookRE.MatchString(raw):
		r.note = "a book, not music"
	case musSoftRE.MatchString(raw):
		r.note = "a program or parts for making music, it seems"
	case !r.sign && r.artist == "":
		r.note = "the name doesn't say it is music"
	case h.Seeds <= 0:
		r.note = "no seeders"
	case h.Size > 0 && h.Size < 1e6:
		r.note = "far too small to be music"
	}
	if r.note != "" && h.Seeds > 0 {
		s -= 100
	}
	r.score = int(s)
}

func (r *song) healthy() bool { return r.note == "" && r.hit.Seeds >= healthyMusic }

// noisy says the sound was recorded off a record or a tape.
func (r *song) noisy() bool { return r.from == "vinyl" || r.from == "tape" }

func (r *song) fromWords() string {
	switch r.from {
	case "cd":
		return "From the CD"
	case "web":
		return "From an online store"
	case "vinyl":
		return "Recorded from vinyl"
	case "sacd":
		return "From the Super Audio CD"
	case "tape":
		return "Recorded from tape"
	}
	return ""
}

// key groups copies of one thing. Artist and title count together: some
// names don't tell where one ends.
func (r *song) key() string {
	k := matchKey(r.artist + " " + r.title)
	switch r.kind {
	case "collection":
		return "c|" + k
	case "single", "ep":
		return r.kind + "|" + k
	}
	return "a|" + k
}

// LooksLikeMusic says a torrent's name is one of music, or of a concert.
func LooksLikeMusic(name string) bool {
	r := readSong(&Hit{Name: name, Seeds: 1})
	return r.note == "" && r.sign || r.concert
}

// RankMusic fills s.Works as Rank does, reading the names as music.
func RankMusic(s *Search, o Options) {
	groups := map[string][]*song{}
	var order []string
	var videos []int
	for i := range s.Hits {
		h := &s.Hits[i]
		r := readSong(h)
		if r.video {
			videos = append(videos, i)
			continue
		}
		h.Quality, h.Score, h.Note = r.says, r.score, r.note
		h.From, h.Sound = r.fromWords(), r.edition
		k := r.key()
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], r)
	}
	q := musicWords(s.Query)
	var works []Work
	for _, k := range order {
		works = append(works, musicWork(k, groups[k], q, o))
	}
	works = append(works, rankVideos(s, videos, q, o)...)

	count := map[string]int{}
	for _, w := range works {
		count[w.Fold]++
	}
	// What was asked for comes out of its group, and so does the first
	// group with something in it where nothing else is there.
	open := ""
	switch {
	case musCollRE.MatchString(s.Query):
		open = FoldCollections
	case musConcert.MatchString(s.Query):
		open = FoldConcerts
	}
	if open == "" || count[open] == 0 {
		open = ""
		if count[""] == 0 {
			for _, f := range []string{FoldSingles, FoldCollections, FoldConcerts, FoldOther} {
				if count[f] > 0 {
					open = f
					break
				}
			}
		}
	}
	for i := range works {
		if open != "" && works[i].Fold == open {
			works[i].Fold = ""
		}
	}
	folds := []string{"", FoldSingles, FoldCollections, FoldConcerts, FoldOther}
	sort.SliceStable(works, func(i, k int) bool {
		a, b := works[i], works[k]
		if x, y := slices.Index(folds, a.Fold), slices.Index(folds, b.Fold); x != y {
			return x < y
		}
		if (a.Best == "") != (b.Best == "") {
			return a.Best != ""
		}
		if a.Match != b.Match {
			return a.Match > b.Match
		}
		return a.Health > b.Health
	})
	s.Works = works
}

// musicWork makes a work of the copies of one thing.
func musicWork(key string, rels []*song, q []string, o Options) Work {
	sort.SliceStable(rels, func(i, j int) bool {
		if rels[i].score != rels[j].score {
			return rels[i].score > rels[j].score
		}
		return rels[i].hit.Seeds > rels[j].hit.Seeds
	})
	// The commonest name, and one that tells the artist from the title
	// before one that doesn't. The year is the first one said, as later
	// ones are new editions.
	names := map[string]int{}
	best, bestN := rels[0], -1
	year, kind := 0, ""
	for _, r := range rels {
		n := r.artist + "\x00" + r.title
		names[n]++
		have := names[n]
		if r.artist != "" {
			have += 1000
		}
		if have > bestN {
			best, bestN = r, have
		}
		if r.year > 0 && (year == 0 || r.year < year) {
			year = r.year
		}
		if kind == "" {
			kind = r.kind
		}
	}
	w := Work{Key: key, Kind: "music", Title: best.title, Year: year}
	w.Label = best.title
	if best.artist != "" {
		w.Label = best.artist + " – " + best.title
	}
	switch {
	case kind == "collection":
		w.Label += " · collection"
	case year > 0:
		w.Label += " (" + strconv.Itoa(year) + ")"
	}
	switch kind {
	case "ep":
		w.Label += " · EP"
	case "single":
		w.Label += " · single"
	case "soundtrack":
		w.Label += " · soundtrack"
	}

	reps := map[string]*song{}
	for _, f := range o.musicOrder() {
		var rep *song
		for _, r := range rels {
			if r.format != f {
				continue
			}
			if rep == nil || (!rep.healthy() && (r.healthy() || rep.note != "" && r.note == "")) ||
				rep.healthy() && r.healthy() && rep.noisy() && !r.noisy() {
				rep = r
			}
		}
		if rep == nil || f == "" && len(w.Rungs) > 0 {
			continue // an unknown format only when nothing better exists
		}
		reps[f] = rep
		w.Rungs = append(w.Rungs, Rung{Quality: rep.says, Hash: rep.hit.Hash})
	}
	top := pickMusic(reps, o)
	if top != nil {
		w.Best, w.Health = top.hit.Hash, top.score
		if top.hit.Seeds < healthyMusic {
			w.WhyNot = "the best there is, but few seeders"
		} else if first := reps[o.musicOrder()[0]]; first != nil && first != top && first.note == "" {
			w.WhyNot = "the " + first.says + " has only " + count(first.hit.Seeds, "seeder")
		}
		switch top.format {
		case musLow:
			w.BestNote = "Low quality only"
		case "":
			w.BestNote = "Format not said"
		}
		if high := reps[musHigh]; high != nil && high.healthy() && (top.format == musFLAC || top.format == musHiRes) &&
			high.hit.Size > 0 && high.hit.Size*10 <= top.hit.Size*7 {
			w.Alt = high.hit.Hash
		}
		at := slices.IndexFunc(w.Rungs, func(g Rung) bool { return g.Hash == w.Best })
		g := w.Rungs[at]
		w.Rungs = slices.Insert(slices.Delete(w.Rungs, at, at+1), 0, g)
	} else {
		w.Health = rels[0].score - 100
	}
	for _, h := range []string{w.Best, w.Alt} {
		if h != "" {
			w.Hashes = append(w.Hashes, h)
		}
	}
	for _, r := range rels {
		if r.hit.Hash != w.Best && r.hit.Hash != w.Alt {
			w.Hashes = append(w.Hashes, r.hit.Hash)
		}
	}
	w.Match = musicMatch(q, best.artist, best.title, year)
	switch {
	case w.Best == "" || w.Match < strongMatch:
		w.Fold = FoldOther
	case kind == "collection":
		w.Fold = FoldCollections
	case kind == "single":
		w.Fold = FoldSingles
	}
	return w
}

func count(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + one + "s"
}

// pickMusic is the copy to take: the first format wanted that has enough
// seeders, or the one that weighs best where none has.
func pickMusic(reps map[string]*song, o Options) *song {
	order := o.musicOrder()
	for _, f := range order {
		if r := reps[f]; r != nil && r.healthy() && f != musLow && f != "" {
			return r
		}
	}
	var top *song
	best := 0
	for i, f := range order {
		r := reps[f]
		if r == nil || r.note != "" {
			continue
		}
		if s := r.score + 4*(len(order)-i); top == nil || s > best {
			top, best = r, s
		}
	}
	return top
}

// rankVideos ranks the videos among s's hits, at the places videos says. Of
// them concerts and music videos have a group; the rest are something else.
func rankVideos(s *Search, videos []int, q []string, o Options) []Work {
	sub := Search{Query: s.Query}
	concert := map[string]bool{}
	for _, i := range videos {
		h := s.Hits[i]
		concert[h.Hash] = readSong(&h).concert
		if concert[h.Hash] {
			// The sound's format would have Rank take it for an album.
			h.Name = musSoundRE.ReplaceAllString(h.Name, "")
		}
		sub.Hits = append(sub.Hits, h)
	}
	Rank(&sub, o)
	for k, i := range videos {
		name := s.Hits[i].Name
		s.Hits[i] = sub.Hits[k]
		s.Hits[i].Name = name
		if !concert[sub.Hits[k].Hash] {
			s.Hits[i].Note = "a video, not music"
		}
	}
	for i := range sub.Works {
		w := &sub.Works[i]
		w.Key = "v|" + w.Key
		w.Match = musicMatch(q, "", w.Title, w.Year)
		w.Fold = FoldOther
		if len(w.Hashes) > 0 && concert[w.Hashes[0]] && w.Match >= strongMatch {
			w.Fold = FoldConcerts
			continue
		}
		// Not what was looked for: nothing in it is Best.
		w.Best, w.Alt, w.BestNote, w.WhyNot = "", "", "", ""
	}
	return sub.Works
}

var musSoundRE = regexp.MustCompile(`(?i)\b(?:flac|mp3|24-?bit|16-?bit|album|soundtrack|ost)(?:\d\.\d)?\b`)

// musicWords are the query's words without those that name a format.
func musicWords(q string) []string {
	var out []string
	for _, w := range matchWords(q) {
		switch w {
		case "flac", "mp3", "lossless", "320", "320kbps", "24bit", "album", "discography", "vinyl", "ep", "single", "aac":
			continue
		}
		out = append(out, w)
	}
	if len(out) == 0 {
		return matchWords(q)
	}
	return out
}

// musicMatch is how well a work matches the words looked for, from 0 to
// 120: 120 is the artist and the title, 110 the title, 100 the artist, less
// where a title has more words, and under strongMatch where words are missing.
func musicMatch(q []string, artist, title string, year int) int {
	if len(q) == 0 {
		return 100
	}
	a, t := matchWords(artist), matchWords(title)
	all := append(slices.Clone(a), t...)
	if year > 0 {
		all = append(all, strconv.Itoa(year))
	}
	found := 0
	for _, w := range q {
		if slices.Contains(all, w) {
			found++
		}
	}
	if found < len(q) {
		return found * 50 / len(q)
	}
	covers := func(of []string) bool {
		return len(of) > 0 && !slices.ContainsFunc(of, func(w string) bool { return !slices.Contains(q, w) })
	}
	switch {
	case covers(t) && (covers(a) || len(a) == 0):
		return 120
	case covers(t):
		return 110
	case covers(a):
		return 100
	}
	return 80
}
