package engine

import (
	"time"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/anacrolix/torrent"
)

// HealthLevel is how well a download can be had, from the peers connected.
type HealthLevel int

// The levels, the worst first after the two that say nothing yet.
const (
	// HealthUnknown is for a download that isn't running, or is complete.
	HealthUnknown HealthLevel = iota
	// HealthChecking is for one that hasn't found all of it yet, and has
	// looked for less than healthWait.
	HealthChecking
	// HealthNone is for one no peer is connected for.
	HealthNone
	// HealthPoor is for one where no connected peer has some of the parts
	// that are missing.
	HealthPoor
	// HealthFair is for one with all its parts there, but few with all of
	// them.
	HealthFair
	HealthGood
	HealthGreat
)

// How many peers with the whole download make it good and great.
const (
	goodSeeds  = 3
	greatSeeds = 10
)

// healthWait is how long a download looks for its parts before Veil says
// they aren't there.
const healthWait = 2 * time.Minute

// Health is how well a download can be had. It goes by the peers connected,
// not by what a tracker claims.
type Health struct {
	Level HealthLevel
	// Seeds is the connected peers that have all of it, and Peers all that
	// are connected.
	Seeds, Peers int
	// Reach is how much of it is here or with a connected peer, 0 to 1.
	Reach float64
}

// healthOf is t's health now. The caller holds e.mu.
func (e *Engine) healthOf(t *torrent.Torrent, now time.Time) Health {
	h := t.InfoHash()
	if e.records[h].Paused || t.Info() != nil && t.BytesCompleted() >= t.Length() {
		delete(e.lacking, h)
		return Health{}
	}
	st := t.Stats()
	out := Health{Seeds: st.ConnectedSeeders, Peers: st.ActivePeers}
	if st.WebSeeds.BytesReadUsefulData.Int64() > 0 {
		// A web server that has sent some of it has all of it.
		out.Seeds++
		out.Peers++
	}
	switch {
	case out.Seeds > 0:
		out.Reach = 1
	case out.Peers > 0 && t.Info() != nil:
		out.Reach = reach(t)
	}
	if out.Reach >= 1 || out.Peers > 0 && t.Info() == nil {
		delete(e.lacking, h)
	} else if _, ok := e.lacking[h]; !ok {
		e.lacking[h] = now
	}
	var lacked time.Duration
	if since, ok := e.lacking[h]; ok {
		lacked = now.Sub(since)
	}
	out.Level = healthLevel(out, t.Info() != nil, lacked)
	return out
}

// healthLevel is the level for h. lacked is how long some of the download
// has been out of reach.
func healthLevel(h Health, haveInfo bool, lacked time.Duration) HealthLevel {
	switch {
	case h.Peers == 0 && lacked >= healthWait:
		return HealthNone
	case h.Peers == 0 || !haveInfo:
		return HealthChecking
	case h.Reach < 1 && lacked >= healthWait:
		return HealthPoor
	case h.Reach < 1:
		return HealthChecking
	case h.Seeds >= greatSeeds:
		return HealthGreat
	case h.Seeds >= goodSeeds:
		return HealthGood
	}
	return HealthFair
}

// reach is how many of t's parts are here or with a connected peer, from 0
// to 1.
func reach(t *torrent.Torrent) float64 {
	have := roaring.New()
	for _, c := range t.PeerConns() {
		have.Or(c.PeerPieces())
	}
	at := uint64(0)
	for _, run := range t.PieceStateRuns() {
		end := at + uint64(run.Length)
		if run.Complete {
			have.AddRange(at, end)
		}
		at = end
	}
	if at == 0 {
		return 0
	}
	// A peer may claim parts there are none of.
	have.RemoveRange(at, 1<<32)
	return float64(have.GetCardinality()) / float64(at)
}
