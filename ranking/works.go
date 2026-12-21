package ranking

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/marrasen/veil/programs"
)

// Search results as works, not rows.
//
// Every hit's name is read (parseRelease) and grouped by what it is: a film
// (title and year), one episode, one season or a pack of several. Inside a
// work every copy gets one score (releaseScore), and the best at each
// resolution forms the ladder Veil shows: only the rungs that exist. Works are
// ordered by how well the title matches the query, then by their best copy.

// rungOrder is the ladder, best resolution first. "SD" covers 480p/576p
// and DVD; "" (unknown resolution) shows only when nothing else exists.
var rungOrder = []string{"2160p", "1080p", "720p", "SD", ""}

// tokens splits a name into lower-case, accent-free words ("Shōgun" →
// "shogun"); every non-letter/digit is a separator.
func tokens(s string) []string {
	s = foldAccents(strings.ToLower(s))
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func isCyrillic(w string) bool {
	for _, r := range w {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

func foldAccents(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

var numberWords = map[string]string{"one": "1", "two": "2", "three": "3", "four": "4", "five": "5", "six": "6",
	"seven": "7", "eight": "8", "nine": "9", "ten": "10", "ii": "2", "iii": "3", "iv": "4"}

var stopWords = map[string]bool{"the": true, "a": true, "an": true, "and": true, "of": true}

// matchWords is a title as comparable words: no articles, numbers as
// digits ("The Ferry" → [ferry], "Part Two" → [part 2]).
func matchWords(title string) []string {
	var out []string
	for _, w := range tokens(title) {
		if stopWords[w] {
			continue
		}
		if d, ok := numberWords[w]; ok {
			w = d
		}
		out = append(out, w)
	}
	return out
}

func matchKey(title string) string { return strings.Join(matchWords(title), " ") }

// ---- one release ---------------------------------------------------------------

// reading is one hit read for ranking.
type reading struct {
	hit     *Hit
	rel     release
	episode int
	res     string // 2160p | 1080p | 720p | SD | ""
	source  string // Remux | BluRay | WEB-DL | WEB | WEBRip | HDRip | HDTV | DVD | CAM | ""
	codec   string // x265 | x264 | AV1 | ""
	hdr     bool   // HDR10, HDR10+, HLG or Dolby Vision named (and not "SDR")
	atmos   bool   // Dolby Atmos named
	repack  bool
	dub     bool // a foreign-language-only release (FRENCH, ITA, …)
	audio   bool // music (FLAC, soundtrack), not a film or show
	clip    bool // a trailer or sample
	book    bool // an ebook or audiobook
	odd     bool // 3D, 60 fps, "AI enhanced", upscaled
	score   int
	sizeOK  string // "" normal | "large" | "small" | "tiny" | "?" unknown
	note    string // why it can never be best, plain words ("" = fine)
	// The plain-words reading (plain.go).
	pic      string // remux | disc | stream | restream | rip | tv | dvd | cam | ""
	service  string // "Netflix", … when the name tags one
	channels string // "7.1" | "5.1" | "2.0" | "1.0" | ""
	dual     bool   // "Dual Audio": the original sound and English
	multi    bool   // "MULTi": several languages in one file
	langs    string // "Japanese + English", "Original + English audio", …
	langTier int    // 3 both in one file · 2 nothing said (the original) · 1 an English dub
	dubOf    string // the language of a dub-only copy that also has the original sound
	grade    int    // gradeA | gradeB | gradeC inside its resolution (gradeRung)
	soft     string // "a little softer" | "noticeably softer" | ""
}

var (
	relEpNumRE = regexp.MustCompile(`(?i)\bS(\d{1,2})\s?E(\d{1,4})`)
	// An episode, or a range of them ("S03E01-10", "S03E01-E10", "S03E01 10 2024").
	relEpRangeRE = regexp.MustCompile(`(?i)\bS(\d{1,2})\s?E(\d{1,4})(?:\s?-\s?E?(\d{1,3})\b|\s(\d{1,2})\s(?:19|20)\d\d\b)?`)
	// Camera copies: never best (CAM/TS/TELESYNC never best).
	relCamWords = map[string]bool{"cam": true, "camrip": true, "hdcam": true, "ts": true, "hdts": true, "telesync": true,
		"tsrip": true, "hdtsrip": true, "tc": true, "telecine": true, "hdtc": true, "scr": true, "screener": true,
		"dvdscr": true, "predvd": true, "predvdrip": true, "workprint": true}
	// Not the film itself: a trailer, a sample, an ebook.
	relClipWords = map[string]bool{"trailer": true, "teaser": true, "sample": true}
	relBookWords = map[string]bool{"epub": true, "pdf": true, "mobi": true, "azw3": true, "audiobook": true}
	relDubWords  = map[string]bool{"french": true, "truefrench": true, "vff": true, "vf2": true, "vfq": true, "german": true,
		"ita": true, "italian": true, "spanish": true, "latino": true, "castellano": true, "hindi": true, "tamil": true,
		"telugu": true, "rus": true, "russian": true, "dubbed": true, "polish": true, "pl": true, "turkish": true,
		"esp": true, "lat": true,
		// Portuguese as the sites write it, and more languages by their
		// full names.
		"dublado": true, "dublada": true, "portugues": true, "portuguese": true, "ptbr": true, "nacional": true,
		"kannada": true, "malayalam": true, "bengali": true, "punjabi": true, "marathi": true, "ukrainian": true,
		"hungarian": true, "czech": true, "dutch": true, "arabic": true, "persian": true, "thai": true}
	relOddWords = map[string]bool{"3d": true, "sbs": true, "60fps": true, "upscaled": true, "upscale": true, "ai3d": true}
	// HDR as release names say it: HDR, HDR10, HDR10+ ("hdr10" once split),
	// HDR10Plus, HLG, DV, DoVi, and the run-together "DVHDR10". Never "HDRip".
	relHDRRE = regexp.MustCompile(`^(?:(?:dv|dovi)?hdr(?:10(?:plus|p)?)?|dv|dovi|hlg)$`)
	// Music, not video: a soundtrack or an album that shares the title.
	relAudioWords = map[string]bool{"soundtrack": true, "ost": true, "discography": true, "album": true}
	// Sound formats mean music only in a name with no sign of a picture:
	// "1080p BluRay FLAC 2.0 x264" is a film with FLAC sound.
	relAudioFormatWords = map[string]bool{"flac": true, "mp3": true, "320kbps": true, "24bit": true, "16bit": true}
)

// readRelease reads quality, source, codec and flags from the words AFTER
// the title (a film called "Cam" is not a camera copy).
func readRelease(h *Hit) *reading {
	r := &reading{hit: h, rel: parseRelease(h.Name)}
	if r.rel.Kind == "show" && !r.rel.Multi {
		if m := relEpRangeRE.FindStringSubmatch(strings.NewReplacer(".", " ", "_", " ").Replace(h.Name)); m != nil {
			s, _ := strconv.Atoi(m[1])
			e, _ := strconv.Atoi(m[2])
			to, _ := strconv.Atoi(m[3] + m[4])
			// "S03E01-10" / "S03E01 10 2024" is the season's episodes 1–10:
			// a season pack, not episode 1 ("S01E01-02" stays episode 1).
			if s == r.rel.Season && !(e == 1 && to >= 4 && to < 100) {
				r.episode = e
			}
		}
	}
	// A leading site or group tag ("[ www.Torrenting.com ] -", "[YTS]",
	// "www.UIndex.org -") is not part of the name: without it the title's
	// words lead, and only the words after them describe the release.
	bare := relSiteRE.ReplaceAllString(strings.TrimSpace(h.Name), "")
	for i := 0; i < 3 && relGroupRE.MatchString(bare); i++ {
		bare = relSiteRE.ReplaceAllString(relGroupRE.ReplaceAllString(bare, ""), "")
	}
	words := tokens(bare)
	if t := tokens(r.rel.Title); len(t) > 0 && len(t) <= len(words) {
		same := true
		for i := range t {
			if t[i] != words[i] {
				same = false
				break
			}
		}
		if same {
			words = words[len(t):]
		}
	}
	explicit, sdr, format := false, false, false
	for i, w := range words {
		next := ""
		if i+1 < len(words) {
			next = words[i+1]
		}
		// A number names the resolution; "4K"/"UHD" only when none does
		// ("1080p UHD BluRay" is a 1080p cut of a UHD disc).
		switch {
		case w == "2160p":
			r.res, explicit = "2160p", true
		case (w == "1080p" || w == "1080i") && !explicit:
			r.res, explicit = "1080p", true
		case w == "720p" && !explicit:
			r.res, explicit = "720p", true
		case (w == "480p" || w == "576p") && !explicit:
			r.res, explicit = "SD", true
		case (w == "4k" || w == "uhd" || w == "4klight") && !explicit:
			r.res = "2160p"
		}
		switch {
		case w == "remux" || w == "bdremux":
			r.source = "Remux"
		case (w == "bluray" || w == "bdrip" || w == "brrip" || (w == "blu" && next == "ray") || w == "bd") && r.source != "Remux":
			r.source = "BluRay"
		case (w == "webdl" || (w == "web" && next == "dl")) && r.source == "":
			r.source = "WEB-DL"
		case (w == "webrip" || (w == "web" && next == "rip")) && r.source == "":
			r.source = "WEBRip"
		case w == "web" && r.source == "":
			r.source = "WEB"
		case w == "hdrip" && r.source == "":
			r.source = "HDRip"
		case w == "hdtv" && r.source == "":
			r.source = "HDTV"
		case (w == "dvdrip" || w == "dvd" || w == "dvd5" || w == "dvd9") && r.source == "":
			r.source = "DVD"
		case relCamWords[w]:
			r.source = "CAM"
		}
		switch {
		case w == "x265" || w == "h265" || w == "hevc" || (w == "h" && next == "265"):
			r.codec = "x265"
		case (w == "x264" || w == "h264" || w == "avc" || (w == "h" && next == "264")) && r.codec == "":
			r.codec = "x264"
		case w == "av1" && r.codec == "":
			r.codec = "AV1"
		}
		// Picture and sound extras (Best prefers them, after resolution).
		// Dolby Vision counts as HDR; a release that says SDR has none.
		switch {
		case relHDRRE.MatchString(w) || (w == "dolby" && next == "vision"):
			r.hdr = true
		case w == "sdr":
			sdr = true
		case w == "atmos":
			r.atmos = true
		}
		if w == "repack" || w == "proper" {
			r.repack = true
		}
		// A named language other than English ("PT-BR" splits in two), or a
		// word in Cyrillic ("BDRip 1080p от New-Team"): a release for another
		// audience, unless it names English too.
		if (relDubWords[w] || (w == "pt" && next == "br") || isCyrillic(w)) &&
			!slices.Contains(words, "eng") && !slices.Contains(words, "english") {
			r.dub = true
		}
		if relOddWords[w] || (w == "ai" && next == "enhanced") {
			r.odd = true
		}
		if relAudioWords[w] {
			r.audio = true
		}
		if relAudioFormatWords[w] {
			format = true
		}
		if relClipWords[w] {
			r.clip = true
		}
		if relBookWords[w] {
			r.book = true
		}
	}
	if format && r.res == "" && r.source == "" && r.codec == "" {
		r.audio = true
	}
	if r.res == "" && r.source == "DVD" {
		r.res = "SD"
	}
	if sdr {
		r.hdr = false
	}
	readPlain(r, words)
	return r
}

// extras ranks what a copy has on top of its resolution: HDR counts before
// Dolby Atmos.
func (r *reading) extras() int {
	n := 0
	if r.hdr {
		n += 2
	}
	if r.atmos {
		n++
	}
	return n
}

// pull is what extras count for when picking: nothing unless the copy has
// plenty of seeders and a normal size, so one that barely has any, or a whole
// disc, doesn't win on HDR over one that downloads at once.
func (r *reading) pull() int {
	if r.hit.Seeds < plentySeeds || r.sizeOK == "large" {
		return 0
	}
	return r.extras()
}

// qualityWords is a release's quality as Veil says it: "2160p HDR
// Atmos", "1080p Atmos", "720p".
func qualityWords(r *reading) string {
	s := r.res
	if r.hdr {
		s += " HDR"
	}
	if r.atmos {
		s += " Atmos"
	}
	return strings.TrimSpace(s)
}

// sizeRange is the size (GB) a release of this kind and resolution
// normally has. An episode is about a quarter of a film; a season pack
// holds 3–15 episodes. x265/AV1 halve the lower bound.
func sizeRange(r *reading) (lo, hi float64) {
	switch r.res {
	case "2160p":
		lo, hi = 4, 40
	case "1080p":
		lo, hi = 1.2, 16
	case "720p":
		lo, hi = 0.5, 6
	case "SD":
		lo, hi = 0.3, 3
	default:
		lo, hi = 0.3, 40
	}
	if r.rel.Kind == "show" {
		lo, hi = lo/4, hi/4
		if r.episode == 0 { // a season or several
			lo, hi = lo*3, hi*15
			if r.rel.Multi {
				hi *= 6
			}
		}
	}
	if r.codec == "x265" || r.codec == "AV1" {
		lo /= 2
	}
	return lo, hi
}

// releaseScore is the one scoring function. Seeders
// count most, with diminishing returns; a known good source, a normal size
// and a sane resolution add; a camera copy, a dub-only or a gimmick release,
// an absurd size or no seeders take away. REPACK/PROPER break ties.
//
//	health   12 × log2(1 + seeders)                      (0 seeders: −20)
//	source   Remux/BluRay/WEB-DL +10 · WEB/WEBRip +8 · HDRip +5 · HDTV +4 · DVD +3 · CAM −100
//	size     normal 0 · large −10 · twice too large −25 · small −10 · a third of normal −40
//	extras   dub-only −30 · 3D/60 fps/upscaled −30 · REPACK/PROPER +1
//	rung     2160p +6 · 1080p +3 · 720p 0 · SD −8 · unknown −4   (the "best" of a work only)
func releaseScore(r *reading) int {
	h := r.hit
	s := 12 * math.Log2(1+float64(max(h.Seeds, 0)))
	if h.Seeds <= 0 {
		s -= 20
	}
	switch r.source {
	case "Remux", "BluRay", "WEB-DL":
		s += 10
	case "WEB", "WEBRip":
		s += 8
	case "HDRip":
		s += 5
	case "HDTV":
		s += 4
	case "DVD":
		s += 3
	case "CAM":
		s -= 100
	}
	r.sizeOK = "?"
	if h.Size > 0 {
		gb := float64(h.Size) / 1e9
		lo, hi := sizeRange(r)
		switch {
		case gb > 2*hi:
			s -= 25
			r.sizeOK = "large"
		case gb > hi:
			s -= 10
			r.sizeOK = "large"
		case gb < lo/3:
			s -= 40
			r.sizeOK = "tiny"
		case gb < lo:
			s -= 10
			r.sizeOK = "small"
		default:
			r.sizeOK = ""
		}
	}
	if r.dub {
		s -= 30
	}
	if r.odd {
		s -= 30
	}
	if r.repack {
		s++
	}
	// A name may end in a web address, which ".com" is no program in.
	program := programs.Is(h.Name) && !strings.HasSuffix(strings.ToLower(h.Name), ".com")
	if r.audio || r.clip || r.book || program {
		s -= 100
	}
	switch {
	case program:
		r.note = "a program, not a film or show — likely malware"
	case r.audio:
		r.note = "music, not a film or show"
	case r.clip:
		r.note = "a trailer or sample, not the film"
	case r.book:
		r.note = "a book, not a film or show"
	case r.source == "CAM":
		r.note = "camera copy — never the best"
	case h.Seeds <= 0:
		r.note = "no seeders"
	case r.sizeOK == "tiny":
		r.note = "far too small for its quality — likely not the film"
	case r.dub && r.dubOf != "":
		r.note = "English not named" // its languages line says which ("French + another language")
	case r.dub:
		r.note = "dubbed, no English audio named"
	case r.odd:
		r.note = "3D, 60 fps or upscaled"
	}
	r.score = int(math.Round(s))
	return r.score
}

// rungBonus weighs the resolutions where no copy has enough seeders.
func (o Options) rungBonus(res string) int {
	switch order := o.order(); res {
	case order[0]:
		return 6
	case order[1]:
		return 3
	case order[2]:
		return 0
	case "SD":
		return -8
	}
	return -4
}

// ---- the query -----------------------------------------------------------------

type query struct {
	words   []string
	year    int
	season  int
	episode int
}

// readQueries reads the words a person typed. A word that looks like a
// year ("1917", "2001", "2049") may be the year OR part of the title, so the
// query has up to two readings: every word as a title word, and — when other
// words remain and the number is a plausible year — the last such word as
// the year. A work is scored under every reading and keeps the better.
func readQueries(q string) []query {
	var base query
	s := " " + strings.NewReplacer(".", " ", "_", " ").Replace(q) + " "
	if m := relEpNumRE.FindStringSubmatchIndex(s); m != nil {
		base.season, _ = strconv.Atoi(s[m[2]:m[3]])
		base.episode, _ = strconv.Atoi(s[m[4]:m[5]])
		s = s[:m[0]] + " " + s[m[1]:]
	} else if m := relSeasonRE.FindStringSubmatchIndex(s); m != nil {
		base.season = firstGroupInt(s, m)
		s = s[:m[0]] + " " + s[m[1]:]
	}
	base.words = matchWords(s)
	out := []query{base}
	for i := len(base.words) - 1; i >= 0; i-- {
		w := base.words[i]
		y, err := strconv.Atoi(w)
		if len(w) != 4 || err != nil || y < 1900 || y > time.Now().Year()+1 || len(base.words) < 2 {
			continue
		}
		a := base
		a.year = y
		a.words = append(append([]string(nil), base.words[:i]...), base.words[i+1:]...)
		out = append(out, a)
		break
	}
	return out
}

// workWords is a work's title as comparable words; a film's without its
// sequel fillers ("Night Ferry Chapter 4" → night ferry 4).
func workWords(w *Work) []string {
	if w.Kind == "movie" {
		return strings.Fields(filmKey(w.Title))
	}
	return matchWords(w.Title)
}

func queryWords(q query, film bool) []string {
	if !film {
		return q.words
	}
	var out []string
	for _, w := range q.words {
		if !fillerWords[w] {
			out = append(out, w)
		}
	}
	return out
}

// titleMatch is the best of matchOne over the query's readings.
func titleMatch(qs []query, w *Work) int {
	best := math.MinInt
	for _, q := range qs {
		best = max(best, matchOne(q, w))
	}
	return best
}

// matchOne is 0–120: 100 = the title IS the query's words, fewer for
// extra title words ("Night Ferry Chapter 3 Homeward" for "night ferry": 84),
// under 50 for a title missing some of the words; ± for a year or
// season/episode the reading names. An exact title always beats a title
// that merely contains the words.
func matchOne(q query, w *Work) int {
	tw := workWords(w)
	qw := queryWords(q, w.Kind == "movie")
	score := 50
	if len(qw) > 0 {
		have := map[string]bool{}
		for _, x := range tw {
			have[x] = true
		}
		common := 0
		for _, x := range qw {
			if have[x] {
				common++
			}
		}
		switch {
		case common == len(qw) && len(tw) == len(qw):
			score = 100
		case common == len(qw):
			score = max(100-8*(len(tw)-len(qw)), 55)
		default:
			score = 49 * common / len(qw)
		}
	}
	if q.year > 0 && w.Kind == "movie" {
		if d := q.year - w.Year; d == 0 {
			score += 10
		} else if d < -1 || d > 1 {
			score -= 30
		}
	}
	if q.season > 0 && w.Kind == "show" {
		switch {
		case w.Season == q.season && w.Episode == q.episode:
			score += 15 // exactly what was asked: the episode, or the season pack
		case w.Season == q.season && q.episode > 0 && w.Episode == 0:
			score += 8 // the season pack holds the episode asked for
		case w.Season == q.season && q.episode == 0:
			score += 5 // one episode of the season asked for
		case w.Multi:
			score += 3
		default:
			score -= 50 // another season or episode than the one asked for
		}
	}
	return score
}

// ---- works ---------------------------------------------------------------------

// fillerWords are dropped from a film's key, so "Night Ferry 4" and "Night
// Ferry Chapter 4" of the same year are one work ("Vol 1" and "Vol 2" still
// differ by their number). Number words are digits already (matchWords: "Part
// Two" → part 2, "II" → 2).
var fillerWords = map[string]bool{"chapter": true, "part": true, "capitolo": true, "chapitre": true, "kapitel": true,
	"vol": true, "volume": true, "episode": true}

func filmKey(title string) string {
	var out []string
	for _, w := range matchWords(title) {
		if !fillerWords[w] {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

func workKey(r *reading) (key string, w Work) {
	t := matchKey(r.rel.Title)
	switch {
	case r.rel.Kind == "movie" && t != "":
		return "m|" + filmKey(r.rel.Title) + "|" + strconv.Itoa(r.rel.Year), Work{Kind: "movie", Title: r.rel.Title, Year: r.rel.Year}
	case r.rel.Kind == "show" && t != "" && r.rel.Multi:
		return "s|" + t + "|multi", Work{Kind: "show", Title: r.rel.Title, Multi: true}
	case r.rel.Kind == "show" && t != "":
		return "s|" + t + "|" + strconv.Itoa(r.rel.Season) + "|" + strconv.Itoa(r.episode),
			Work{Kind: "show", Title: r.rel.Title, Season: r.rel.Season, Episode: r.episode}
	}
	// Not a film or a show the parser knows: the name up to its first
	// quality tag is the work ("Ubuntu 24.04 Desktop").
	name := strings.NewReplacer(".", " ", "_", " ").Replace(r.hit.Name)
	if m := relQualRE.FindStringIndex(name); m != nil && m[0] > 0 {
		name = name[:m[0]]
	}
	title := cleanTitle(name)
	if title == "" {
		title = r.hit.Name
	}
	return "o|" + matchKey(title), Work{Kind: "other", Title: title}
}

func workLabel(w *Work) string {
	switch {
	case w.Kind == "movie" && w.Year > 0:
		return w.Title + " (" + strconv.Itoa(w.Year) + ")"
	case w.Kind == "show" && w.Multi:
		return w.Title + " · several seasons"
	case w.Kind == "show" && w.Episode > 0:
		return w.Title + " · Season " + strconv.Itoa(w.Season) + ", episode " + strconv.Itoa(w.Episode)
	case w.Kind == "show" && w.Season > 0:
		return w.Title + " · Season " + strconv.Itoa(w.Season)
	}
	return w.Title
}

// healthySeeds is the fewest seeders a healthy copy has. Best is a healthy
// one when there is one. In a dozen test searches every copy a careful person
// would take had 25 or more; look-alikes and fringe uploads had 1 to 17.
const healthySeeds = 20

// plentySeeds is where a copy has seeders to spare: HDR and Dolby Atmos count
// from here (see pull), and the reason line says "plenty of seeders" instead
// of "enough seeders".
const plentySeeds = 50

func (r *reading) healthy() bool {
	return r.note == "" && r.hit.Seeds >= healthySeeds && r.sizeOK != "tiny"
}

// Titles that match well show first. The rest are tucked away in a group each.
const (
	FoldEpisodes = "episodes" // single episodes of a season that is there as a pack
	FoldOther    = "other"    // partial title matches, nothing pickable, not a film or show
)

type workGroup struct {
	w    Work
	rels []*reading
	// titles counts each spelling of the title, to show the commonest;
	// base holds only the plainest group's spellings after a merge.
	titles map[string]int
	words  []string // film key words
}

// mergeFilms joins film groups that are one film: the year off by one, or one
// title a word-prefix of the other with extra words that are not a different
// sequel number ("Night Ferry - Sci-Fi" with "Night Ferry", "Night Ferry
// Chapter 3 Homeward" with "Night Ferry 3"). The plainest title stays the
// label.
func mergeFilms(groups map[string]*workGroup, order []string) {
	var films []string
	for _, k := range order {
		if g := groups[k]; g != nil && g.w.Kind == "movie" {
			g.words = strings.Fields(filmKey(g.w.Title))
			films = append(films, k)
		}
	}
	// Plainest first; on a tie the bigger group.
	sort.SliceStable(films, func(i, k int) bool {
		a, b := groups[films[i]], groups[films[k]]
		if len(a.words) != len(b.words) {
			return len(a.words) < len(b.words)
		}
		return len(a.rels) > len(b.rels)
	})
	prefix := func(short, long []string) bool {
		if len(short) == 0 || len(short) > len(long) {
			return false
		}
		for i := range short {
			if short[i] != long[i] {
				return false
			}
		}
		if len(short) == len(long) {
			return true
		}
		_, err := strconv.Atoi(long[len(short)])
		return err != nil // "john wick" + "2" is the sequel, not the same film
	}
	for i, bk := range films {
		b := groups[bk]
		if b == nil {
			continue
		}
		for _, ok := range films[i+1:] {
			o := groups[ok]
			if o == nil || o.w.Year-b.w.Year > 1 || b.w.Year-o.w.Year > 1 || !prefix(b.words, o.words) {
				continue
			}
			b.rels = append(b.rels, o.rels...)
			if len(o.words) == len(b.words) { // same title, another year: its spellings count
				for t, n := range o.titles {
					b.titles[t] += n
				}
			}
			delete(groups, ok)
		}
	}
}

// Rank fills s.Works and each hit's reading (quality, source, score,
// note). The hit list keeps its order; Works are what Veil shows.
func Rank(s *Search, o Options) {
	qs := readQueries(s.Query)
	groups := map[string]*workGroup{}
	var order []string
	for i := range s.Hits {
		r := readRelease(&s.Hits[i])
		releaseScore(r)
		h := r.hit
		h.Quality, h.Source, h.Codec, h.Score, h.Note = r.res, r.source, r.codec, r.score, r.note
		h.HDR, h.Atmos = r.hdr, r.atmos
		h.From, h.Sound, h.Langs = fromWords(r), soundWords(r), r.langs
		key, w := workKey(r)
		g := groups[key]
		if g == nil {
			g = &workGroup{w: w, titles: map[string]int{}}
			groups[key] = g
			order = append(order, key)
		}
		g.rels = append(g.rels, r)
		g.titles[w.Title]++
	}
	mergeFilms(groups, order)

	works := make([]Work, 0, len(groups))
	for _, k := range order {
		g := groups[k]
		if g == nil {
			continue
		}
		w := g.w
		w.Key = k
		// The commonest spelling; on a tie mixed case beats all-caps, then the
		// spelling of the best-seeded release, then the alphabet — never the
		// map's order.
		seeds := map[string]int{}
		for _, x := range g.rels {
			_, k := workKey(x)
			seeds[k.Title] = max(seeds[k.Title], x.hit.Seeds)
		}
		best := 0
		for t, n := range g.titles {
			better := n > best
			if n == best {
				caps, wcaps := t == strings.ToUpper(t), w.Title == strings.ToUpper(w.Title)
				switch {
				case caps != wcaps:
					better = !caps
				case seeds[t] != seeds[w.Title]:
					better = seeds[t] > seeds[w.Title]
				default:
					better = t < w.Title
				}
			}
			if better {
				best, w.Title = n, t
			}
		}
		sort.SliceStable(g.rels, func(i, j int) bool {
			if g.rels[i].score != g.rels[j].score {
				return g.rels[i].score > g.rels[j].score
			}
			return g.rels[i].hit.Seeds > g.rels[j].hit.Seeds
		})
		// The rung's copy: among the healthy ones the one with HDR, then with
		// Dolby Atmos, where they have plenty of seeders (pull); then the
		// better picture, surround sound, and both languages in one file
		// (pickRank); then the best score. A copy above the normal size, such
		// as a whole disc, never wins on pickRank. With none healthy it is the
		// best-scored with nothing against it, else the best-scored at all: a
		// rung of only camera copies still shows, marked, and is never Best.
		reps := map[string]*reading{}
		for _, res := range rungOrder {
			var at []*reading
			for _, x := range g.rels {
				if x.res == res {
					at = append(at, x)
				}
			}
			gradeRung(at)
			bothWhenUsual(at)
			var r *reading
			for _, x := range at {
				x.hit.Soft = x.soft
				if r == nil || (!r.healthy() && x.healthy()) || (r.note != "" && x.note == "" && !r.healthy()) ||
					(r.healthy() && x.healthy() && (x.pull() > r.pull() ||
						(x.pull() == r.pull() && x.sizeOK != "large" && x.pickRank() > r.pickRank()))) {
					r = x
				}
			}
			if r == nil || ((res == "" || res == "SD") && len(w.Rungs) > 0) {
				continue // unknown or SD only when nothing better exists
			}
			reps[res] = r
			w.Rungs = append(w.Rungs, Rung{Quality: res, Hash: r.hit.Hash})
		}
		top, why := pickBest(reps, o)
		if top != nil && w.Kind != "other" {
			w.Best, w.Why = top.hit.Hash, why
			w.BestNote = bestNote(top.res, reps)
			if i := strings.Index(why, "; "); i > 0 {
				w.WhyNot = why[:i] // a higher resolution that was passed over
			} else if strings.HasPrefix(why, "the best there is, but few seeders") {
				w.WhyNot = "the best there is, but few seeders"
			}
			if alt, note := pickAlt(top, g.rels); alt != nil {
				w.Alt, w.AltNote = alt.hit.Hash, note
			}
			// The best one is on top: Best is the title's first line, the
			// other rungs follow by resolution.
			for i, g := range w.Rungs {
				if g.Hash == w.Best && i > 0 {
					w.Rungs = append([]Rung{g}, append(w.Rungs[:i:i], w.Rungs[i+1:]...)...)
					break
				}
			}
			w.Health = top.score + o.rungBonus(top.res)
		} else {
			w.Health = g.rels[0].score - 100
		}
		// The list behind "All N releases": the two the lines above offer
		// first (Best, then the smaller file), the rest by score.
		for _, first := range []string{w.Best, w.Alt} {
			if first != "" {
				w.Hashes = append(w.Hashes, first)
			}
		}
		for _, x := range g.rels {
			if x.hit.Hash != w.Best && x.hit.Hash != w.Alt {
				w.Hashes = append(w.Hashes, x.hit.Hash)
			}
		}
		w.Label = workLabel(&w)
		w.Match = titleMatch(qs, &w)
		works = append(works, w)
	}
	// Folds: nothing pickable or not a film/show → Other results; a partial
	// title match → Other results; single episodes of a season that is there
	// as a pack, when no episode was asked for → Single episodes.
	packs := map[string]bool{}
	for _, w := range works {
		if w.Kind == "show" && w.Episode == 0 && w.Best != "" {
			t := matchKey(w.Title)
			if w.Multi {
				packs[t+"|multi"] = true
			} else {
				packs[t+"|"+strconv.Itoa(w.Season)] = true
			}
		}
	}
	main := 0
	for i := range works {
		w := &works[i]
		t := matchKey(w.Title)
		switch {
		case w.Kind == "other" || w.Best == "" || w.Match < strongMatch:
			w.Fold = FoldOther
		case w.Kind == "show" && w.Episode > 0 && qs[0].episode == 0 && (packs[t+"|"+strconv.Itoa(w.Season)] || packs[t+"|multi"]):
			w.Fold = FoldEpisodes
		default:
			main++
		}
	}
	// Nothing strong at all: everything is shown, with nothing tucked away.
	if main == 0 {
		for i := range works {
			works[i].Fold = ""
		}
	}
	foldRank := map[string]int{"": 0, FoldEpisodes: 1, FoldOther: 2}
	sort.SliceStable(works, func(i, k int) bool {
		if a, b := foldRank[works[i].Fold], foldRank[works[k].Fold]; a != b {
			return a < b
		}
		if works[i].Match != works[k].Match {
			return works[i].Match > works[k].Match
		}
		if (works[i].Best == "") != (works[k].Best == "") {
			return works[i].Best != ""
		}
		return works[i].Health > works[k].Health
	})
	episodeOrder(works)
	s.Works = works
}

// episodeOrder puts the single episodes in episode order, since finding
// episode 5 among a season's by seeders means reading every title. Each show
// keeps the place of its first episode, and inside a show they go by season,
// then episode.
func episodeOrder(works []Work) {
	from, to := -1, -1
	for i := range works {
		if works[i].Fold == FoldEpisodes {
			if from < 0 {
				from = i
			}
			to = i + 1
		}
	}
	if from < 0 {
		return
	}
	seg := works[from:to]
	show := map[string]int{}
	for i := range seg {
		if _, ok := show[matchKey(seg[i].Title)]; !ok {
			show[matchKey(seg[i].Title)] = i
		}
	}
	sort.SliceStable(seg, func(i, k int) bool {
		a, b := &seg[i], &seg[k]
		if x, y := show[matchKey(a.Title)], show[matchKey(b.Title)]; x != y {
			return x < y
		}
		if a.Season != b.Season {
			return a.Season < b.Season
		}
		return a.Episode < b.Episode
	})
}

// pickBest is the one rule for Best: the healthy copy at the resolution the
// user prefers, else the healthy one at the next. Inside a resolution the
// rung's copy is chosen already (see Rank). With no healthy copy it is the
// best-scored rung with nothing against it. why says which, in plain words,
// and names a preferred resolution that was passed over ("the 1080p has only
// 15 seeders; 2160p HDR, ..."). The pick is the title's first line; whether it
// is marked Best is bestNote's call.
func pickBest(reps map[string]*reading, o Options) (*reading, string) {
	order := o.order()
	for i, res := range order {
		r := reps[res]
		if r == nil || !r.healthy() {
			continue
		}
		// Just over the floor is "enough".
		why := qualityWords(r) + ", enough seeders"
		if r.hit.Seeds >= plentySeeds {
			why = qualityWords(r) + ", plenty of seeders"
		}
		for _, above := range order[:i] {
			if a := reps[above]; a != nil {
				switch {
				case a.note != "":
					why = "no good " + above + "; " + why
				case a.hit.Seeds == 1:
					why = "the " + above + " has only 1 seeder; " + why
				default: // healthy() failed with nothing against it: too few seeders
					why = "the " + above + " has only " + strconv.Itoa(a.hit.Seeds) + " seeders; " + why
				}
				break
			}
		}
		return r, whyTail(r, why)
	}
	var top *reading
	topScore := math.MinInt
	for _, res := range rungOrder {
		if r := reps[res]; r != nil && r.note == "" && r.score+o.rungBonus(res) > topScore {
			top, topScore = r, r.score+o.rungBonus(res)
		}
	}
	if top == nil {
		return nil, ""
	}
	return top, whyTail(top, "the best there is, but few seeders")
}

// bestNote keeps the Best mark for 1080p and 2160p, since on a 720p line it
// reads as a recommendation. Below that the line still comes first, with this
// note instead: "720p only" when the title has nothing at 1080p or above,
// "Below 1080p" when it has, but with too few seeders. "" marks it Best.
func bestNote(res string, reps map[string]*reading) string {
	if res == "1080p" || res == "2160p" {
		return ""
	}
	if reps["1080p"] != nil || reps["2160p"] != nil {
		return "Below 1080p"
	}
	if res == "" {
		return "No 1080p listed"
	}
	return res + " only"
}

func whyTail(r *reading, why string) string {
	if r.source != "" && r.source != "CAM" {
		why += ", " + r.source
	}
	if r.sizeOK == "" {
		why += ", a normal size"
	}
	return why
}

// strongMatch is the title match a work needs to be strong at all: every
// word of the query in the title (55+), not a look-alike.
const strongMatch = 55
