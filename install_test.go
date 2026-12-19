package main

import "testing"

// Windows is told of the icon once a version, and never by a test build.
func TestFreshIcons(t *testing.T) {
	dir, n := t.TempDir(), 0
	for _, v := range []string{"dev", "v1.0.0", "v1.0.0", "v1.0.1", "v1.0.1"} {
		freshIcons(dir, v, func(string) { n++ })
	}
	if n != 2 {
		t.Fatalf("refreshed %d times, want 2", n)
	}
}
