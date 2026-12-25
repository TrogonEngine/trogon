package audio3d

import (
	"math"
	"testing"
)

func TestCue(t *testing.T) {
	for _, c := range []Cue{{}, {-math.Pi, -math.Pi / 2, 1}, {math.Pi, math.Pi / 2, 2}} {
		if !c.Valid() {
			t.Fatalf("invalid boundary %+v", c)
		}
	}
	for _, c := range []Cue{{Azimuth: math.NaN()}, {Gain: math.Inf(1)}, {Gain: -1}, {Elevation: math.Pi}, {Azimuth: math.Pi + .01}, {Elevation: math.NaN()}} {
		if c.Valid() {
			t.Fatalf("accepted %+v", c)
		}
	}
}
