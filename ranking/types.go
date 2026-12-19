// Package ranking turns the rows torrent sites answer a search with into
// titles: a film, an episode, a season. Inside each it picks the copy most
// people would want, and says why in plain words. It only reads names,
// sizes and seeders: it opens no files and no connections.
package ranking

// Search is one search's rows, and what they are.
type Search struct {
	// Query is what the user typed.
	Query string
	// Hits are the rows, one for each torrent. Rank fills in what each
	// name says.
	Hits []Hit
	// Works is Hits grouped by what they are, the best match first.
	Works []Work
}

// Work is one film, episode, season or pack of several seasons.
type Work struct {
	// Key tells works apart within one search.
	Key string `json:"key"`
	// Kind is "movie", "show", "music" or "other".
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Year    int    `json:"year,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	// Multi says it holds several seasons.
	Multi bool `json:"multi,omitempty"`
	// Label is the title with its year, or its season and episode.
	Label string `json:"label"`
	// Rungs is the best copy at each resolution there is: Best's first,
	// then from the highest down.
	Rungs []Rung `json:"rungs"`
	// Best is the hash of the copy to take, or "" when none will do, and
	// Why says why in plain words.
	Best string `json:"best,omitempty"`
	Why  string `json:"why,omitempty"`
	// BestNote is set when Best is below 1080p. That line still comes
	// first, with this note in place of a Best mark: "720p only".
	BestNote string `json:"best_note,omitempty"`
	// WhyNot is the part of Why the lines don't show: a resolution that
	// was passed over ("the 2160p has only 15 seeders"), or "the best
	// there is, but few seeders".
	WhyNot string `json:"why_not,omitempty"`
	// Alt is a clearly smaller copy at Best's resolution, and AltNote
	// how its picture compares: "about the same picture" or "a little
	// softer".
	Alt     string `json:"alt,omitempty"`
	AltNote string `json:"alt_note,omitempty"`
	// Hashes is every copy: Best, then Alt, then the rest by score.
	Hashes []string `json:"hashes"`
	// Match is how well the title matches the query, from 0 to 120; 100
	// is exactly its words. Health is the best copy's score.
	Match  int `json:"match"`
	Health int `json:"health"`
	// Fold is "" for a title to show, or the group it is tucked away in:
	// FoldEpisodes, FoldOther, or one of music's.
	Fold string `json:"fold,omitempty"`
}

// Rung is the best copy at one resolution: "2160p", "1080p", "720p", "SD",
// or "" when the name doesn't say.
type Rung struct {
	Quality string `json:"quality"`
	Hash    string `json:"hash"`
}

// Hit is one torrent. The caller sets the first fields, and Rank the rest
// from the name.
type Hit struct {
	Hash  string `json:"hash"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Seeds int    `json:"seeds"`

	// Quality is as in Rung. Source is "BluRay", "WEB-DL" and so on, and
	// "CAM" for a copy filmed in a cinema.
	Quality string `json:"quality,omitempty"`
	Source  string `json:"source,omitempty"`
	Codec   string `json:"codec,omitempty"`
	// HDR says the name promises HDR or Dolby Vision, and Atmos Dolby
	// Atmos.
	HDR   bool `json:"hdr,omitempty"`
	Atmos bool `json:"atmos,omitempty"`
	// Score orders copies. Note is why this one can never be Best, or "".
	Score int    `json:"score"`
	Note  string `json:"note,omitempty"`
	// The copy in plain words, each "" when the name doesn't say: where
	// the picture comes from ("From the Blu-ray"), how it compares with
	// the best copy here ("a little softer"), the sound ("5.1 sound") and
	// the languages ("Japanese + English").
	From  string `json:"from,omitempty"`
	Soft  string `json:"soft,omitempty"`
	Sound string `json:"sound,omitempty"`
	Langs string `json:"langs,omitempty"`
}

// Options are the user's taste.
type Options struct {
	// Prefer4K puts 2160p before 1080p. Without it 1080p comes first: it
	// is far smaller, and more people share it.
	Prefer4K bool
	// PreferMP3 has RankMusic put MP3 and its like before FLAC.
	PreferMP3 bool
}

// order is the resolutions Best is picked from, the wanted one first.
func (o Options) order() [3]string {
	if o.Prefer4K {
		return [3]string{"2160p", "1080p", "720p"}
	}
	return [3]string{"1080p", "2160p", "720p"}
}
