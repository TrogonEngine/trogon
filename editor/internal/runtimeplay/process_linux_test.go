package runtimeplay

import "testing"

func TestRollupRSS(t *testing.T) {
	if n := rollupRSS("1234-4321 [rollup]\nRss:     1967 kB\nPss: 24 kB\n"); n != 1967*1024 {
		t.Fatal(n)
	}
	for _, s := range []string{"Pss: 123 kB", "Rss: 120 MB", "Rss: -3 kB", "Rss: 18014398509481984 kB", "Rss: 1"} {
		if n := rollupRSS(s); n != 0 {
			t.Fatalf("%q: %d", s, n)
		}
	}
}
