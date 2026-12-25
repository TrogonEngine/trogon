package physics

import (
	"math/rand/v2"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core/contracts/world"
)

// The permutation kept from the last step sorts like a sort, whatever the
// order changed to.
func TestRefOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 9))
	refs := make([]charRef, 300)
	for i := range refs {
		refs[i] = charRef{id: uuid.UUID{byte(r.Uint32()), byte(i >> 8), byte(i), 9: byte(r.Uint32())}, e: world.MakeEntity(uint32(i+1), 1)}
	}
	var o refOrder
	check := func() {
		t.Helper()
		want := slices.Clone(refs)
		slices.SortFunc(want, func(a, b charRef) int { return a.id.Compare(b.id) })
		got := slices.Clone(refs)
		o.sort(got)
		if !slices.Equal(got, want) {
			t.Fatal("not in stable-ID order")
		}
	}
	for range 20 {
		check()
		check()
		i, j := r.IntN(len(refs)), r.IntN(len(refs))
		refs[i], refs[j] = refs[j], refs[i]
		check()
		r.Shuffle(len(refs), func(i, j int) { refs[i], refs[j] = refs[j], refs[i] })
		check()
		refs = refs[:len(refs)-1]
		check()
	}
}

// compareUUID orders like the bytes.
func TestCompareUUID(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		var a, b uuid.UUID
		for i := range a {
			a[i], b[i] = byte(r.Uint32()), byte(r.Uint32())
			if r.IntN(3) == 0 {
				b[i] = a[i]
			}
		}
		if got, want := compareUUID(a, b), a.Compare(b); got != want {
			t.Fatalf("compareUUID(%v, %v) = %d, want %d", a, b, got, want)
		}
	}
}
