package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// The lamp's rectangular proxy is edge-on at the centre for the entire
// rotation. Only the finite radius of the tube can light the receiver.
func TestTubeWaterAndDecal(t *testing.T) {
	for _, kind := range []string{"decal", "liquid", "ocean"} {
		t.Run(kind, func(t *testing.T) {
			var s *stage
			var z float32
			white := mgl32.Vec4{1, 1, 1, 1}
			switch kind {
			case "liquid":
				s = liquidFireStage(t)
				z = -2
			case "ocean":
				var o *Ocean
				s, o, _ = seaStage(t, 64, 64, OceanConfig{Grid: 64, Radius: 64, Amplitude: .002})
				if err := o.Append(s.p, OceanFrame{Calm: 1}); err != nil {
					t.Fatal(err)
				}
			case "decal":
				s = newStage(t, 64, 64, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, DisableRayTracing: true})
				s.p.Instances = []gfx.Instance{{Mesh: s.mesh(solid()), Material: s.surface(matte(0)), Color: white, Transform: mgl32.Translate3D(-3, -1, -3).Mul4(mgl32.Scale3D(6, 1, 6))}}
				s.p.Decals = []gfx.Decal{{Transform: mgl32.HomogRotate3DX(-math.Pi / 2).Mul4(mgl32.Scale3D(5, 5, .3)), Material: s.surface(matte(1)), Color: white}}
			}
			s.p.Sun = gfx.DirectionalLight{}
			s.p.Environment.Intensity = .00001
			v := &s.p.Views[0]
			v.View = mgl32.LookAtV(mgl32.Vec3{0, 3, z}, mgl32.Vec3{0, 0, z}, mgl32.Vec3{0, 0, -1})
			v.Proj = gfx.PerspectiveReverseZ(.65, 1, .05)
			if err := s.r.PrewarmMaterials(); err != nil {
				t.Fatal(err)
			}
			read := func() float32 {
				px := s.settle(2)
				return around(px, 32*64+32, 64, 2)[0]
			}
			black := read()
			for step := range 5 {
				a := float64(step) * math.Pi / 8
				s.p.Lights = []gfx.Light{{Type: gfx.LightTube, Position: mgl32.Vec3{0, 1.5, z}, Direction: mgl32.Vec3{0, 0, 1}, Up: mgl32.Vec3{float32(math.Cos(a)), float32(math.Sin(a)), 0}, Width: 1.7, Height: .28, Range: 12, Color: white.Vec3(), Intensity: 2}}
				gain := read() - black
				t.Logf("angle %.1f, baseline %.4f, gain %.5f", a*180/math.Pi, black, gain)
				if !(gain > .002 && gain < 100) {
					t.Error("missing or unstable round emitter")
				}
			}
			if kind == "decal" && s.r.Stats().Decals.Drawn != 1 {
				t.Fatal("missing decal")
			}
		})
	}
}
