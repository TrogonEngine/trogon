package playtest

import (
	"math/rand/v2"
	"testing"
)

// The tree draws the same number as going through all the weights does.
func TestWeights(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	var w weights
	want := make([]int64, 0, 100)
	for range 2000 {
		i := rng.IntN(min(len(want)+3, 100))
		for len(want) <= i {
			want = append(want, 0)
		}
		want[i] = rng.Int64N(4)
		w.set(i, want[i])
		sum := int64(0)
		for _, v := range want {
			sum += v
		}
		if w.sum != sum {
			t.Fatalf("the sum is %d, want %d", w.sum, sum)
		}
		if sum == 0 {
			continue
		}
		r := rng.Int64N(sum)
		n, left := 0, r
		for left >= want[n] {
			left -= want[n]
			n++
		}
		if got := w.at(r); got != n {
			t.Fatalf("%d of %v falls on %d, want %d", r, want, got, n)
		}
	}
}
