package ranking

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type release struct {
	Kind   string // "show" | "movie" | "" (could not tell)
	Title  string
	Year   int
	Season int  // the one season in the torrent; 0 = none or several
	Multi  bool // several seasons in one torrent
}

var (
	relExtRE   = regexp.MustCompile(`(?i)\.(mkv|mp4|avi|m4v|ts|torrent)$`)
	relSiteRE  = regexp.MustCompile(`(?i)^\s*(?:www\.)?[a-z0-9-]+\.(?:org|com|net|to|re|info|cc|me|io)\s*-+\s*`)
	relGroupRE = regexp.MustCompile(`^\s*[\[【][^\]】]*[\]】]\s*`)
	// Several seasons in one torrent: "S01-S06", "Season 1-6", and the spelled
	// joins "Seasons 1 and 2", "Season 1 & 2", "Seasons 1 to 3", "S01 + S02".
	relMultiRE    = regexp.MustCompile(`(?i)\b(?:S(\d{1,2})` + relJoin + `S?(\d{1,2})|Seasons?\s*(\d{1,2})` + relJoin + `(?:Seasons?\s*)?(\d{1,2}))\b`)
	relEpRE       = regexp.MustCompile(`(?i)\bS(\d{1,2})\s?E\d{1,4}`)
	relSeasonRE   = regexp.MustCompile(`(?i)\b(?:S(\d{1,2})|Seasons?\s*(\d{1,2}))\b`)
	relCompleteRE = regexp.MustCompile(`(?i)\b(?:complete\s+series|all\s+seasons)\b`)
	relYearRE     = regexp.MustCompile(`(?:19|20)\d{2}`)
	// Real quality tags (resolution, source, codec) end a film title; release
	// flags do not — "The.Lamplighter.PROPER.2015…" has its year AFTER a flag.
	relRealQualRE = regexp.MustCompile(`(?i)\b(?:` + relRealQual + `)\b`)
	relQualRE     = regexp.MustCompile(`(?i)\b(?:` + relRealQual + `|` + relFlags + `)\b`)
	relFlagTailRE = regexp.MustCompile(`(?i)(?:[\s\-]+(?:` + relFlags + `))+[\s\-]*$`)
	relSpaceRE    = regexp.MustCompile(`\s+`)
	// Dotted acronyms ("M.A.P.S.", "Q.T.") keep their dots: they are
	// protected as acronymDot while every other dot becomes a space.
	relAcronymRE = regexp.MustCompile(`\b(?:[A-Za-z]\.){2,}`)
	// Characters a title keeps.
	relKeepRE = regexp.MustCompile(`[^\pL\pN _.,'()&!+\-\x{E000}]`)
)

const acronymDot = "\uE000"

const (
	// relJoin joins two season numbers: a dash, or a word/sign between spaces.
	relJoin     = `(?:\s*-\s*|\s*[&+,]\s*|\s+(?:and|to|thru|through)\s+)`
	relRealQual = `2160p|1080p|720p|576p|480p|4k|uhd|blu-?ray|bdrip|brrip|web-?dl|webrip|hdrip|dvdrip|hdtv|x26[45]|h\s?26[45]|hevc|remux|hdr(?:10)?`
	relFlags    = `imax|remastered|extended|theatrical|repack|proper|unrated`
)

// parseRelease reads a release name ("Harbor.S02.2160p.ATVP…", "Night Ferry
// (2024) [2160p]"). A wrong guess puts a copy under the wrong title, no more.
func parseRelease(name string) release {
	s := strings.TrimSpace(name)
	s = relExtRE.ReplaceAllString(s, "")
	s = relSiteRE.ReplaceAllString(s, "")
	for i := 0; i < 3 && relGroupRE.MatchString(s); i++ {
		s = relGroupRE.ReplaceAllString(s, "")
	}
	s = relAcronymRE.ReplaceAllStringFunc(s, func(a string) string { return strings.ReplaceAll(a, ".", acronymDot) + " " })
	s = strings.NewReplacer(".", " ", "_", " ").Replace(s)
	s = strings.TrimSpace(relSpaceRE.ReplaceAllString(s, " "))

	// A show: the earliest season tag ends the title.
	cut, season, multi := -1, 0, false
	if m := relMultiRE.FindStringIndex(s); m != nil {
		cut, multi = m[0], true
	}
	for _, re := range []*regexp.Regexp{relEpRE, relSeasonRE} {
		if m := re.FindStringSubmatchIndex(s); m != nil {
			if cut < 0 || m[0] < cut {
				cut, multi = m[0], false
			}
			if season == 0 {
				season = firstGroupInt(s, m)
			}
		}
	}
	if m := relCompleteRE.FindStringIndex(s); m != nil && cut < 0 {
		cut, multi = m[0], true
	}
	// Two different season numbers without a range ("Show.S01.S02") are a
	// multi-season pack too: never flatten season 2 into Season 01.
	seen := map[int]bool{}
	for _, m := range relSeasonRE.FindAllStringSubmatchIndex(s, -1) {
		seen[firstGroupInt(s, m)] = true
	}
	if len(seen) > 1 {
		multi = true
	}
	if cut > 0 {
		title, year := splitYear(s[:cut])
		if title = cleanTitle(title); title != "" {
			r := release{Kind: "show", Title: title, Year: year, Multi: multi}
			if !multi {
				r.Season = season
			}
			return r
		}
	}

	// A film: a year after the first word and before the quality tags; a year
	// in brackets wins, else the last one ("Harbor 2049 2017 1080p").
	end := len(s)
	if m := relRealQualRE.FindStringIndex(s); m != nil {
		end = m[0]
	}
	best, bestAt, bracket := 0, -1, false
	for _, m := range yearsIn(s) {
		at := m[0]
		if at == 0 || at >= end {
			continue
		}
		y, _ := strconv.Atoi(s[m[0]:m[1]])
		if y > time.Now().Year()+1 {
			continue
		}
		br := at > 0 && (s[at-1] == '(' || s[at-1] == '[')
		if bracket && !br {
			continue
		}
		best, bestAt, bracket = y, at, br
	}
	if bestAt > 0 {
		// Release flags right before the year are junk, not title words.
		if title := cleanTitle(relFlagTailRE.ReplaceAllString(s[:bestAt], " ")); title != "" {
			return release{Kind: "movie", Title: title, Year: best}
		}
	}
	return release{}
}

func firstGroupInt(s string, m []int) int {
	for g := 2; g+1 < len(m); g += 2 {
		if m[g] >= 0 {
			n, _ := strconv.Atoi(s[m[g]:m[g+1]])
			return n
		}
	}
	return 0
}

// splitYear takes a trailing "(2017)" / "2017" off a show title.
func splitYear(t string) (string, int) {
	t = strings.TrimSpace(t)
	ms := yearsIn(t)
	if len(ms) == 0 {
		return t, 0
	}
	m := ms[len(ms)-1]
	if m[0] == 0 || strings.TrimSpace(strings.Trim(t[m[1]:], ")] -")) != "" {
		return t, 0
	}
	y, _ := strconv.Atoi(t[m[0]:m[1]])
	return t[:m[0]], y
}

// yearsIn finds 19xx/20xx standing alone: a space or bracket (or the edge)
// on both sides, a dash allowed after ("(2013)-Name"). RE2 has no
// lookaround, so the sides are checked here and neighbours never share one.
func yearsIn(s string) [][]int {
	var out [][]int
	for _, m := range relYearRE.FindAllStringIndex(s, -1) {
		if m[0] > 0 && !strings.ContainsRune(" ([", rune(s[m[0]-1])) {
			continue
		}
		if m[1] < len(s) && !strings.ContainsRune(" )]-", rune(s[m[1]])) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// cleanTitle makes a title to show: no brackets, no trailing
// separators, title case when the release was all lower case.
func cleanTitle(t string) string {
	t = strings.NewReplacer("[", " ", "]", " ", "(", " ", ")", " ", ":", " ").Replace(t)
	t = relKeepRE.ReplaceAllString(t, "")
	t = strings.TrimSpace(relSpaceRE.ReplaceAllString(t, " "))
	t = strings.TrimRight(t, " -_.,+&")
	t = strings.TrimLeftFunc(t, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if t != "" && t == strings.ToLower(t) {
		words := strings.Fields(t)
		for i, w := range words {
			rs := []rune(w)
			rs[0] = unicode.ToUpper(rs[0])
			words[i] = string(rs)
		}
		t = strings.Join(words, " ")
	}
	if len(t) > 90 {
		t = strings.TrimSpace(t[:90])
	}
	return strings.ReplaceAll(t, acronymDot, ".")
}

// titleKey compares titles: letters and digits only, lower case.
func titleKey(t string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(t) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
