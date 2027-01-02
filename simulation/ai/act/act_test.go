package act_test

import (
	"fmt"
	"math"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
	"github.com/trogonengine/trogon/simulation/ai/act"
	"github.com/trogonengine/trogon/simulation/ai/behave"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

type agent struct {
	body  act.Body
	guide *act.Guide
}

func (a *agent) Body() *act.Body   { return &a.body }
func (a *agent) Guide() *act.Guide { return a.guide }

const rate = 60

// room is 20 m square around the origin in cells of half a metre, with a wall
// along x = 0 that leaves only z < -8 open.
func room(t testing.TB) *act.Grid {
	t.Helper()
	g, err := nav.Bake(41, 41, 0, []nav.Rect{{Min: nav.Cell{X: 20, Z: 4}, Max: nav.Cell{X: 20, Z: 40}}})
	if err != nil {
		t.Fatal(err)
	}
	return &act.Grid{Grid: g, Origin: mgl32.Vec3{-10, 0, -10}, Size: .5}
}

type run struct {
	t     testing.TB
	tree  *behave.Tree[*agent]
	state behave.State
	a     *agent
	now   uint64
}

func start(t testing.TB, ground act.Ground, at mgl32.Vec3, root behave.Node) *run {
	t.Helper()
	lib := behave.NewLibrary[*agent]()
	act.Register(lib)
	tree, err := behave.Spec{Board: []behave.Entry{{Name: "to", Type: "point"}, {Name: "stop", Type: "int"}}, Root: root}.Compile(lib)
	if err != nil {
		t.Fatal(err)
	}
	return &run{t, tree, tree.NewState(1, uuid.UUID{}), &agent{act.Body{At: at}, &act.Guide{Ground: ground, Rate: rate}}, 0}
}

func (r *run) step() behave.Status {
	r.a.guide.Begin()
	s := r.tree.Step(r.now, &r.state, r.a)
	r.a.body.Advance(1. / rate)
	r.now++
	return s
}

// until steps to the end of the tree and returns the seconds it took.
func (r *run) until(want behave.Status) float64 {
	r.t.Helper()
	for i := range 60 * rate {
		if s := r.step(); s != behave.Running {
			if s != want {
				r.t.Fatalf("ended in %v, want %v, at %v", s, want, r.a.body.At)
			}
			if r.a.body.Velocity != (mgl32.Vec3{}) || len(r.a.body.Route) != 0 {
				r.t.Error("the body still wants to move")
			}
			return float64(i) / rate
		}
	}
	r.t.Fatalf("still running after a minute, at %v", r.a.body.At)
	return 0
}

func dist(a, b mgl32.Vec3) float64 { return float64(a.Sub(b).Len()) }

func TestGoTo(t *testing.T) {
	to := mgl32.Vec3{5, 0, 5}
	r := start(t, room(t), mgl32.Vec3{-5, 0, 5}, behave.Do("go_to", behave.With{"to": to, "speed": 3}))
	took := r.until(behave.Success)
	if d := dist(r.a.body.At, to); d > .25 {
		t.Errorf("stopped %v m away", d)
	}
	// Around the wall it is 2·√(5² + 13.5²) m or a little more.
	if took < 28.5/3 || took > 31./3 {
		t.Errorf("took %v s", took)
	}
	if f := r.a.body.Forward(); f[2] < .5 {
		t.Errorf("does not face the way it came: %v", f)
	}
}

func TestNoWay(t *testing.T) {
	inside := mgl32.Vec3{0, 0, 5} // the wall
	start(t, room(t), mgl32.Vec3{-5, 0, 5}, behave.Do("go_to", behave.With{"to": inside})).until(behave.Failure)
	r := start(t, room(t), mgl32.Vec3{-5, 0, 5}, behave.Do("go_to", behave.With{"to": inside, "closest": true}))
	r.until(behave.Success)
	if d := dist(r.a.body.At, inside); d > .8 {
		t.Errorf("stopped %v m from the wall", d)
	}
}

func TestChase(t *testing.T) {
	foe, at := uuid.UUID{7}, mgl32.Vec3{4, 0, 4}
	r := start(t, room(t), mgl32.Vec3{2, 0, 8}, behave.Do("chase", behave.With{"target": foe, "speed": 4, "reach": 1}))
	r.a.guide.Locate = func(id uuid.UUID) (mgl32.Vec3, bool) { return at, id == foe }
	plans, last := 0, uint64(math.MaxUint64)
	for i := 0; ; i++ {
		if at[2] > -9 {
			at[2] -= 2. / rate
		}
		s := r.step()
		if len(r.a.body.Route) > 0 && r.a.body.Planned != last {
			plans, last = plans+1, r.a.body.Planned
		}
		if s == behave.Success {
			break
		}
		if s != behave.Running || i > 600 {
			t.Fatalf("%v after %d ticks", s, i)
		}
	}
	if d := dist(r.a.body.At, at); d > 1.1 {
		t.Errorf("caught it %v m away", d)
	}
	if plans < 2 || plans > 20 {
		t.Errorf("looked for %d routes", plans)
	}
	r.a.guide.Locate = func(uuid.UUID) (mgl32.Vec3, bool) { return mgl32.Vec3{}, false }
	r.until(behave.Failure)
}

func TestPatrol(t *testing.T) {
	r := start(t, room(t), mgl32.Vec3{-5, 0, 5}, behave.Do("patrol", behave.With{"stop": "$stop", "speed": 4}))
	r.a.body.Patrol = []mgl32.Vec3{{-5, 0, 0}, {-8, 0, 0}, {-8, 0, 5}}
	for _, at := range []mgl32.Vec3{{-5, 0, 0}, {-8, 0, 0}, {-8, 0, 5}, {-5, 0, 0}} {
		r.until(behave.Success)
		if d := dist(r.a.body.At, at); d > .25 {
			t.Fatalf("at %v, want %v", r.a.body.At, at)
		}
	}
	r.a.body.Patrol = nil
	r.until(behave.Failure)
}

func TestFlee(t *testing.T) {
	// Straight away leads out of the room.
	from, at := mgl32.Vec3{-7, 0, 5}, mgl32.Vec3{-8, 0, 5}
	r := start(t, room(t), at, behave.Do("flee", behave.With{"from": from, "distance": 6, "speed": 4}))
	r.until(behave.Success)
	if d := dist(r.a.body.At, from); d < 6 {
		t.Errorf("only %v m away", d)
	}
	// Nowhere is far enough.
	start(t, room(t), at, behave.Do("flee", behave.With{"from": from, "distance": 60})).until(behave.Failure)
}

// What an agent flees from runs past it and waits ahead: the agent turns away
// instead of walking on into it.
func TestFleeMovingThreat(t *testing.T) {
	open := floor(t, 81, 81)
	at := open.World(nav.Point{X: 40, Z: 40})
	for _, stop := range []mgl32.Vec3{{7, 0, -4.6}, {5, 0, -3.4}, {-3, 0, 6}} {
		r := start(t, open, at, behave.Do("flee", behave.With{"from": "$to", "distance": 10}))
		key, err := r.tree.Key[mgl32.Vec3]("to")
		if err != nil {
			t.Fatal(err)
		}
		foe, wait := at.Add(mgl32.Vec3{-3, 0, 2}), at.Add(stop)
		first, nearest := 0., math.Inf(1)
		for s := behave.Running; s == behave.Running; {
			if d := wait.Sub(foe); d.Len() > .1 {
				foe = foe.Add(d.Mul(4.5 / rate / d.Len()))
			} else {
				if d := dist(r.a.body.At, foe); first == 0 {
					first = d
				}
				nearest = min(nearest, dist(r.a.body.At, foe))
			}
			r.state.Set(key, foe)
			if s = r.step(); r.now > 60*rate {
				t.Fatalf("still fleeing from %v at %v", foe, r.a.body.At)
			}
		}
		if nearest < first-.3 {
			t.Errorf("%v: %.2f m away when it stopped, then as near as %.2f m", stop, first, nearest)
		}
	}
}

// With no better way out a cornered agent keeps the one it has.
func TestFleeKeepsRoute(t *testing.T) {
	g := floor(t, 41, 1) // a corridor 20 m long
	r := start(t, g, mgl32.Vec3{12, 0, 0}, behave.Do("flee", behave.With{"from": "$to", "distance": 8}))
	key, err := r.tree.Key[mgl32.Vec3]("to")
	if err != nil {
		t.Fatal(err)
	}
	r.state.Set(key, mgl32.Vec3{11, 0, 0})
	for r.a.body.At[0] < 14 {
		r.step()
	}
	r.state.Set(key, mgl32.Vec3{13, 0, 0}) // it followed, and the corridor ends before 8 m from there
	for r.a.body.At[0] < 19 {
		if s := r.step(); s != behave.Running {
			t.Fatalf("%v at %v", s, r.a.body.At)
		}
	}
}

func TestLookAround(t *testing.T) {
	r := start(t, room(t), mgl32.Vec3{-5, 0, 5}, behave.Do("look_around", behave.With{"ticks": 80, "angle": 1}))
	r.a.body.Yaw = .5
	least, most := 9., -9.
	for r.step() == behave.Running {
		least, most = min(least, r.a.body.Yaw), max(most, r.a.body.Yaw)
	}
	if math.Abs(r.a.body.Yaw-.5) > 1e-9 || math.Abs(least+.5) > 1e-3 || math.Abs(most-1.5) > 1e-3 {
		t.Errorf("looked from %v to %v and ended at %v", least, most, r.a.body.Yaw)
	}
}

func TestTurnsAtItsPace(t *testing.T) {
	r := start(t, room(t), mgl32.Vec3{-5, 0, 0}, behave.Do("go_to", behave.With{"to": mgl32.Vec3{-5, 0, 8}}))
	r.a.body.Turn = math.Pi // half a turn takes a second
	for i := range 60 {
		r.step()
		if want := float64(i+1) * math.Pi / 60; math.Abs(math.Abs(r.a.body.Yaw)-want) > 1e-6 {
			t.Fatalf("tick %d faces %v, want %v", i, r.a.body.Yaw, want)
		}
	}
}

func TestStopHalts(t *testing.T) {
	r := start(t, room(t), mgl32.Vec3{-5, 0, 5}, behave.Limit(3, behave.Do("go_to", behave.With{"to": mgl32.Vec3{-5, 0, 0}})))
	r.until(behave.Failure)
}

// With one search a tick the second agent waits a tick and nobody is lost.
func TestSearchBudget(t *testing.T) {
	r := start(t, room(t), mgl32.Vec3{-5, 0, 5}, behave.Do("go_to", behave.With{"to": mgl32.Vec3{-5, 0, 0}}))
	r.a.guide.Searches = 1
	other := &agent{act.Body{At: mgl32.Vec3{-6, 0, 5}}, r.a.guide}
	s := r.tree.NewState(1, uuid.UUID{1})
	for now := range uint64(2) {
		r.a.guide.Begin()
		r.tree.Step(now, &r.state, r.a)
		if got := r.tree.Step(now, &s, other); got != behave.Running || (len(other.body.Route) > 0) != (now == 1) {
			t.Fatalf("tick %d: %v with route %v", now, got, other.body.Route)
		}
	}
}

// Guards who see someone behind a closed wall search in every tick, for the
// chase and for the patrol between. The last one still gets its routes.
func TestSearchTurns(t *testing.T) {
	g := floor(t, 41, 41, nav.Rect{Min: nav.Cell{X: 20}, Max: nav.Cell{X: 20, Z: 40}})
	g.Origin = mgl32.Vec3{-10, 0, -10}
	for _, n := range []int{8, 15, 16, 17, 33, 100} {
		var last *agent
		lib := behave.NewLibrary[*agent]()
		act.Register(lib)
		lib.Condition("sees", func(b behave.Tick[*agent]) bool { return b.Game != last })
		tree, err := behave.Spec{Board: []behave.Entry{{Name: "stop", Type: "int"}}, Root: behave.Selector(
			behave.Interrupt(behave.If("sees"), behave.Do("chase", behave.With{"target": uuid.UUID{7}})),
			behave.Do("patrol", behave.With{"stop": "$stop"}),
		)}.Compile(lib)
		if err != nil {
			t.Fatal(err)
		}
		guide := &act.Guide{Ground: g, Rate: rate, Locate: func(uuid.UUID) (mgl32.Vec3, bool) { return mgl32.Vec3{5, 0, 0}, true }}
		var agents []*agent
		var states []behave.State
		for i := range n + 1 {
			agents = append(agents, &agent{act.Body{At: mgl32.Vec3{-3, 0, float32(i%20)*.5 - 5}, Patrol: []mgl32.Vec3{{-5, 0, 8}, {-5, 0, -8}}}, guide})
			states = append(states, tree.NewState(1, uuid.UUID{byte(i)}))
		}
		last = agents[n]
		waited, longest := 0, 0
		for now := range uint64(30 * rate) {
			guide.Begin()
			for i, a := range agents {
				tree.Step(now, &states[i], a)
				a.body.Advance(1. / rate)
			}
			if waited++; len(last.body.Route) > 0 {
				waited = 0
			}
			longest = max(longest, waited)
		}
		if longest > 2+2*n/8 {
			t.Errorf("%d guards: the last one waited %d ticks", n, longest)
		}
	}
}

// walls is a floor of 20 m square with a wall along x = 0. Nobody gets nearer
// to the wall's middle than 0.55 m.
func walls(t *testing.T) *act.Mesh {
	t.Helper()
	box := func(x, y, z, hx, hy, hz float64) nav.Solid {
		return nav.Solid{HalfExtents: nav.Vec3{X: hx, Y: hy, Z: hz}, Transform: nav.Transform{Origin: nav.Vec3{X: x, Y: y, Z: z}}}
	}
	mesh, err := nav.BakeMesh(nav.MeshConfig{
		Bounds:   nav.Bounds{Min: nav.Vec3{X: -10, Y: -1, Z: -10}, Max: nav.Vec3{X: 10, Y: 3, Z: 10}},
		CellSize: .1, CellHeight: .1, AgentRadius: .3, AgentHeight: 1.8, MaxClimb: .35, MaxSlope: math.Pi / 4,
	}, []nav.Solid{box(0, -.5, 0, 10, .5, 10), box(0, 1, 2, .25, 1, 8)})
	if err != nil {
		t.Fatal(err)
	}
	return &act.Mesh{Mesh: mesh}
}

func TestMesh(t *testing.T) {
	to := mgl32.Vec3{5, 0, 5}
	r := start(t, walls(t), mgl32.Vec3{-5, 0, 5}, behave.Do("go_to", behave.With{"to": to, "speed": 3}))
	if took := r.until(behave.Success); took < 8 || took > 9.5 {
		t.Errorf("took %v s", took)
	}
	if d := dist(r.a.body.At, to); d > .3 {
		t.Errorf("stopped %v m away", d)
	}
}

// A goal against a wall is off the mesh. The route ends in reach of it, but the
// body stops a little earlier, out of reach.
func TestGoalAgainstWall(t *testing.T) {
	foe, mesh := uuid.UUID{7}, walls(t)
	for _, x := range []float32{-.38, -.4, -.42, -.44} {
		to := mgl32.Vec3{x, 0, 5}
		for name, root := range map[string]behave.Node{
			"go_to":  behave.Do("go_to", behave.With{"to": to}),
			"patrol": behave.Do("patrol", behave.With{"stop": "$stop"}),
			"chase":  behave.Do("chase", behave.With{"target": foe}),
		} {
			t.Run(fmt.Sprint(name, x), func(t *testing.T) {
				r := start(t, mesh, mgl32.Vec3{-3, 0, 5}, root)
				r.a.body.Patrol = []mgl32.Vec3{to, {-3, 0, 5}}
				r.a.guide.Locate = func(uuid.UUID) (mgl32.Vec3, bool) { return to, true }
				r.until(behave.Success)
				if d := dist(r.a.body.At, to); d > .35 {
					t.Errorf("stopped %v m away", d)
				}
			})
		}
	}
}

// The way around this wall is longer than the search goes by default.
func TestSearchLimit(t *testing.T) {
	g := floor(t, 300, 300, nav.Rect{Min: nav.Cell{X: 150, Z: 0}, Max: nav.Cell{X: 150, Z: 290}})
	from, to := g.World(nav.Point{X: 100, Z: 20}), g.World(nav.Point{X: 200, Z: 20})
	walks := map[string]behave.Node{
		"go_to":  behave.Do("go_to", behave.With{"to": to}),
		"patrol": behave.Do("patrol", behave.With{"stop": "$stop"}),
	}
	for name, root := range walks {
		for limit, want := range map[int]behave.Status{0: behave.Failure, 90_000: behave.Running} {
			g.Limit = limit
			r := start(t, g, from, root)
			r.a.body.Patrol = []mgl32.Vec3{to, from}
			if s := r.step(); s != want {
				t.Errorf("%s with limit %d: %v, want %v", name, limit, s, want)
			}
		}
	}
}

// A chase over a hill keeps to the ground, so it can plan again on top of it
// when its target moves.
func TestMeshHill(t *testing.T) {
	for name, height := range map[string]func(x, z float64) float64{
		"ridge": func(x, z float64) float64 { return max(0, 4-.5*math.Abs(x-10)) },
		// Inside one tile, where no outline shows it.
		"round": func(x, z float64) float64 { return 3 * math.Exp(-((x-10)*(x-10)+(z-10)*(z-10))/20) },
	} {
		const n = 41
		heights := make([]float64, n*n)
		for i := range heights {
			heights[i] = height(float64(i%n)*.5, float64(i/n)*.5)
		}
		mesh, err := nav.BakeMesh(nav.MeshConfig{
			Bounds:   nav.Bounds{Min: nav.Vec3{Y: -1}, Max: nav.Vec3{X: 20, Y: 8, Z: 20}},
			CellSize: .1, CellHeight: .1, AgentRadius: .3, AgentHeight: 1.8, MaxClimb: .35, MaxSlope: math.Pi / 4, TileSize: 200,
		}, []nav.Solid{{Shape: nav.SolidGround, Spacing: .5, Width: n, Depth: n, Heights: heights}})
		if err != nil {
			t.Fatal(err)
		}
		foe := mgl32.Vec3{19, 0, 10}
		r := start(t, &act.Mesh{Mesh: mesh}, mgl32.Vec3{1, 0, 10}, behave.Do("chase", behave.With{"target": uuid.UUID{7}, "speed": 3}))
		r.a.guide.Locate = func(uuid.UUID) (mgl32.Vec3, bool) {
			at := r.a.body.At
			if at[0] >= 10 {
				foe = mgl32.Vec3{19, 0, 18}
			}
			if off := float64(at[1]) - height(float64(at[0]), float64(at[2])); math.Abs(off) > .6 {
				t.Fatalf("%s: at %v, %v m off the ground", name, at, off)
			}
			return foe, true
		}
		r.until(behave.Success)
		if d := dist(r.a.body.At, foe); d > .5 {
			t.Errorf("%s: stopped %v m away", name, d)
		}
	}
}

// Two bodies in a crowd walk through each other's place without touching.
func TestCrowd(t *testing.T) {
	grid := room(t)
	r := start(t, grid, mgl32.Vec3{-8, 0, 0}, behave.Do("go_to", behave.With{"to": "$to"}))
	to, err := r.tree.Key[mgl32.Vec3]("to")
	if err != nil {
		t.Fatal(err)
	}
	crowd, err := nav.NewCrowd(nav.CrowdConfig{})
	if err != nil {
		t.Fatal(err)
	}
	ends := [2]mgl32.Vec3{{-8, 0, 0}, {-2, 0, 0}}
	var states [2]behave.State
	bodies, walkers := [2]*agent{}, make([]nav.Agent, 2)
	for i := range bodies {
		bodies[i] = &agent{act.Body{At: ends[i]}, r.a.guide}
		states[i] = r.tree.NewState(1, uuid.UUID{byte(i)})
		states[i].Set(to, ends[1-i])
		walkers[i] = nav.Agent{ID: uuid.UUID{byte(i)}, Position: grid.Point(ends[i]), Radius: .6, Acceleration: 20}
	}
	closest, there := 99., [2]bool{}
	for now := range uint64(10 * rate) {
		r.a.guide.Begin()
		for i, b := range bodies {
			if !there[i] {
				there[i] = r.tree.Step(now, &states[i], b) == behave.Success
			}
			grid.Lead(&b.body, &walkers[i], now)
		}
		if err := crowd.Step(grid.Grid, 1./rate, walkers); err != nil {
			t.Fatal(err)
		}
		for i, b := range bodies {
			walkers[i].Advance(1. / rate)
			grid.Follow(&b.body, &walkers[i], 1./rate)
		}
		closest = min(closest, dist(bodies[0].body.At, bodies[1].body.At))
	}
	if !there[0] || !there[1] || closest < .55 {
		t.Errorf("arrived %v, as near as %v m with a radius of 0.3 m each", there, closest)
	}
}

func TestSameOnEveryProcessor(t *testing.T) { exacttest.Check(t, []string{"."}) }
