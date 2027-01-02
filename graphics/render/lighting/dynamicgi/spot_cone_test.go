package dynamicgi

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/lighting/dynamicgi/photometry"
)

func TestProbeSpotCone(t *testing.T) {
	// A 90° cone with zero inner angle falls off across the hemisphere.
	_, lights, err := prepare(nil, []gfx.Light{{Type: gfx.LightSpot, Outer: math.Pi / 2, Color: mgl32.Vec3{.5, 1, .2}, Intensity: 4}})
	if err != nil {
		t.Fatal(err)
	}
	l := lights[0]
	if l.outerCos != 0 || l.invSpan != 1 || l.range2 != 400 {
		t.Fatalf("spot cutoff %g, inverse span %g, squared range %g", l.outerCos, l.invSpan, l.range2)
	}
}

// The four quadrants of a pattern stay apart up to the widest cone.
func TestWideSpotPattern(t *testing.T) {
	axis := mgl32.Vec3{0, 0, -1}
	for _, outer := range []float32{.8, 1.5, math.Pi / 2} {
		for _, pattern := range []uint32{0x3333, 0xcccc} {
			l := gfx.Light{Type: gfx.LightSpot, Inner: .1, Outer: outer, Pattern: pattern}
			cutoff, _ := photometry.SpotFalloff(&l)
			lit := 0
			for i := range 100 {
				sin, cos := math.Sincos((float64(i) + .5) / 50 * math.Pi)
				beam := mgl32.Vec3{float32(cos), float32(sin), -2}.Normalize()
				if photometry.Gain(photometry.Pack(&l), beam, axis, cutoff) > 0 {
					lit++
				}
			}
			if lit != 50 {
				t.Errorf("outer %v pattern %x: %d of 100 directions lit, want half", outer, pattern, lit)
			}
		}
	}
}
