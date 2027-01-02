package locale

import (
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
	"math"
	"testing"
)

func TestCardinalSigned(t *testing.T) {
	for _, n := range []int{math.MinInt, -1, 0, 1, math.MaxInt} {
		want := plural.Other
		if n == 1 || n == -1 {
			want = plural.One
		}
		if got := Cardinal(language.English, n); got != want {
			t.Errorf("English %d: %v, want %v", n, got, want)
		}
	}
}
