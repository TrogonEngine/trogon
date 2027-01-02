package shape

import (
	"math"
	"testing"
)

// Advances scale with the size, so text keeps its letter spacing at the
// fractional sizes of a 125% or 150% display.
func TestAdvancesFollowFractionalSizes(t *testing.T) {
	for _, s := range []string{"Gegenstand benutzen", "السلام عليكم", "नमस्ते"} {
		for _, bold := range []bool{false, true} {
			want := Layout(s, 64, bold).Width() / 64
			for _, size := range []float64{9.6, 11.25, 13, 16.25, 18.75, 22.5} {
				if got := Layout(s, size, bold).Width() / size; math.Abs(got-want) > .01*want {
					t.Errorf("%q at %v px is %.3f em wide, want %.3f", s, size, got, want)
				}
			}
		}
	}
}
