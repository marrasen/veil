package ranking

// A copy in plain words. Names say "AAC5.1, 10bit, x265, WEB-DL", and most
// people can't tell from that which is better.
//
// Three things are read from the words after the title, besides what
// readRelease already reads:
//
//	where the picture comes from   Straight from Netflix · Re-compressed from
//	                               Netflix · From the Blu-ray · The whole
//	                               Blu-ray, untouched · Recorded from TV · …
//	the sound                      7.1 sound · 5.1 sound · Stereo · Mono
//	the languages                  Japanese + English · English + another
//	                               language · Several languages · English dub
//
// and inside one resolution every copy gets a picture grade against the
// others of the same title (gradeRung): A as good as it gets here, B a
// little softer, C noticeably softer. Best is the A copy: picture counts before
// size. A clearly smaller copy that is A or B is offered as well, saying which.

import (
	"regexp"
	"strings"
)

// Picture kinds.
const (
	picRemux    = "remux"    // the whole disc, untouched
	picDisc     = "disc"     // made from the Blu-ray
	picStream   = "stream"   // the file as the streaming service sends it
	picRestream = "restream" // re-compressed from a stream
	picRip      = "rip"      // HDRip
	picTV       = "tv"
	picDVD      = "dvd"
	picCam      = "cam"
)

// Picture grades inside one resolution of one title.
const (
	gradeC = 1 // noticeably softer than the best copy here
	gradeB = 2 // a little softer
	gradeA = 3 // as good as it gets here
)

// relServices are the streaming services as release names tag them.
var relServices = map[string]string{"nf": "Netflix", "amzn": "Amazon", "dsnp": "Disney+", "atvp": "Apple TV+",
	"hmax": "HBO Max", "hulu": "Hulu", "cr": "Crunchyroll", "pcok": "Peacock", "pmtp": "Paramount+",
	"stan": "Stan", "skst": "SkyShowtime", "viap": "Viaplay", "crav": "Crave"}

// relLangs are the languages a name can list, by the words sites use.
var relLangs = map[string]string{"eng": "English", "english": "English",
	"jap": "Japanese", "jpn": "Japanese", "japanese": "Japanese", "kor": "Korean", "korean": "Korean",
	"chinese": "Chinese", "mandarin": "Chinese", "cantonese": "Chinese",
	"ita": "Italian", "italian": "Italian", "french": "French", "truefrench": "French", "vff": "French", "vfq": "French",
	"vf2": "French", "german": "German", "spanish": "Spanish", "latino": "Spanish", "castellano": "Spanish",
	"hindi": "Hindi", "tamil": "Tamil", "telugu": "Telugu", "rus": "Russian", "russian": "Russian",
	"portuguese": "Portuguese", "portugues": "Portuguese", "dublado": "Portuguese", "polish": "Polish",
	"turkish": "Turkish", "swedish": "Swedish"}

// relOrigLangs are languages that, named beside English, are almost always
// the ORIGINAL sound of the show (anime, Korean and Chinese drama) — the
// others are languages a film gets dubbed INTO.
var relOrigLangs = map[string]bool{"Japanese": true, "Korean": true, "Chinese": true}

// relChanRE reads "aac5"+"1", "ddp5"+"1", "dd7"+"1", "o5"+"1" (Opus) or a
// bare "5"+"1": the sound format glued to the speaker count.
var relChanRE = regexp.MustCompile(`^(aac|ddp|dd|eac3|ac3|dts|truehd|opus|o|ma|hd|flac|atmos|ddpa)?([1257])$`)

// readPlain fills the plain-words reading from the words after the title
// (the same words readRelease walks). xenc: the group compressed it
// itself — the name says x264/x265 (a stream as the service sent it says
// H.264/H.265/HEVC). AV1 alone does not say: services send AV1 too, so a
// "WEB-DL AV1" stays a stream; with no source named it is a group's copy.
func readPlain(r *reading, words []string) {
	xenc, av1, dubWord, origSeen, subsFrom := false, false, false, false, -1
	var langs []string
	seen := map[string]bool{}
	for i, w := range words {
		next := ""
		if i+1 < len(words) {
			next = words[i+1]
		}
		if w == "x264" || w == "x265" {
			xenc = true
		}
		if w == "av1" {
			av1 = true
		}
		if s := relServices[w]; s != "" && r.service == "" && w != "cr" {
			r.service = s
		} else if w == "cr" && r.service == "" && (next == "web" || next == "webdl" || next == "webrip") {
			r.service = "Crunchyroll"
		}
		// Speaker count: "5.1" arrives as two words, glued to the format or not.
		if m := relChanRE.FindStringSubmatch(w); m != nil && r.channels == "" && (next == "1" || next == "0") {
			ch := m[2] + "." + next
			switch {
			case ch == "7.1" || ch == "5.1" || ch == "2.0":
				r.channels = ch
			case ch == "1.0" && m[1] != "":
				r.channels = ch
			}
		}
		switch w {
		case "2ch", "stereo":
			if r.channels == "" {
				r.channels = "2.0"
			}
		case "6ch":
			if r.channels == "" {
				r.channels = "5.1"
			}
		case "8ch":
			if r.channels == "" {
				r.channels = "7.1"
			}
		}
		// Languages: everything from "sub"/"subs" on names subtitles, not sound.
		switch w {
		case "sub", "subs", "subbed", "subtitles", "esub", "esubs", "msub", "msubs", "multisub", "multisubs":
			if subsFrom < 0 {
				subsFrom = i
			}
		case "dual", "dualaudio":
			r.dual = true
		case "multi", "multiaudio":
			if next != "sub" && next != "subs" && next != "subtitles" {
				r.multi = true
			}
		case "dub", "dubbed":
			dubWord = true
		}
		// "Japanese Eng Sub": English right before "sub", after a language
		// that is the original, names the subtitles. "ITA ENG SUBS" names
		// two sounds (a dub and English) and then says there are subtitles.
		subNext := next == "sub" || next == "subs" || next == "subbed" || next == "subtitles"
		if l := relLangs[w]; l != "" && !seen[l] && (subsFrom < 0 || i < subsFrom) && !(subNext && l == "English" && origSeen) {
			seen[l] = true
			langs = append(langs, l)
			origSeen = origSeen || relOrigLangs[l]
		}
	}
	switch r.source {
	case "Remux":
		r.pic = picRemux
	case "BluRay":
		r.pic = picDisc
	case "WEB-DL", "WEB":
		r.pic = picStream
		if xenc {
			r.pic = picRestream
		}
	case "WEBRip":
		r.pic = picRestream
	case "HDRip":
		r.pic = picRip
	case "HDTV":
		r.pic = picTV
	case "DVD":
		r.pic = picDVD
	case "CAM":
		r.pic = picCam
	case "":
		if xenc || av1 { // no source named, but the group compressed it itself
			r.pic = picRip
		}
	}

	// Languages, English last ("Japanese + English").
	var other []string
	for _, l := range langs {
		if l != "English" {
			other = append(other, l)
		}
	}
	eng, orig := seen["English"], false
	for _, l := range other {
		if relOrigLangs[l] {
			orig = true
		}
	}
	both := r.dual || r.multi
	r.langTier = 2 // nothing said: the original sound
	switch {
	case len(other) > 2:
		r.langs = "Several languages"
	case len(other) > 0 && eng:
		r.langs = strings.Join(other, " + ") + " + English"
	case len(other) > 0 && r.multi:
		// "MULTi FRENCH": French and at least one more — which, the name
		// does not say.
		r.langs = strings.Join(other, " + ") + " + another language"
	case len(other) > 0:
		r.langs = strings.Join(other, " + ") + " audio"
	case r.dual:
		// "Dual Audio" with no language named: English and one more (the
		// original for anime; for an English film the other is a dub).
		r.langs = "English + another language"
	case r.multi:
		r.langs = "Several languages"
	case eng && dubWord:
		r.langs = "English dub"
	}
	switch {
	// Both in one file: a dual/multi copy with no dub language named, or
	// English beside a language that is the original.
	case (both && len(other) == 0) || (orig && (eng || both)):
		r.langTier = 3
	case eng && dubWord && !both && len(other) == 0:
		r.langTier = 1 // an English dub of something else
	}
	// A dub-only copy that also carries the original sound (MULTi + FRENCH):
	// still never Best — its subtitles are likely that language's too.
	if r.dub && r.multi && len(other) > 0 {
		r.dubOf = other[0]
	}
}

// bothWhenUsual keeps "both languages in one file" a reason to prefer a
// copy only where that is the usual shape of the title's copies (anime: most
// are Dual Audio or MULTi). One "DUAL" copy among many plain ones is an
// English show with a dub added: it ranks as a plain copy, and its line still
// says the languages.
func bothWhenUsual(rels []*reading) {
	both, all := 0, 0
	for _, r := range rels {
		if r.note != "" {
			continue
		}
		all++
		if r.langTier == 3 {
			both++
		}
	}
	if both*2 >= all {
		return
	}
	for _, r := range rels {
		if r.langTier == 3 {
			r.langTier = 2
		}
	}
}

// soundTier ranks sound. Only a copy that says stereo or mono is worse. One
// that says nothing is not: "1080p WEB H264-GROUP" is the service's own 5.1 as
// a rule, and ranking it under a copy that spells out "DDP5.1" would pick one
// with a hundredth of the seeders. Dolby Atmos is weighed before this, with
// HDR.
func (r *reading) soundTier() int {
	if r.channels == "2.0" || r.channels == "1.0" {
		return 0
	}
	return 1
}

// pickRank orders healthy copies of one resolution with the same pull:
// picture grade first, then sound, then languages. Equal ranks fall to the
// score, which is mostly seeders.
func (r *reading) pickRank() int { return r.grade*100 + r.soundTier()*10 + r.langTier }

// est is the picture a file's size can hold, in GiB of H.264: the newer
// codecs hold the same picture in about half the bytes.
func (r *reading) est() float64 {
	gb := float64(r.hit.Size) / (1 << 30)
	switch r.codec {
	case "x265":
		return gb * 1.8
	case "AV1":
		return gb * 2.2
	}
	return gb
}

// gradeRung grades the copies of ONE resolution of ONE title against
// each other. The reference is the service's own file when one is listed
// (the smallest untouched stream: larger ones carry more languages, not
// more picture), else the fullest copy one can actually get. A copy the
// group compressed itself is A at 80 % of the reference or more, B from
// 45 %, C below; untouched files (a stream, a whole disc) are A; TV, DVD
// and HDRip copies are never A.
func gradeRung(rels []*reading) {
	ref := 0.0
	for _, r := range rels {
		if r.pic == picStream && r.hit.Size > 0 && r.note == "" && (ref == 0 || r.est() < ref) {
			ref = r.est()
		}
	}
	// No stream: the fullest copy one can actually get — healthy and of a
	// normal size first, then healthy, then any ("softer" than a copy with
	// two seeders is no help to anyone).
	for _, ok := range []func(r *reading) bool{
		func(r *reading) bool { return r.healthy() && r.sizeOK != "large" },
		func(r *reading) bool { return r.healthy() },
		func(r *reading) bool { return r.note == "" },
	} {
		if ref > 0 {
			break
		}
		for _, r := range rels {
			if r.hit.Size > 0 && ok(r) {
				ref = max(ref, r.est())
			}
		}
	}
	for _, r := range rels {
		switch {
		case r.pic == picRemux || r.pic == picStream:
			r.grade = gradeA
		case r.hit.Size <= 0 || ref == 0:
			r.grade = gradeB // size unknown: nothing to say
		case r.est() >= 0.8*ref:
			r.grade = gradeA
		case r.est() >= 0.45*ref:
			r.grade = gradeB
		default:
			r.grade = gradeC
		}
		if r.grade == gradeA && (r.pic == picTV || r.pic == picDVD || r.pic == picRip || r.pic == picCam) {
			r.grade = gradeB
		}
		if r.hit.Size <= 0 || ref == 0 || r.pic == picRemux || r.pic == picStream {
			continue
		}
		switch r.grade {
		case gradeB:
			r.soft = "a little softer"
		case gradeC:
			r.soft = "noticeably softer"
		}
	}
}

// fromWords says where a copy's picture comes from.
func fromWords(r *reading) string {
	switch r.pic {
	case picRemux:
		return "The whole Blu-ray, untouched"
	case picDisc:
		if r.res == "2160p" {
			return "From the 4K Blu-ray"
		}
		return "From the Blu-ray"
	case picStream:
		if r.service != "" {
			return "Straight from " + r.service
		}
		return "Straight from the streaming service"
	case picRestream:
		if r.service != "" {
			return "Re-compressed from " + r.service
		}
		return "Re-compressed from a stream"
	case picRip:
		return "Re-compressed copy"
	case picTV:
		return "Recorded from TV"
	case picDVD:
		return "From a DVD"
	case picCam:
		return "Filmed in a cinema"
	}
	return ""
}

// soundWords says the speaker count. Dolby Atmos is already in the
// line's quality ("1080p HDR Atmos"), so it is not repeated here.
func soundWords(r *reading) string {
	switch r.channels {
	case "7.1", "5.1":
		return r.channels + " sound"
	case "2.0":
		return "Stereo"
	case "1.0":
		return "Mono"
	}
	return ""
}

// pickAlt is the second line: a healthy copy of Best's resolution with
// the same HDR and Atmos, at most 70 % of its size, whose picture is about
// the same (A) or a little softer (B). The better grade wins, then the
// score. note says which.
func pickAlt(best *reading, rels []*reading) (alt *reading, note string) {
	if best == nil || !best.healthy() || best.hit.Size <= 0 {
		return nil, ""
	}
	for _, x := range rels { // best score first
		if x == best || x.res != best.res || !x.healthy() || x.extras() != best.extras() || x.grade < gradeB ||
			x.hit.Size <= 0 || float64(x.hit.Size) > 0.7*float64(best.hit.Size) {
			continue
		}
		if alt == nil || x.grade > alt.grade {
			alt = x
		}
	}
	if alt == nil {
		return nil, ""
	}
	if alt.grade == gradeA {
		return alt, "about the same picture"
	}
	return alt, "a little softer"
}
