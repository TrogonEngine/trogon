package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"math"
	"testing"
)

func TestRoofRunoff(t *testing.T) {
	run := func(rise float32, piped bool) float64 {
		h := coastTank(t, 33, .25, func(x, z int) float32 { return 0 })
		r := RoofRunoff{Ridge: mgl32.Vec3{1, 3 + rise, 3}, Eave: mgl32.Vec3{5, 3, 3}, Width: 4}
		if piped {
			r.Downspout = &mgl32.Vec2{6, 6}
		}
		var early float64
		for i := range 120 {
			rain := float32(0)
			if i < 20 {
				rain = 1
			}
			if err := r.Step(h, .5, Forecast{Rain: rain}, nil); err != nil {
				t.Fatal(err)
			}
			if i == 4 {
				early = r.Discharged
			}
		}
		var wet int
		for k, c := range h.cells {
			if c.Depth == 0 {
				continue
			}
			wet++
			if piped && k != 24*h.n+24 || !piped && k%h.n != 20 {
				t.Fatal("wrong discharge point")
			}
		}
		t.Logf("rise %.2f pipe %v: early %.5f m³, collected %.6f, out %.6f, outlets %d", rise, piped, early, r.Collected, r.Discharged, wet)
		if math.Abs(r.Collected-.16) > 1e-7 || math.Abs(r.Collected-r.Discharged-r.Retained()) > 1e-12 || math.Abs(coastMass(h)-.16) > 2e-6 || !piped && wet != 8 || piped && wet != 1 {
			t.Fatal("roof mass or routing")
		}
		return early
	}
	gentle, steep := run(.4, false), run(3, false)
	if steep <= gentle || run(3, true) >= steep {
		t.Fatal("expected slope and gutter delay")
	}
}
