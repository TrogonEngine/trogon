package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/testscene"
)

func ceilingDoor() gfx.Portal {
	return gfx.Portal{
		Transform: mgl32.Translate3D(0, 2, 0).Mul4(mgl32.HomogRotate3DX(math.Pi / 2)),
		Exit:      mgl32.Translate3D(50, 2, 0).Mul4(mgl32.HomogRotate3DX(-math.Pi / 2)),
		Size:      mgl32.Vec2{.4, .4}, Tint: mgl32.Vec3{.25, .5, 1},
	}
}

func TestPortalDirect(t *testing.T) {
	for _, mode := range []string{"radiometric", "scene", "traced"} {
		t.Run(mode, func(t *testing.T) {
			const n = 64
			s := causticStage(t, n, n, Config{})
			s.looksDown(1.5)
			p := s.p
			s.put(testscene.QuadMesh(), matte(.8), mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
			p.Lights = []gfx.Light{{Position: mgl32.Vec3{0, 4, 0}, Color: mgl32.Vec3{1, 1, 1}, Intensity: 32, Range: 12, Shadows: true}}
			at, edge, corner := s.floorPixel(0, 0), s.floorPixel(.52, 0), s.floorPixel(.32, .32)
			read := func() []mgl32.Vec3 {
				if mode == "traced" {
					p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedDirect, NoReuse: true, NoFilter: true, History: 1}
					p.Views[0].Lens.Cut = true
					return s.traced(gfx.TracedDirect, 2)
				}
				f := captureCaustics(t, s, ReferenceSettings{Samples: 2, Bounces: 1, Scene: mode == "scene", ResetHistory: true})
				px := make([]mgl32.Vec3, len(f.Pixels))
				for i := range px {
					px[i] = f.Pixels[i].Beauty()
				}
				return px
			}
			sample := func() mgl32.Vec3 { return around(read(), at, n, 1) }
			control := sample()
			p.Lights[0].Position[0] = 50
			closed := sample()
			q := ceilingDoor()
			p.Portals = []gfx.Portal{q}
			px := read()
			inside := around(px, at, n, 1)
			outside := around(px, edge, n, 1)
			square := around(px, corner, n, 1)
			p.Portals[0].Round = true
			round := around(read(), corner, n, 1)
			s.put(testscene.CubeMesh(), matte(0), mgl32.Vec3{0, 1.8, 0}, mgl32.Vec3{1, .04, 1})
			near := sample()
			p.Instances[1].Transform = mgl32.Translate3D(50, 3, 0).Mul4(mgl32.Scale3D(1, .04, 1))
			far := sample()
			p.Instances[1].Transform = mgl32.Translate3D(50, 5, 0).Mul4(mgl32.Scale3D(1, .04, 1))
			beyond := sample()
			t.Logf("control %.4v closed %.4v linked %.4v edge %.4v corner %.4v round %.4v blockers %.4v %.4v past %.4v", control, closed, inside, outside, square, round, near, far, beyond)
			for k, c := range control {
				if !(c > .03 && math.Abs(float64(inside[k]/c-q.Tint[k])) < .04 && square[k] > .85*inside[k] && beyond[k] > .95*inside[k] && max(closed[k], outside[k], round[k], near[k], far[k]) < .02*c) {
					t.Fatal("portal direct lighting", k)
				}
			}
		})
	}
}
