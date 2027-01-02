package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// Project a two-colour slide through an index-one aperture. Swapping the
// two halves has identical average power, but must reverse the actual focus.
func TestReferenceCausticPicture(t *testing.T) {
	image := &LightImage{Size: 64}
	for frame := range 2 {
		data := make([]float32, 64*64*3)
		for i := range 64 * 64 {
			data[3*i+((i%64/32)^frame)] = 1
		}
		image.Frames = append(image.Frames, data)
	}
	s := causticStage(t, 128, 128, Config{LightImages: []*LightImage{image}, HardwareRayQueries: true})
	s.looksDown(6)
	s.p.Sun = gfx.DirectionalLight{}
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{6, .1, 6})
	s.put(shapes.CubeMesh(), gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1, Optics: gfx.MaterialOptics{SolidGlass: true}}, mgl32.Vec3{.9, 1.2, 0}, mgl32.Vec3{.55, .02, .65})
	s.p.Lights = []gfx.Light{{Type: gfx.LightSpot, Position: mgl32.Vec3{3, 4, 0}, Direction: mgl32.Vec3{-.6, -.8, 0}, Outer: .55, Inner: .43, Color: mgl32.Vec3{1, 1, 1}, Intensity: 40, Range: 20, Radius: -1, Shadows: true, Image: 1}}
	c := ReferenceSettings{Samples: 1, Bounces: 1, Seed: 17, Centred: true, ResetHistory: true, Caustics: ReferenceCaustics{Photons: 1 << 17, Radius: .095}}
	capture := func(frame int, photons uint32) [2]mgl32.Vec3 {
		t.Helper()
		if err := s.r.ShowLightImage(1, float32(frame)); err != nil {
			t.Fatal(err)
		}
		c.Caustics.Photons = photons
		img := captureCaustics(t, s, c)
		var sides [2]mgl32.Vec3
		for i, p := range img.Pixels {
			side := (i / s.w) / (s.h / 2)
			sides[side] = sides[side].Add(p.Indirect)
		}
		t.Logf("scene %t, image %d, %d photons: %v", c.Scene, frame, photons, sides)
		return sides
	}
	for _, scene := range []bool{false, true} {
		c.Scene = scene
		dense := capture(0, 1<<17)
		low := capture(0, 8192)
		flipped := capture(1, 8192)
		for i := range 2 {
			if !(dense[i][1-i] > 8*dense[i][i] && flipped[i][i] > 8*flipped[i][1-i] && math.Abs(float64(low[i][1-i]/dense[i][1-i])-1) < .1) {
				t.Error("slide colour or integrated power", scene, i)
			}
		}
	}
	s.p.Environment.Caustics.Photons = 16384
	s.focused(4)
	if err := s.r.ShowLightImage(1, 0); err != nil {
		t.Fatal(err)
	}
	s.settle(1)
	if !s.r.views[0].caustics.motion.reject {
		t.Fatal("an equal-mean slide change retained history")
	}
}
