package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Slats halfway between the floor and lamp cover alternating sections of
// the line. Measure linear visibility against 2048 points on the axis.
func TestTubeAdaptiveVisibility(t *testing.T) {
	s := newLightStage(t, false)
	needsCompute(t, s.r)
	s.p.Environment.Intensity = .00001
	floor := s.add(0, 0, 0, 8, 8)
	floor.Material = 0
	const width = 3.0
	const center = 2.65
	s.p.Lights = []gfx.Light{{Type: gfx.LightTube, Position: mgl32.Vec3{center, 3, 0}, Up: mgl32.Vec3{1, 0, 0}, Width: width, Height: .08, Range: 12, Color: mgl32.Vec3{1, 1, 1}, Intensity: 6, Shadows: true}}
	const pitch = .47
	const bar = .17
	for i := -4; i <= 4; i++ {
		s.add(1.35, 1.5, float32(i)*pitch, 1.6, bar)
	}
	read := func(shadow, adaptive bool) []mgl32.Vec3 {
		s.p.Lights[0].Shadows = shadow
		s.p.Environment.RayTracing = adaptive
		s.p.Frame++
		s.draw(t)
		if adaptive && (!s.r.worldTrace.tubes || s.r.worldTrace.active == 0) {
			t.Fatal("missing tube visibility table")
		}
		if shadow && s.r.views[0].slots != 12 {
			t.Fatalf("atlas uses %d faces", s.r.views[0].slots)
		}
		return (&stage{r: s.r, t: t, w: 64, h: 64}).hdr()
	}
	var fixed, refined float64
	var samples int
	for frame := 0; frame < 5; frame++ {
		slide := float32(frame) * .057
		for i := range s.p.Instances[1:] {
			s.p.Instances[i+1].Transform[14] = float32(i-4)*pitch + slide
		}
		open := read(false, false)
		old := read(true, false)
		next := read(true, true)
		for y := 22; y < 42; y++ {
			z := (float64(y) + .5 - 32) * 6 * math.Tan(.6) / 32
			var count int
			for j := range 2048 {
				at := .5*(z+width*((float64(j)+.5)/2048-.5)) - float64(slide)
				if math.Abs(at-pitch*math.Round(at/pitch)) > bar/2 {
					count++
				}
			}
			want := float64(count) / 2048
			for x := range 4 {
				idx := y*64 + 28 + x
				a, b := float64(old[idx][0]/open[idx][0]), float64(next[idx][0]/open[idx][0])
				fixed += (a - want) * (a - want)
				refined += (b - want) * (b - want)
				samples++
			}
		}
	}
	fixed, refined = math.Sqrt(fixed/float64(samples)), math.Sqrt(refined/float64(samples))
	t.Logf("%d samples, same 12 faces: fixed %.5f adaptive %.5f RMS", samples, fixed, refined)
	if !(refined < fixed*.6 && refined < .1) {
		t.Error("adaptive visibility missed slatted shadows")
	}
}
