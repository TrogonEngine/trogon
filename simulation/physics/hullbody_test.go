package physics_test

import (
	"encoding/binary"
	"math"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

// meshOf builds a mesh asset of boxes, each from lo to hi, with the
// corners of each box its own.
func meshOf(boxes ...[2]vec3) *assets.Mesh {
	m := &assets.Mesh{Layout: assets.AttrPosition, IndexFormat: assets.Index32}
	for _, b := range boxes {
		n := m.VertexCount
		for k := range 8 {
			for i := range 3 {
				x := b[0][i]
				if k>>i&1 == 1 {
					x = b[1][i]
				}
				m.Vertices = binary.LittleEndian.AppendUint32(m.Vertices, math.Float32bits(x))
			}
		}
		m.VertexCount += 8
		for _, f := range [6][4]uint32{{0, 1, 3, 2}, {4, 6, 7, 5}, {0, 4, 5, 1}, {2, 3, 7, 6}, {0, 2, 6, 4}, {1, 5, 7, 3}} {
			for _, k := range []uint32{f[0], f[1], f[2], f[0], f[2], f[3]} {
				m.Indices = binary.LittleEndian.AppendUint32(m.Indices, n+k)
			}
		}
	}
	return m
}

var (
	cubeMesh  = uuid.UUID{0x51}
	ellMesh   = uuid.UUID{0x52}
	pairMesh  = uuid.UUID{0x53}
	flatMesh  = uuid.UUID{0x54}
	hullMeshs = map[uuid.UUID]*assets.Mesh{
		cubeMesh: meshOf([2]vec3{{-.5, -.5, -.5}, {.5, .5, .5}}),
		// An L lying on its long bar: 3 m along X, and a 1 m bar 2 m up
		// at its -X end; the corners where they meet are shared.
		ellMesh:  meshOf([2]vec3{{-1.5, -.5, -.5}, {1.5, .5, .5}}, [2]vec3{{-1.5, .5, -.5}, {-.5, 2.5, .5}}),
		pairMesh: meshOf([2]vec3{{-1.5, -.5, -.5}, {-.5, .5, .5}}, [2]vec3{{.5, -.5, -.5}, {1.5, .5, .5}}),
		flatMesh: quad(1),
	}
)

func hullOf(g uuid.UUID) physics.Collider {
	c := physics.DefaultCollider()
	c.Shape, c.Mesh = physics.ShapeHull, g
	return c
}

func compoundOf(g uuid.UUID) physics.Collider {
	c := hullOf(g)
	c.Shape = physics.ShapeCompound
	return c
}

func hullScene(t testing.TB) *scene {
	return newScene(t, physicsplugin.NewMeshes(hullMeshs))
}

// Hull cubes stack and sleep as box cubes do.
func TestHullBoxesStack(t *testing.T) {
	sc := hullScene(t)
	sc.floor()
	var es []world.Entity
	for i := range 4 {
		es = append(es, sc.body(1+i, vec3{0, .5 + 1.02*float32(i), 0}, ident(), hullOf(cubeMesh), nil))
	}
	sc.tick(240)
	sc.noneRefused()
	for i, e := range es {
		p := sc.pos(e)
		if !near(p[1], .5+float32(i), .02) || !near(p[0], 0, .01) || !near(p[2], 0, .01) {
			t.Errorf("cube %d at %v", i, p)
		}
		if !sc.rigid(e).Sleeping {
			t.Errorf("cube %d awake", i)
		}
	}
}

// A compound of two cubes apart falls on a slant and comes to rest on both;
// an L comes to rest on its long bar, and a hull of the L would not.
func TestCompoundFallsAndRests(t *testing.T) {
	sc := hullScene(t)
	sc.floor()
	tilt := quat{W: .98, V: vec3{0, 0, .2}}.Normalize()
	pair := sc.body(1, vec3{0, 2, 0}, tilt, compoundOf(pairMesh), nil)
	ell := sc.body(2, vec3{0, 1.5, 6}, ident(), compoundOf(ellMesh), nil)
	sc.tick(400)
	sc.noneRefused()
	for _, e := range []world.Entity{pair, ell} {
		x := sc.xf(e)
		up := x.Rotation.Rotate(vec3{0, 1, 0})
		if !near(x.Position[1], .5, .02) || up[1] < .999 || !sc.rigid(e).Sleeping {
			t.Errorf("at %v, up %v, asleep %t", x.Position, up, sc.rigid(e).Sleeping)
		}
	}
	// The L's centre of mass is off its middle: a ray down its short bar
	// meets it 2.5 m up.
	if h, ok := sc.sp.RayCast(vec3{-1, 9, 6}, vec3{0, -1, 0}, 20, physics.AllLayers); !ok || h.Entity != id(2) || !near(h.Point[1], 3, .03) {
		t.Errorf("ray down the L: %+v %t", h, ok)
	}
	if h, ok := sc.sp.RayCast(vec3{1, 9, 6}, vec3{0, -1, 0}, 20, physics.AllLayers); !ok || h.Entity != id(2) || !near(h.Point[1], 1, .03) {
		t.Errorf("ray down the long bar: %+v %t", h, ok)
	}
}

// A hull rests on a mesh, a ground, and a static hull; boxes rest on a
// static compound.
func TestHullRestsOnEverything(t *testing.T) {
	sc := hullScene(t)
	c := physics.DefaultCollider()
	c.Shape, c.Mesh = physics.ShapeMesh, flatMesh
	sc.solid(1, vec3{}, ident(), c)
	a := sc.body(2, vec3{0, 1, 0}, ident(), hullOf(cubeMesh), nil)
	sc.solid(3, vec3{5, -.5, 0}, ident(), hullOf(cubeMesh))
	b := sc.body(4, vec3{5, 1, 0}, ident(), hullOf(cubeMesh), func(b *physics.RigidBody) { b.LinearVelocity = vec3{0, -3, 0} })
	sc.solid(5, vec3{0, -.5, 8}, ident(), compoundOf(pairMesh))
	e := sc.body(6, vec3{1, 1.5, 8}, ident(), cube(.5), nil)
	sc.ground(0, ground(-20, 20, .5, 17, 17, flat))
	g := sc.body(7, vec3{-16, 1.5, 24}, quat{W: .95, V: vec3{.2, .1, .2}}.Normalize(), hullOf(cubeMesh), nil)
	sc.tick(300)
	sc.noneRefused()
	for _, c := range []struct {
		e world.Entity
		y float32
	}{{a, .5}, {b, .5}, {e, .5}, {g, .5}} {
		if p := sc.pos(c.e); !near(p[1], c.y, .03) || !sc.rigid(c.e).Sleeping {
			t.Errorf("at %v, asleep %t; want %v up", p, sc.rigid(c.e).Sleeping, c.y)
		}
	}
}

// The same hulls and compounds give the same state, tick by tick.
func TestHullsDeterministic(t *testing.T) {
	run := func() []uint64 {
		sc := hullScene(t)
		sc.floor()
		for i := range 12 {
			c := []physics.Collider{hullOf(cubeMesh), compoundOf(ellMesh), compoundOf(pairMesh), cube(.5)}[i%4]
			rot := quat{W: 1, V: vec3{float32(i%3) * .2, float32(i%5) * .1, .05}}.Normalize()
			sc.body(1+i, vec3{float32(i%3) * 1.2, 1 + 1.5*float32(i/3), float32(i%2) * .7}, rot, c, nil)
		}
		var out []uint64
		for range 30 {
			sc.tick(10)
			out = append(out, sc.w.StateHash())
		}
		return out
	}
	a, b := run(), run()
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("step %d: %x then %x", (i+1)*10, a[i], b[i])
		}
	}
}

// A mesh collider still may not move; a hull of a flat mesh has no volume;
// without the mesh there is nothing to build.
func TestHullRefusals(t *testing.T) {
	sc := hullScene(t)
	c := physics.DefaultCollider()
	c.Shape, c.Mesh = physics.ShapeMesh, cubeMesh
	sc.body(1, vec3{}, ident(), c, nil)
	sc.body(2, vec3{0, 0, 5}, ident(), hullOf(uuid.UUID{0x99}), nil)
	sc.tick(1)
	got := map[uuid.UUID]string{}
	for _, r := range sc.sp.Refused() {
		got[r.Body] = r.Reason
	}
	if !strings.Contains(got[id(1)], "hull or a compound") || !strings.Contains(got[id(2)], "makes no solid") {
		t.Errorf("refused %v", got)
	}
	// A flat mesh is a slab as a compound, and nothing as a hull.
	sc.body(3, vec3{0, 0, 9}, ident(), hullOf(flatMesh), nil)
	sc.body(4, vec3{0, 0, 12}, ident(), compoundOf(flatMesh), nil)
	sc.tick(1)
	got = map[uuid.UUID]string{}
	for _, r := range sc.sp.Refused() {
		got[r.Body] = r.Reason
	}
	if got[id(3)] == "" || got[id(4)] != "" {
		t.Errorf("refused %v", got)
	}
}

// The world waits while a hull's mesh loads, and the body then falls.
func TestHullWaitsForItsMesh(t *testing.T) {
	m := physicsplugin.NewMeshes(hullMeshs)
	m.Hold(true)
	sc := newScene(t, m)
	sc.floor()
	e := sc.body(1, vec3{0, 3, 0}, ident(), hullOf(cubeMesh), nil)
	sc.tick(10)
	if sc.sp.Loading() != 1 || sc.pos(e) != (vec3{0, 3, 0}) {
		t.Fatalf("loading %d, at %v", sc.sp.Loading(), sc.pos(e))
	}
	m.Hold(false)
	sc.tick(120)
	if p := sc.pos(e); !near(p[1], .5, .02) {
		t.Errorf("at %v", p)
	}
}

// Queries and characters see hulls and compounds as solids.
func TestHullQueries(t *testing.T) {
	sc := hullScene(t)
	sc.solid(1, vec3{0, 0, 0}, ident(), hullOf(cubeMesh))
	sc.solid(2, vec3{0, 0, 5}, ident(), compoundOf(pairMesh))
	sc.solid(4, vec3{0, -1, 0}, ident(), box(vec3{20, .5, 20}))
	sc.tick(1)
	mask := physics.AllLayers
	if h, ok := sc.sp.SphereCast(vec3{-5, 0, 0}, .25, vec3{1, 0, 0}, 10, mask); !ok || h.Entity != id(1) || !near(h.Distance, 4.25, .01) {
		t.Errorf("sphere cast: %+v %t", h, ok)
	}
	if h, ok := sc.sp.BoxCast(vec3{0, 5, 0}, ident(), vec3{.2, .2, .2}, vec3{0, -1, 0}, 10, mask); !ok || h.Entity != id(1) || !near(h.Distance, 4.3, .01) {
		t.Errorf("box cast: %+v %t", h, ok)
	}
	// Between the compound's parts there is nothing.
	if h, ok := sc.sp.BoxCast(vec3{0, 5, 5}, ident(), vec3{.2, .2, .2}, vec3{0, -1, 0}, 5, mask); ok {
		t.Errorf("box cast down the gap: %+v", h)
	}
	if h, ok := sc.sp.BoxCast(vec3{1, 5, 5}, ident(), vec3{.2, .2, .2}, vec3{0, -1, 0}, 10, mask); !ok || h.Entity != id(2) || !near(h.Distance, 4.3, .01) {
		t.Errorf("box cast onto a part: %+v %t", h, ok)
	}
	if got := sc.sp.OverlapSphere(vec3{0, 0, 5}, .4, physics.Filter{Mask: mask}, nil); len(got) != 0 {
		t.Errorf("overlap in the gap: %v", got)
	}
	if got := sc.sp.OverlapBox(vec3{1.2, .4, 5}, ident(), vec3{.2, .2, .2}, physics.Filter{Mask: mask}, nil); len(got) != 1 {
		t.Errorf("overlap on a part: %v", got)
	}
	// A character walks into the hull and stops at it.
	ch := sc.character(3, vec3{-3, -.5, 0})
	sc.tick(1)
	sc.walk(ch, vec3{3, 0, 0}, 90)
	if x := sc.pos(ch)[0]; x > -.5-sc.char(ch).Radius+.02 || x < -1.2 {
		t.Errorf("character at %v", sc.pos(ch))
	}
}

// BenchmarkCompoundPile drops 60 compounds and 60 hulls in a heap: the
// tick while they fall, and once they rest awake.
func BenchmarkCompoundPile(b *testing.B) {
	build := func(b *testing.B) *scene {
		sc := hullScene(b)
		sc.floor()
		for i := range 120 {
			c := []physics.Collider{compoundOf(ellMesh), hullOf(cubeMesh), compoundOf(pairMesh)}[i%3]
			pos := vec3{float32(i%4) * 4, 1 + 3*float32(i/16), float32(i/4%4) * 4}
			sc.body(1+i, pos, quat{W: 1, V: vec3{.1 * float32(i%3), 0, .1}}.Normalize(), c, func(b *physics.RigidBody) { b.CanSleep = false })
		}
		return sc
	}
	b.Run("falling", func(b *testing.B) {
		n := 0
		for b.Loop() {
			b.StopTimer()
			sc := build(b)
			b.StartTimer()
			sc.tick(120)
			n += 120
		}
		b.ReportMetric(b.Elapsed().Seconds()*1000/float64(n), "ms/tick")
	})
	b.Run("resting", func(b *testing.B) {
		sc := build(b)
		sc.tick(300)
		b.ReportAllocs()
		for b.Loop() {
			sc.tick(1)
		}
	})
}

// A fast hull and a fast compound stop at a thin wall.
func TestFastHullsDoNotTunnel(t *testing.T) {
	sc := hullScene(t)
	sc.solid(1, vec3{5, 0, 0}, ident(), box(vec3{.05, 5, 5}))
	sc.solid(2, vec3{5, 0, 8}, ident(), box(vec3{.05, 5, 5}))
	slow := func(b *physics.RigidBody) { b.GravityScale, b.LinearVelocity = 0, vec3{80, 0, 0} }
	a := sc.body(3, vec3{0, 0, 0}, ident(), hullOf(cubeMesh), slow)
	b := sc.body(4, vec3{0, 0, 8}, ident(), compoundOf(pairMesh), slow)
	sc.tick(30)
	if x := sc.pos(a)[0]; x > 4.5 {
		t.Errorf("the hull went through, to %v", x)
	}
	if x := sc.pos(b)[0]; x > 3.5 {
		t.Errorf("the compound went through, to %v", x)
	}
}

// Whichever part of a fast compound leads stops at a thin wall.
func TestFastCompoundStopsAtItsFirstPart(t *testing.T) {
	for _, side := range []float32{1, -1} {
		for v := float32(60); v < 120; v += 4 {
			sc := hullScene(t)
			sc.solid(1, vec3{5 * side, 0, 0}, ident(), box(vec3{.05, 5, 5}))
			e := sc.body(2, vec3{}, ident(), compoundOf(pairMesh), func(b *physics.RigidBody) {
				b.GravityScale, b.LinearVelocity = 0, vec3{v * side, 0, 0}
			})
			sc.tick(30)
			if x := sc.pos(e)[0] * side; x > 3.5 {
				t.Errorf("at %v m/s it went through, to %v", v*side, x)
			}
		}
	}
}

// Hulls and compounds rest on a ground with peaks and creases.
func TestHullsOnBumpyGround(t *testing.T) {
	sc := hullScene(t)
	bumps := func(x, z float64) float64 { return .3*math.Abs(math.Sin(x)) + .2*math.Abs(math.Cos(1.3*z)) }
	sc.ground(0, ground(-8, -8, .5, 33, 33, bumps))
	var es []world.Entity
	for i := range 6 {
		c := []physics.Collider{hullOf(cubeMesh), compoundOf(ellMesh), compoundOf(pairMesh)}[i%3]
		es = append(es, sc.body(1+i, vec3{float32(i%3)*4 - 4, 2, float32(i/3)*5 - 2}, ident(), c, nil))
	}
	sc.tick(1200) // a tall L rocks in a crease for a while before it sleeps
	sc.noneRefused()
	for i, e := range es {
		p := sc.pos(e)
		if p[1] < .45 || p[1] > 1.2 || !sc.rigid(e).Sleeping {
			t.Errorf("body %d at %v, asleep %t", i, p, sc.rigid(e).Sleeping)
		}
	}
}

// A restored world goes on as it did also if a mesh has a hull or compound
// at more scales than its cache keeps: what slept sleeps on, and what a
// platform carries moves along.
func TestManyScalesRestore(t *testing.T) {
	for name, col := range map[string]physics.Collider{"hull": hullOf(cubeMesh), "compound": compoundOf(cubeMesh)} {
		sc := hullScene(t)
		sc.floor()
		for i := range 12 {
			s := 1 + float32(i)*.05
			b := sc.body(10+i, vec3{float32(i) * 3, s / 2, 0}, ident(), col, nil)
			w := sc.solid(30+i, vec3{float32(i) * 3, 0, 9}, ident(), col)
			k := sc.solid(50+i, vec3{float32(i) * 3, 0, 18}, ident(), kinematic(col))
			for _, e := range []world.Entity{b, w, k} {
				sc.xf(e).Scale = vec3{s, s, s}
			}
			sc.body(70+i, vec3{float32(i) * 3, s/2 + .2, 18}, ident(), cube(.2), nil)
		}
		sc.body(2, vec3{0, .5, -9}, ident(), cube(.5), nil)
		ride := func(ticks int) (hashes []uint64) {
			for range ticks {
				for i := range 12 {
					sc.xf(sc.lookup(50 + i)).Position[2] += .01
				}
				sc.tick(1)
				hashes = append(hashes, sc.w.StateHash())
			}
			return hashes
		}
		sc.tick(120)
		ride(5)
		saved, err := sc.w.CheckpointResources()
		if err != nil {
			t.Fatal(err)
		}
		tick := sc.app.Clock().Tick()
		want := ride(30)
		if err := sc.w.RestoreResources(saved); err != nil {
			t.Fatal(err)
		}
		sc.app.Clock().Restore(tick)
		if got := ride(30); !slices.Equal(got, want) {
			t.Errorf("%s: another state after the restore", name)
		}
		for _, n := range []int{2, 10, 21} {
			if !sc.rigid(sc.lookup(n)).Sleeping {
				t.Errorf("%s: body %d woke", name, n)
			}
		}
	}
}

// Meshes are released some minutes after their last collider is gone, or
// with the last world that has them, and come back when they are needed.
func TestUnusedMeshesAreReleased(t *testing.T) {
	const idle = 18000
	m := physicsplugin.NewMeshes(hullMeshs)
	sc := newScene(t, m)
	held := func(want int, when string) {
		t.Helper()
		if n := m.Held(); n != want {
			t.Errorf("%s: %d meshes held, want %d", when, n, want)
		}
	}
	c := physics.DefaultCollider()
	c.Shape, c.Mesh = physics.ShapeMesh, flatMesh
	floor := sc.solid(1, vec3{}, ident(), c)
	sc.solid(2, vec3{0, 1, 5}, ident(), hullOf(cubeMesh))
	pair := sc.solid(3, vec3{0, 1, 9}, ident(), kinematic(compoundOf(pairMesh)))
	sc.tick(1)
	held(3, "all used")
	for _, e := range []world.Entity{floor, pair} {
		if err := sc.s.Destroy(e); err != nil {
			t.Fatal(err)
		}
	}
	sc.tick(idle)
	held(3, "a while later")

	// Going back in time does not make them older or younger.
	saved, err := sc.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	if err := sc.w.RestoreResources(saved); err != nil {
		t.Fatal(err)
	}
	sc.tick(1)
	held(1, "long unused")

	sc.solid(4, vec3{}, ident(), c)
	e := sc.body(5, vec3{0, .7, 0}, ident(), hullOf(cubeMesh), nil)
	sc.tick(60)
	held(2, "back")
	if y := sc.pos(e)[1]; !near(y, .5, .02) {
		t.Errorf("the cube rests at %v m on the mesh that came back", y)
	}

	// Another world holds one of them, also while it stands still.
	w, err := sc.app.CreateWorld(core.WorldConfig{Name: "other", Mode: core.WorldPlay, StepOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := world.StoreOf(w)
	sp, _ := physics.SpaceOf(w)
	two := &scene{t: t, app: sc.app, w: w, s: s, sp: sp}
	two.solid(1, vec3{}, ident(), hullOf(cubeMesh))
	if err := w.RequestTicks(1); err != nil {
		t.Fatal(err)
	}
	sc.tick(1)
	for _, e := range []world.Entity{e, sc.lookup(2)} {
		if err := sc.s.Destroy(e); err != nil {
			t.Fatal(err)
		}
	}
	sc.tick(idle + 1)
	held(2, "one in each world")
	if err := sc.app.DestroyWorld(w); err != nil {
		t.Fatal(err)
	}
	held(1, "one world gone")
	if err := sc.app.DestroyWorld(sc.w); err != nil {
		t.Fatal(err)
	}
	held(0, "both gone")
}

// Bodies of one mesh at many scales do not build their hulls again in each
// step that moves them.
func TestManyScalesAllocateNothing(t *testing.T) {
	sc := hullScene(t)
	for i := range 20 {
		e := sc.body(10+i, vec3{float32(i) * 3, 0, 0}, ident(), hullOf(cubeMesh), func(b *physics.RigidBody) {
			b.GravityScale, b.AngularVelocity = 0, vec3{1, 0, 0}
		})
		s := 1 + float32(i)*.05
		sc.xf(e).Scale = vec3{s, s, s}
	}
	sc.tick(80)
	if n := testing.AllocsPerRun(40, func() { sc.tick(1) }); n != 0 {
		t.Errorf("a step allocates %v times", n)
	}
}
