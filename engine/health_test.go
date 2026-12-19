package engine

import (
	"testing"
	"time"
)

func TestHealthLevel(t *testing.T) {
	long := healthWait
	for _, c := range []struct {
		what   string
		h      Health
		info   bool
		lacked time.Duration
		want   HealthLevel
	}{
		{"just started", Health{}, true, time.Second, HealthChecking},
		{"nobody came", Health{}, true, long, HealthNone},
		{"a link nobody answers", Health{}, false, long, HealthNone},
		{"details on their way", Health{Peers: 3}, false, 0, HealthChecking},
		{"parts not found yet", Health{Peers: 3, Reach: 0.8}, true, time.Second, HealthChecking},
		{"parts missing", Health{Peers: 30, Reach: 0.99}, true, long, HealthPoor},
		{"all parts, no seeder", Health{Peers: 5, Reach: 1}, true, 0, HealthFair},
		{"two seeders", Health{Peers: 5, Seeds: 2, Reach: 1}, true, 0, HealthFair},
		{"three seeders", Health{Peers: 5, Seeds: 3, Reach: 1}, true, 0, HealthGood},
		{"ten seeders", Health{Peers: 12, Seeds: 10, Reach: 1}, true, 0, HealthGreat},
	} {
		if got := healthLevel(c.h, c.info, c.lacked); got != c.want {
			t.Errorf("%s: %d, want %d", c.what, got, c.want)
		}
	}
}
