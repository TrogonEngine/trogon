package act_test

import (
	"math"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/simulation/ai/act"
	"github.com/trogonengine/trogon/simulation/ai/behave"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// meshDoor is a floor of 20 m square with a wall along x = 0, thick metres
// wide, that only a link leads through.
func meshDoor(t *testing.T, thick float64) *act.Mesh {
	t.Helper()
	box := func(y, hx, hy float64) nav.Solid {
		return nav.Solid{HalfExtents: nav.Vec3{X: hx, Y: hy, Z: 10}, Transform: nav.Transform{Origin: nav.Vec3{Y: y}}}
	}
	mesh, err := nav.BakeMesh(nav.MeshConfig{
		Bounds:   nav.Bounds{Min: nav.Vec3{X: -10, Y: -1, Z: -10}, Max: nav.Vec3{X: 10, Y: 3, Z: 10}},
		CellSize: .1, CellHeight: .1, AgentRadius: .3, AgentHeight: 1.8, MaxClimb: .35, MaxSlope: math.Pi / 4,
	}, []nav.Solid{box(-.5, 10, .5), box(1, thick/2, 1)})
	if err != nil {
		t.Fatal(err)
	}
	mesh, err = mesh.WithLinks([]nav.MeshLink{{Kind: "door", From: nav.Vec3{X: -thick/2 - .5}, To: nav.Vec3{X: thick/2 + .5}, Cost: 1, TwoWay: true}})
	if err != nil {
		t.Fatal(err)
	}
	return &act.Mesh{Mesh: mesh}
}

// A walk that is interrupted on a link can start again from there, wherever
// that was.
func TestInterruptOnLink(t *testing.T) {
	to := mgl32.Vec3{3, 0, 0}
	for name, ground := range map[string]act.Ground{"grid": door(t), "mesh": meshDoor(t, 2)} {
		for _, stop := range []float32{-1.3, -.7, -.3, -.1, 0, .1, .3, .7, 1.3} {
			r := start(t, ground, mgl32.Vec3{-3, 0, 0}, behave.Do("go_to", behave.With{"to": to}))
			for r.a.body.At[0] < stop {
				if s := r.step(); s != behave.Running {
					t.Fatalf("%s: %v at %v", name, s, r.a.body.At)
				}
			}
			r.tree.Stop(r.now, &r.state, r.a)
			if len(r.a.body.Route) != 0 {
				t.Fatalf("%s: still on its way", name)
			}
			r.until(behave.Success)
			if d := dist(r.a.body.At, to); d > .3 {
				t.Errorf("%s: stopped at %v, now %v m away", name, stop, d)
			}
		}
	}
}

// The same in a crowd, where the agent stands on the link too.
func TestCrowdInterruptOnLink(t *testing.T) {
	h := newHerd(t, door(t), .2, []mgl32.Vec3{{-3, 0, 0}}, []mgl32.Vec3{{3, 0, 0}})
	for h.bodies[0].body.At[0] < -.1 {
		h.step()
	}
	h.tree.Stop(h.now, &h.states[0], h.bodies[0])
	h.arrive(20)
}

// A door further along closes while the body is on a link.
func TestRecheckDoorsOnLink(t *testing.T) {
	g := door(t)
	r := start(t, g, mgl32.Vec3{-3, 0, 0}, behave.Do("go_to", behave.With{"to": mgl32.Vec3{5, 0, 0}}))
	for r.a.body.At[0] < -.1 {
		r.step()
	}
	before := g.Grid
	var err error
	if g.Grid, err = before.WithDoor(r.now, []nav.Cell{{X: 25, Z: 20}}, false); err != nil {
		t.Fatal(err)
	}
	if _, hit := g.RecheckDoors(before, &r.a.body); !hit {
		t.Fatal("missed the closed door ahead")
	}
	r.until(behave.Success)
}

// Pushed onto forbidden ground, a body finds its way off it.
func TestWalkOffForbiddenGround(t *testing.T) {
	g := floor(t, 21, 21)
	var err error
	if g.Grid, err = g.Grid.WithAreas([]nav.Area{{Kind: "lava", Rect: nav.Rect{Min: nav.Cell{X: 8, Z: 0}, Max: nav.Cell{X: 12, Z: 18}}}}); err != nil {
		t.Fatal(err)
	}
	if g.Profile, err = nav.NewProfile([]nav.AreaCost{{Kind: "lava", Forbidden: true}}); err != nil {
		t.Fatal(err)
	}
	start(t, g, mgl32.Vec3{4.4, 0, 5}, behave.Do("go_to", behave.With{"to": mgl32.Vec3{9, 0, 5}})).until(behave.Success)
}

// No route starts deep inside a wall, so a chase through one keeps to its
// route until the body is across.
func TestChaseThroughThickWall(t *testing.T) {
	foe := mgl32.Vec3{3, 0, 0}
	r := start(t, meshDoor(t, 2), mgl32.Vec3{-3, 0, 0}, behave.Do("chase", behave.With{"target": uuid.UUID{7}}))
	back := float32(-3)
	r.a.guide.Locate = func(uuid.UUID) (mgl32.Vec3, bool) {
		at := r.a.body.At
		if at[0] < back-1e-3 && at[0] < 1.4 {
			t.Fatalf("turned back from %v to %v", back, at[0])
		}
		back = at[0]
		// From side to side, for a new route every few ticks.
		foe[2] = float32(3 * math.Sin(float64(r.now)/20))
		if back > 1.4 {
			foe[2] = 5
		}
		return foe, true
	}
	r.until(behave.Success)
}
