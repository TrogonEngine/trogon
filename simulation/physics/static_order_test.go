package physics

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func TestStaticScanOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(82, 34))
	sp := space{scan: randomShapes(r, 400)}
	var previous []shape
	check := func() {
		t.Helper()
		want := slices.Clone(sp.scan)
		slices.SortFunc(want, byID)
		if changed := sp.syncStaticKeys(); changed != !slices.Equal(previous, want) || !slices.Equal(sp.keys, want) {
			t.Fatal("static inputs differ from full sort", changed, len(want))
		}
		previous = want
	}
	check()
	if testing.AllocsPerRun(10, func() {
		if sp.syncStaticKeys() {
			t.Fatal("stationary colliders triggered rebuild")
		}
	}) != 0 {
		t.Fatal("stationary scan allocated")
	}
	for range 50 {
		r.Shuffle(len(sp.scan), func(i, j int) { sp.scan[i], sp.scan[j] = sp.scan[j], sp.scan[i] })
		check()
		sp.scan[42].rev++
		check()
		sp.scan[1].id[0] ^= 0x80
		check()
		sp.scan[2].center[0]++
		check()
	}
	sp.order = nil // checkpoint restore discards derived scan order
	check()
	sp.scan = sp.scan[:4]
	check()
	sp.scan = nil
	check()
	check()
}
