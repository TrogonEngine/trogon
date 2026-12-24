package gfx

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// Chromaticities of the Planckian locus (Wyszecki and Stiles) and of the
// CIE daylight illuminants.
func TestKelvinChromaticity(t *testing.T) {
	for _, c := range []struct{ k, x, y, tol float64 }{
		{2000, .5267, .4133, .003},
		{2856, .4476, .4074, .003}, // illuminant A
		{4000, .3805, .3768, .003},
	} {
		x, y := blackBody(c.k)
		if math.Abs(x-c.x) > c.tol || math.Abs(y-c.y) > c.tol {
			t.Errorf("black body at %g K: (%.4f, %.4f), want (%.4f, %.4f)", c.k, x, y, c.x, c.y)
		}
	}
	for _, c := range []struct{ k, x, y float64 }{
		{5003, .3457, .3585}, {6504, .3127, .3290}, {7504, .2990, .3149},
	} {
		x, y := daylight(c.k)
		if math.Abs(x-c.x) > .0004 || math.Abs(y-c.y) > .0004 {
			t.Errorf("daylight at %g K: (%.4f, %.4f), want (%.4f, %.4f)", c.k, x, y, c.x, c.y)
		}
	}
}

func TestKelvinRGB(t *testing.T) {
	white := KelvinRGB(6504)
	for i, v := range white {
		if math.Abs(float64(v)-1) > .01 {
			t.Errorf("channel %d of 6504 K is %f, want white", i, v)
		}
	}
	// Bluer all the way up, without a step where the two curves meet, and
	// as bright everywhere.
	last := KelvinRGB(MinKelvin)
	for k := float32(MinKelvin); k <= MaxKelvin; k += 10 {
		c := KelvinRGB(k)
		if luma := c.Dot(mgl32.Vec3{.2126, .7152, .0722}); math.Abs(float64(luma)-1) > 1e-3 {
			t.Fatalf("luminance %f at %g K", luma, k)
		}
		if c[0] > last[0]+1e-5 || c[2] < last[2]-1e-5 || c.Sub(last).Len() > .04 {
			t.Fatalf("%v at %g K after %v", c, k, last)
		}
		last = c
	}
	if warm := KelvinRGB(2700); !(warm[0] > 1.5*warm[1] && warm[1] > 2*warm[2]) {
		t.Errorf("a 2700 K bulb is %v, want orange", warm)
	}
	if KelvinRGB(10) != KelvinRGB(MinKelvin) || KelvinRGB(1e9) != KelvinRGB(MaxKelvin) {
		t.Error("temperatures out of range are not clamped")
	}
	for _, k := range []float32{0, -5, float32(math.NaN())} {
		if KelvinRGB(k) != (mgl32.Vec3{1, 1, 1}) {
			t.Errorf("%f K is not white", k)
		}
	}
}
