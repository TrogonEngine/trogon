package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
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
			s.put(shapes.QuadMesh(), matte(.8), mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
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
			s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{0, 1.8, 0}, mgl32.Vec3{1, .04, 1})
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

// directAt reads the light at the centre of the floor in one of the modes
// that connect lights through openings.
func directAt(t *testing.T, s *stage, mode string) mgl32.Vec3 {
	t.Helper()
	at := s.floorPixel(0, 0)
	if mode == "traced" {
		s.p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedDirect, NoReuse: true, NoFilter: true, History: 1}
		s.p.Views[0].Lens.Cut = true
		return around(s.traced(gfx.TracedDirect, 2), at, s.w, 1)
	}
	f := captureCaustics(t, s, ReferenceSettings{Scene: mode == "scene", Centred: true, Samples: 4, Bounces: 1, ResetHistory: true})
	return f.Pixels[at].Direct
}

// An opening between a surface and the sun shows another place. The sun
// comes from there, tinted, and what stands there blocks it.
func TestPortalDirectVisibility(t *testing.T) {
	for _, mode := range []string{"radiometric", "scene", "traced"} {
		t.Run(mode, func(t *testing.T) {
			s := causticStage(t, 32, 32, Config{})
			s.looksDown(1.5)
			s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{4, 4, 4}, Shadows: true}
			s.put(shapes.QuadMesh(), matte(.8), mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
			door := ceilingDoor()
			door.Size, door.Round, door.Tint = mgl32.Vec2{4, 4}, true, mgl32.Vec3{1, .25, .5}
			look := func(openings ...gfx.Portal) mgl32.Vec3 {
				s.p.Portals = openings
				return directAt(t, s, mode)
			}
			open := look()
			tint := look(door)
			s.p.Sun.Shadows = false
			bare := look(door)
			s.p.Sun.Shadows = true
			// Turned over, the exit looks down and away from the sun.
			away := door
			away.Exit = mgl32.Translate3D(50, 2, 0).Mul4(mgl32.HomogRotate3DX(math.Pi / 2))
			dark := look(away)
			s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{50, 4, 0}, mgl32.Vec3{3, .1, 3})
			blocked := look(door)
			t.Logf("open %.4v tinted %.4v without shadows %.4v away %.4v blocked %.4v", open, tint, bare, dark, blocked)
			for k, c := range open {
				if c < .05 || mgl32.Abs(tint[k]/c-door.Tint[k]) > .02 || mgl32.Abs(bare[k]/c-door.Tint[k]) > .02 || dark[k] > .01*c || blocked[k] > .01*c {
					t.Error("sunlight through an opening", k)
				}
			}
		})
	}
}

// Two openings in one place carry the light of a lamp once.
func TestPortalSpotVisibility(t *testing.T) {
	for _, mode := range []string{"radiometric", "scene", "traced"} {
		t.Run(mode, func(t *testing.T) {
			s := causticStage(t, 32, 32, Config{})
			s.looksDown(1.5)
			s.put(shapes.QuadMesh(), matte(.8), mgl32.Vec3{}, mgl32.Vec3{3, 1, 3})
			gate := ceilingDoor()
			gate.Size, gate.Round, gate.Tint = mgl32.Vec2{3, 3}, true, mgl32.Vec3{1, .25, .5}
			s.p.Lights = []gfx.Light{{Type: gfx.LightSpot, Position: mgl32.Vec3{50, 6, 0}, Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Intensity: 100, Range: 12, Radius: -1, Shadows: true}}
			look := func(gates ...gfx.Portal) mgl32.Vec3 {
				s.p.Portals = gates
				return directAt(t, s, mode)
			}
			off := look()
			lit := look(gate)
			twice := look(gate, gate)
			// A gate nearer to the floor leads to a place without light.
			near := gate
			near.Transform[13] = 1.7
			near.Exit[12] = 90
			hidden := look(gate, near)
			// Behind the first gate, a lamp on this side no longer shows.
			s.p.Lights[0].Position = mgl32.Vec3{0, 6, 0}
			here := look()
			covered := look(near)
			s.p.Lights[0].Position = mgl32.Vec3{50, 6, 0}
			s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{50, 4, 0}, mgl32.Vec3{1, .1, 1})
			blocked := look(gate)
			t.Logf("off %.4v lit %.4v twice %.4v hidden %.4v here %.4v covered %.4v blocked %.4v", off, lit, twice, hidden, here, covered, blocked)
			if lit[0] < .05 || lit[1] > .35*lit[0] || lit[2] < .4*lit[0] || twice.Sub(lit).Len() > .02*lit[0] || here[0] < .9*lit[0] {
				t.Error("spotlight through an opening")
			}
			for _, c := range []mgl32.Vec3{off, hidden, covered, blocked} {
				if c[0] > .01*lit[0] {
					t.Error("light where none arrives", c)
				}
			}
		})
	}
}
