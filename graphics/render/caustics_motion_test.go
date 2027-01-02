package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A thin index-one slab is a known aperture. Its projected centroid is
// analytic even when the lamp and receiver move independently. Measure
// the linear history before the spatial filter, albedo and tonemapping.
func TestCausticMotion(t *testing.T) {
	s := causticStage(t, 128, 128, Config{})
	dev, ok := s.r.dev.(gfx.BufferReader)
	if !ok {
		t.Skip("storage readback")
	}
	s.r.dev = readableStorage{s.r.dev}
	s.looksDown(6)
	s.p.Sun = gfx.DirectionalLight{}
	plate := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1, Optics: gfx.MaterialOptics{SolidGlass: true}}
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{6, .1, 6})
	s.put(shapes.CubeMesh(), plate, mgl32.Vec3{0, 1.2, 0}, mgl32.Vec3{.15, .01, .2})
	s.p.Instances[0].MotionID = 17
	s.p.Instances[1].MotionID = 19
	s.p.Environment.Caustics.Photons = 16384
	s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{2.4, 4, 0}, Intensity: 20, Range: 60, Radius: -1, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}}
	s.focused(3)
	data := make([]byte, s.w*s.h*12)
	get := func(y float64) (centre, energy, history, left float64) {
		vt := &s.r.views[0]
		g := &vt.caustics
		start := uint64(causticPhotonsAt+g.budget*causticPhotonWords+(1-g.flip)*vt.bw*vt.bh*3) * 4
		if err := dev.ReadBuffer(g.buf, start, data); err != nil {
			t.Fatal(err)
		}
		dx := 2 * math.Tan(.4) * (6 - y) / float64(s.w)
		for i := range s.w * s.h {
			p := data[i*12:]
			x := (float64(i%s.w) + .5 - float64(s.w)/2) * dx
			flux := float64(halfValue(p)) * dx * dx
			energy += flux
			centre += x * flux
			history += float64(halfValue(p[6:])) * flux
			if x < 0 {
				left += flux
			}
		}
		if !(energy > 0) {
			t.Fatal("empty focus")
		}
		return centre / energy, energy, history / energy, left
	}
	for _, what := range []string{"lamp", "glass", "receiver"} {
		var lag, kept, flux, drift float64
		for tick := range 9 {
			lamp, glass, y := 2.4, 0., 0.
			switch what {
			case "lamp":
				lamp += .14 * float64(tick)
			case "glass":
				glass -= .07 * float64(tick)
			case "receiver":
				y = .07 * float64(tick)
			}
			s.p.Lights[0].Position[0] = float32(lamp)
			s.p.Instances[1].Transform[12] = float32(glass)
			s.p.Instances[0].Transform[13] = float32(y - .1)
			s.p.Views[0].Lens.Cut = tick == 0
			s.settle(1)
			x, energy, n, _ := get(y)
			want := glass + (glass-lamp)*(1.2-y)/(4-1.2)
			if tick == 0 {
				flux = energy
				continue
			}
			// Inverse square falloff at the aperture changes with lamp distance.
			lag = max(lag, math.Abs(x-want)*64/((6-y)*math.Tan(.4)))
			kept += n / 8
			// Power through a small aperture scales as cos(theta)/r².
			// The aperture height stays fixed, so cos(theta) scales as 1/r.
			r := math.Hypot(lamp-glass, 2.8) / math.Hypot(2.4, 2.8)
			drift = max(drift, math.Abs(energy/flux*r*r*r-1))
		}
		t.Logf("%s max centroid lag %.4f px, mean history %.3f, max flux error %.5f", what, lag, kept, drift)
		if !(lag < .9 && kept > 2 && drift < .1) {
			t.Errorf("misaligned %s history", what)
		}
	}
	s.p.Views[0].Lens.Cut = true
	s.p.Lights[0].Position[0] = -2.4
	s.settle(1)
	_, energy, frames, ghost := get(.56)
	t.Logf("cut flux %.5f, previous side %.7f, frames %.2f", energy, ghost, frames)
	if ghost != 0 || frames != 1 {
		t.Fatal("cut retained history")
	}
}
