package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A cylindrical lens makes one bright stripe. A pane covers its far
// half, and an inclined mirror sees the same receiver from the side.
func TestCausticIndirect(t *testing.T) {
	s := causticStage(t, 160, 160, Config{HardwareRayQueries: true})
	s.looksDown(6)
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{6, .1, 6})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-.8, -.6, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1}
	white := mgl32.Vec4{1, 1, 1, 1}
	lens := gfx.MaterialParams{BaseColor: white, GlassIOR: 1.35, Optics: gfx.MaterialOptics{SolidGlass: true}}
	s.put(cylinderLens(), lens, mgl32.Vec3{.7, .52, 0}, mgl32.Vec3{.46, .46, .86})
	s.put(shapes.QuadMesh(), gfx.MaterialParams{BaseColor: white, GlassIOR: 1}, mgl32.Vec3{0, .9, .38}, mgl32.Vec3{.38, 1, .38})
	m := mgl32.Vec3{-1.2, 1.5, 0}
	n := mgl32.Vec3{0, 6, 0}.Sub(m).Normalize().Sub(m.Normalize()).Normalize()
	s.put(shapes.CubeMesh(), gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .045}, m, mgl32.Vec3{1, 1, 1})
	mirror := &s.p.Instances[3]
	mirror.Transform = mirror.Transform.Mul4(mgl32.HomogRotate3DZ(float32(math.Atan2(float64(n[1]), float64(n[0]))))).Mul4(mgl32.Scale3D(.012, .68, .8))
	s.p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 2, History: 96, NoFilter: true}
	s.p.Environment.Caustics = gfx.Caustics{Photons: 32768, IndirectRadius: -1}
	read := func(radius float32) [3]float64 {
		s.p.Environment.Caustics.IndirectRadius = radius
		s.p.Views[0].Lens.Cut = true
		s.focused(1)
		s.p.Views[0].Lens.Cut = false
		px := s.focused(64)
		var peaks [3]float64
		for k := range peaks {
			x0, x1 := s.w/2-5, s.w/2+5
			y := s.h/2 - 8
			if k == 1 {
				y += 16
			}
			if k == 2 {
				x0, x1 = 15, 45
			}
			for x := x0; x <= x1; x++ {
				var v float64
				for j := y - 4; j <= y+4; j++ {
					v += float64(px[j*s.w+x][1]) / 9
				}
				peaks[k] = max(peaks[k], v)
			}
		}
		t.Logf("radius %.3f bins %d, stripe peaks directly, through pane and in mirror %.4f %.4f %.4f", radius, s.r.views[0].caustics.bins, peaks[0], peaks[1], peaks[2])
		return peaks
	}
	off := read(-1)
	on := read(.065)
	if !(on[0] > 1 && math.Abs(on[0]/off[0]-1) < .2 && on[1] > off[1]*2 && on[2] > off[2]*1.5 && on[1] > .4*on[0] && on[2] > .15*on[0]) {
		t.Fatal("focus missing in a secondary view")
	}
}
