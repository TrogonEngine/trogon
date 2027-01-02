package act_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/simulation/ai/act"
	"github.com/trogonengine/trogon/simulation/ai/behave"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// herd is a crowd of bodies that each go to a point of their own. One that
// fails tries again in the next tick.
type herd struct {
	t       *testing.T
	grid    *act.Grid
	tree    *behave.Tree[*agent]
	guide   *act.Guide
	bodies  []*agent
	states  []behave.State
	there   []bool
	walkers []nav.Agent
	crowd   nav.Crowd
	now     uint64
}

func newHerd(t *testing.T, grid *act.Grid, radius float64, from, to []mgl32.Vec3) *herd {
	t.Helper()
	r := start(t, grid, from[0], behave.Do("go_to", behave.With{"to": "$to"}))
	key, err := r.tree.Key[mgl32.Vec3]("to")
	if err != nil {
		t.Fatal(err)
	}
	h := &herd{t: t, grid: grid, tree: r.tree, guide: r.a.guide, there: make([]bool, len(from))}
	for i := range from {
		id := uuid.UUID{byte(i)}
		h.bodies = append(h.bodies, &agent{act.Body{At: from[i]}, h.guide})
		h.states = append(h.states, r.tree.NewState(1, id))
		h.states[i].Set(key, to[i])
		h.walkers = append(h.walkers, nav.Agent{ID: id, Position: grid.Point(from[i]), Radius: radius / grid.Size, Acceleration: 20})
	}
	return h
}

func (h *herd) step() {
	h.t.Helper()
	h.guide.Begin()
	for i, b := range h.bodies {
		if !h.there[i] {
			h.there[i] = h.tree.Step(h.now, &h.states[i], b) == behave.Success
		}
		h.grid.Lead(&b.body, &h.walkers[i], h.now)
	}
	if err := h.crowd.Step(h.grid.Grid, 1./rate, h.walkers); err != nil {
		h.t.Fatal(err)
	}
	for i, b := range h.bodies {
		h.walkers[i].Advance(1. / rate)
		h.grid.Follow(&b.body, &h.walkers[i], 1./rate)
	}
	h.now++
}

// arrive steps until every body has been at its point.
func (h *herd) arrive(seconds int) {
	h.t.Helper()
	for range seconds * rate {
		if h.step(); !slices.Contains(h.there, false) {
			return
		}
	}
	for i, b := range h.bodies {
		h.t.Errorf("body %d: there %v, at %v in state %d", i, h.there[i], b.body.At, h.walkers[i].State)
	}
}

func floor(t *testing.T, width, depth int, solid ...nav.Rect) *act.Grid {
	t.Helper()
	g, err := nav.Bake(width, depth, 0, solid)
	if err != nil {
		t.Fatal(err)
	}
	return &act.Grid{Grid: g, Size: .5}
}

func TestCrowdSharesGoal(t *testing.T) {
	to := mgl32.Vec3{5, 0, 5}
	newHerd(t, floor(t, 21, 21), .3,
		[]mgl32.Vec3{{1, 0, 5}, {9, 0, 5.2}, {5, 0, 9}, {5, 0, 1}},
		[]mgl32.Vec3{to, to, to, to}).arrive(30)
}

// In a corridor one cell wide a body that stands makes way by walking ahead.
func TestCrowdPushesThroughCorridor(t *testing.T) {
	newHerd(t, floor(t, 21, 1), .2,
		[]mgl32.Vec3{{1, 0, 0}, {5, 0, 0}},
		[]mgl32.Vec3{{9, 0, 0}, {5, 0, 0}}).arrive(30)
}

func TestCrowdLeavesClosedDoor(t *testing.T) {
	h := newHerd(t, floor(t, 21, 21), .3, []mgl32.Vec3{{5, 0, 5}}, []mgl32.Vec3{{9, 0, 5}})
	var err error
	if h.grid.Grid, err = h.grid.Grid.WithDoor(1, []nav.Cell{{X: 10, Z: 10}}, false); err != nil {
		t.Fatal(err)
	}
	h.arrive(20)
}

// door is room with a link across its wall.
func door(t *testing.T) *act.Grid {
	t.Helper()
	g := room(t)
	var err error
	g.Grid, err = g.Grid.WithLinks([]nav.Link{{Kind: "door", From: nav.Cell{X: 19, Z: 20}, To: nav.Cell{X: 21, Z: 20}, Cost: 2, TwoWay: true}})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestCrowdCrossesLink(t *testing.T) {
	a, b := mgl32.Vec3{-3, 0, 0}, mgl32.Vec3{3, 0, 0}
	h := newHerd(t, door(t), .2, []mgl32.Vec3{a}, []mgl32.Vec3{b})
	for range 6 * rate {
		before := h.bodies[0].body.At
		h.step()
		if d := dist(before, h.bodies[0].body.At); d > 1.5/rate+1e-4 {
			t.Fatalf("jumped %v m from %v", d, before)
		}
		if f := h.bodies[0].body.Forward(); !h.there[0] && f[0] < .9 {
			t.Fatalf("faces %v at %v", f, before)
		}
	}
	if !h.there[0] {
		t.Fatalf("still at %v in state %d", h.bodies[0].body.At, h.walkers[0].State)
	}
	// Both ways at once, and one after the other.
	newHerd(t, door(t), .2, []mgl32.Vec3{a, b, {-4, 0, 0}}, []mgl32.Vec3{b, a, {4, 0, 0}}).arrive(20)
}

// A search from the middle of a link finds no ground to start on, so a chase
// waits with it until the body is across.
func TestChaseAcrossLink(t *testing.T) {
	foe := mgl32.Vec3{3, 0, 0}
	r := start(t, door(t), mgl32.Vec3{-3, 0, 0}, behave.Do("chase", behave.With{"target": uuid.UUID{7}}))
	r.a.guide.Locate = func(uuid.UUID) (mgl32.Vec3, bool) {
		if r.a.body.At[0] > -.1 {
			foe = mgl32.Vec3{3, 0, 5}
		}
		return foe, true
	}
	r.until(behave.Success)
	if d := dist(r.a.body.At, foe); d > .25 {
		t.Errorf("stopped %v m away", d)
	}
}

// A target that runs up and down behind the wall asks for a new route every
// few ticks. None of them may lead the body back to the near end of the link.
func TestChaseRunnerAcrossLink(t *testing.T) {
	for _, crowd := range []bool{false, true} {
		g := door(t)
		g.Size, g.Origin = 1, mgl32.Vec3{-20, 0, -20}
		foe, pace := mgl32.Vec3{2, 0, 0}, float32(3./rate)
		r := start(t, g, mgl32.Vec3{-3, 0, 0}, behave.Do("chase", behave.With{"target": uuid.UUID{7}}))
		r.a.guide.Locate = func(uuid.UUID) (mgl32.Vec3, bool) {
			if foe[2] += pace; foe[2] > 2 || foe[2] < -2 {
				pace = -pace
			}
			return foe, true
		}
		b := &r.a.body
		walkers := []nav.Agent{{Position: g.Point(b.At), Radius: .2, Acceleration: 20}}
		var c nav.Crowd
		for now := uint64(0); b.At[0] < 1; now++ {
			if now == 6*rate {
				t.Fatalf("crowd %v: still at %v", crowd, b.At)
			}
			r.a.guide.Begin()
			if s := r.tree.Step(now, &r.state, r.a); s != behave.Running {
				t.Fatalf("crowd %v: ended in %v at %v", crowd, s, b.At)
			}
			if !crowd {
				b.Advance(1. / rate)
				continue
			}
			g.Lead(b, &walkers[0], now)
			if err := c.Step(g.Grid, 1./rate, walkers); err != nil {
				t.Fatal(err)
			}
			walkers[0].Advance(1. / rate)
			g.Follow(b, &walkers[0], 1./rate)
		}
	}
}

// A body that lands back on the near side of a wall goes around its end again,
// and not through the gap that its profile forbids.
func TestCrowdKeepsProfile(t *testing.T) {
	g := floor(t, 21, 20, nav.Rect{Min: nav.Cell{X: 10, Z: 0}, Max: nav.Cell{X: 10, Z: 14}}, nav.Rect{Min: nav.Cell{X: 10, Z: 16}, Max: nav.Cell{X: 10, Z: 17}})
	gap := nav.Cell{X: 10, Z: 15}
	var err error
	if g.Grid, err = g.Grid.WithAreas([]nav.Area{{Kind: "lava", Rect: nav.Rect{Min: gap, Max: gap}}}); err != nil {
		t.Fatal(err)
	}
	if g.Profile, err = nav.NewProfile([]nav.AreaCost{{Kind: "lava", Forbidden: true}}); err != nil {
		t.Fatal(err)
	}
	h := newHerd(t, g, .2, []mgl32.Vec3{{4, 0, 8.5}}, []mgl32.Vec3{{6, 0, 7.5}})
	thrown := false
	for range 30 * rate {
		h.step()
		a := &h.walkers[0]
		if !thrown && a.Next == len(a.Route.Points)-1 && a.Position.X > 10.6 {
			thrown = true
			a.Position = nav.Point{X: 9, Z: 17}
			h.bodies[0].body.At = g.World(a.Position)
		}
		if a.Position.Cell() == gap {
			t.Fatal("walks through the forbidden gap")
		}
	}
	if !thrown || !h.there[0] {
		t.Errorf("thrown back %v, there %v, at %v", thrown, h.there[0], h.bodies[0].body.At)
	}
}
