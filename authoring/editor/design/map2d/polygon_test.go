package map2d

import (
	"bytes"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func addRamp(t *testing.T, st world.Store, e world.Entity) *Polygon {
	t.Helper()
	ramp := GetPolygon(st, e)
	ramp.Enabled = true
	c, err := st.Add(e, PolygonComponentID)
	if err != nil {
		t.Fatal(err)
	}
	p := c.(*Polygon)
	*p = ramp
	return p
}

func TestPolygonProjection(t *testing.T) {
	st, e, b := fallingTile(t, physics.ShapeBox)
	b.Dynamic = false
	p := addRamp(t, st, e)
	if err := p.SetVertices([]mgl32.Vec2{{0, 0}, {2, 0}, {2, 1}}); err != nil {
		t.Fatal(err)
	}
	tr := st.Get(e, world.TransformComponentID).(*world.Transform)
	tr.Position = mgl32.Vec3{10, 20, 3}
	tr.Scale = mgl32.Vec3{-2, 3, 1}
	tr.Rotation = mgl32.QuatRotate(math.Pi/2, mgl32.Vec3{0, 0, 1})
	col := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
	col.Center = mgl32.Vec3{.5, -.25, 2}
	box, role, shape := Project(st, e)
	if role != Solid || shape.Count != 3 || abs(box.MinX-7.75) > .0001 || abs(box.MaxX-10.75) > .0001 || abs(box.MinY-15) > .0001 || abs(box.MaxY-19) > .0001 {
		t.Fatal(box, role, shape)
	}
	for i, want := range []mgl32.Vec2{{1.5, 2}, {1.5, -2}, {-1.5, -2}} {
		if shape.Vertices[i].Sub(want).Len() > .0001 {
			t.Fatalf("corner %d moved: %v, want %v", i, shape.Vertices[i], want)
		}
	}
	r := NewRun(Route{{2, 0}})
	if err := r.Step(st, 1); err != nil {
		t.Fatal(err)
	}
	// This ray enters the diagonal edge three metres below the top of
	// the bounding box. Negative X scale must leave the shape convex.
	hit, ok := r.space.RayCast(mgl32.Vec2{8.5, 25}, mgl32.Vec2{0, -1}, 20, 1)
	if !ok || hit.ID != st.ID(e) || abs(hit.Point[1]-16) > .0001 {
		t.Fatal("ray missed projected edge", hit)
	}
	p.Enabled = false
	if err := r.Step(st, 2); err != nil {
		t.Fatal(err)
	}
	if hit, ok := r.space.RayCast(mgl32.Vec2{8.5, 25}, mgl32.Vec2{0, -1}, 20, 1); ok {
		t.Fatal("old polygon still collides", hit)
	}
	if _, _, shape := Project(st, e); shape.Count != 0 {
		t.Fatal("polygon still enabled")
	}
}

func TestPolygonPlay(t *testing.T) {
	st := build(t, player, floor, piece{at: mgl32.Vec2{3, 1}, half: mgl32.Vec2{2, 1}})
	for _, b := range mustRead(t, st).Solids {
		if b.MaxY > 0 {
			e, _ := st.Lookup(b.ID)
			addRamp(t, st, e)
		}
	}
	result := run(t, st, Route{{55, Right}})
	if result.X <= 2 || result.Y < .5 || result.Y > 1.9 || abs(result.Y-(result.X+.3-1)*.5) > .02 {
		t.Fatal("player did not climb the triangular face", result)
	}
	// An empty corner of the trigger's bounds must not win the route.
	st = build(t, player, floor, piece{at: mgl32.Vec2{1, 0}, half: mgl32.Vec2{2, 1}, trigger: true})
	e, _ := st.Lookup(mustRead(t, st).Goals[0].ID)
	addRamp(t, st, e)
	got := run(t, st, Route{{10, 0}, {30, Right}})
	if !got.Reached || got.GoalTick <= 10 {
		t.Fatal("triangle trigger used rectangular bounds", got)
	}
}

func TestPolygonValidation(t *testing.T) {
	valid := DefaultPolygon(mgl32.Vec2{2, 1})
	for _, points := range [][]mgl32.Vec2{
		nil, {{1, 1}, {1, 2}}, make([]mgl32.Vec2, MaxVertices+1),
		{{0, 0}, {0, 1}, {1, 0}}, // clockwise
		{{0, 0}, {1, 0}, {2, 0}}, // collinear
		{{0, 0}, {1, 0}, {1, 0}, {0, 1}},
		{{0, 0}, {2, 0}, {.5, .5}, {0, 2}}, // concave
		{{0, 0}, {1, 0}, {0, float32(math.NaN())}},
	} {
		p := valid
		if err := p.SetVertices(points); err == nil || p != valid {
			t.Fatalf("invalid edit affected the original: %v", points)
		}
	}
	for _, kind := range []string{"scale", "clockwise", "count", "circle", "missing collider", "player"} {
		t.Run(kind, func(t *testing.T) {
			st, e, b := fallingTile(t, physics.ShapeBox)
			b.Dynamic = false
			p := addRamp(t, st, e)
			switch kind {
			case "scale":
				st.Get(e, world.TransformComponentID).(*world.Transform).Scale[0] = .0001
			case "clockwise":
				p.P0, p.P2 = p.P2, p.P0
			case "count":
				p.Count = 255
			case "circle":
				st.Get(e, physics.ColliderComponentID).(*physics.Collider).Shape = physics.ShapeSphere
			case "missing collider":
				if err := st.Remove(e, physics.ColliderComponentID); err != nil {
					t.Fatal(err)
				}
			case "player":
				if _, err := st.Add(e, physics.CharacterBodyComponentID); err != nil {
					t.Fatal(err)
				}
			}
			r := NewRun(DefaultRoute)
			if err := r.Step(st, 1); err == nil || !strings.Contains(err.Error(), st.ID(e).String()) || r.Result().Ticks != 0 {
				t.Fatal("malformed polygon", err)
			}
		})
	}
}

func TestPolygonPersistence(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := core.NewApp(store.NewPlugin(), Plugin{})
	check(a.Start())
	defer a.Shutdown()
	root := t.TempDir()
	check(os.WriteFile(filepath.Join(root, "level.scene"), []byte(`{"schema_version":1,"entities":[]}`), 0600))
	d, err := document.Open(a, root, "level.scene", false)
	check(err)
	id, err := d.Spawn("ramp", []world.SceneComponent{{Name: "world.transform"}, {Name: "physics.collider"}, {Name: "game.tag", Raw: []byte(`{"id":"hill"}`)}})
	check(err)
	initial := DefaultPolygon(mgl32.Vec2{.5, .5})
	assert := func(want Polygon, present bool) {
		t.Helper()
		st, _ := world.StoreOf(d.World())
		e, ok := st.Lookup(id)
		if !ok || st.Has(e, PolygonComponentID) != present || GetPolygon(st, e) != want {
			t.Fatal("wrong polygon", GetPolygon(st, e), want)
		}
		if raw, err := d.Opaque(id, "game.tag"); err != nil || !bytes.Contains(raw, []byte("hill")) {
			t.Fatal("lost unrelated tag", err)
		}
	}
	check(SetPolygon(d, id, initial))
	assert(initial, false)
	ramp := initial
	ramp.Enabled = true
	check(SetPolygon(d, id, ramp))
	assert(ramp, true)
	check(d.Undo())
	assert(initial, false)
	check(d.Redo())
	oct := ramp
	points := []mgl32.Vec2{{-1, -2}, {1, -2}, {2, -1}, {2, 1}, {1, 2}, {-1, 2}, {-2, 1}, {-2, -1}}
	check(oct.SetVertices(points))
	if !slices.Equal(oct.Vertices(), points) || !oct.Enabled {
		t.Fatal("lost polygon corners")
	}
	points[0][0] = 0
	oct.Vertices()[0][0] = 0
	if oct.P0[0] != -1 {
		t.Fatal("vertex alias")
	}
	check(SetPolygon(d, id, oct))
	check(d.Undo())
	assert(ramp, true)
	check(d.Redo())
	assert(oct, true)
	bad := oct
	bad.P2 = bad.P1
	if SetPolygon(d, id, bad) == nil {
		t.Fatal("accepted duplicate corner")
	}
	assert(oct, true)
	check(d.Save())
	check(d.Close())
	d, err = document.Open(a, root, "level.scene", false)
	check(err)
	defer d.Close()
	assert(oct, true)
	oct.Enabled = false
	check(SetPolygon(d, id, oct))
	assert(oct, true)
	check(d.Undo())
	oct.Enabled = true
	assert(oct, true)
}

func TestPolygonBodyReplay(t *testing.T) {
	st, e, b := fallingTile(t, physics.ShapeBox)
	b.FixedRotation = true
	p := addRamp(t, st, e)
	if err := p.SetVertices([]mgl32.Vec2{{-.75, -.5}, {.75, -.5}, {.25, .5}, {-.25, .5}}); err != nil {
		t.Fatal(err)
	}
	scene, id := fixedBodyScene(st, e)
	route := Route{{120, 0}, {60, Right}}
	play := func(live bool) Result {
		st := build(t)
		if _, err := world.Instantiate(st, scene, core.ScenePersist); err != nil {
			t.Fatal(err)
		}
		r := NewRun(route)
		for tick := uint64(1); tick <= route.Len(); tick++ {
			var err error
			if live {
				err = r.StepInput(st, tick, route.At(tick))
			} else {
				err = r.Step(st, tick)
			}
			if err != nil {
				t.Fatal(err)
			}
			if tick == 120 {
				v, ok := r.Body(id)
				if !ok || !v.Sleeping || abs(v.Position[1]-.5) > .01 {
					t.Fatal("trapezoid failed to settle", v.Position)
				}
			}
		}
		v, _ := r.Body(id)
		if v.Position[0] < 3.5 || r.Result().X < 2 {
			t.Fatal("trapezoid did not move", v.Position, r.Result())
		}
		return r.Result()
	}
	a, live := play(false), play(true)
	const want = "6016f2bf4408375b6b4fef2c8e97255621dbf81ad24e6eacf450b382d3bdb27a"
	if hex.EncodeToString(a.Hash[:]) != want {
		t.Fatalf("tick %d, state hash %x, want %s", a.Ticks, a.Hash, want)
	}
	if a.Hash != live.Hash {
		t.Fatal("polygon replay diverged", a, live)
	}
}

func TestPolygonOneWay(t *testing.T) {
	st := build(t, player, floor, piece{at: mgl32.Vec2{0, 1.1}, half: mgl32.Vec2{2, .1}})
	m := mustRead(t, st)
	e, _ := st.Lookup(m.Player)
	c := st.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody)
	c.Radius, c.Height = .2, .3
	for _, b := range m.Solids {
		if b.MinY <= 0 {
			continue
		}
		tile, _ := st.Lookup(b.ID)
		addRamp(t, st, tile)
		v, err := st.Add(tile, PlatformComponentID)
		if err != nil {
			t.Fatal(err)
		}
		v.(*Platform).OneWay = true
	}
	r := NewRun(Route{{1, 0}, {1, Jump}, {48, 0}, {1, Drop}, {39, 0}})
	for tick := uint64(1); !r.Done(); tick++ {
		if err := r.Step(st, tick); err != nil {
			t.Fatal(err)
		}
		switch tick {
		case 25:
			if r.Result().Y < 1.5 {
				t.Fatal("blocked jump", r.Result())
			}
		case 50:
			if !c.OnFloor || abs(r.Result().Y-1.115) > .001 {
				t.Fatal("missed sloping face", r.Result())
			}
		}
	}
	if abs(r.Result().Y-.005) > .001 {
		t.Fatal("drop failed", r.Result())
	}
}

func TestPolygonAllocs(t *testing.T) {
	st, e, _ := fallingTile(t, physics.ShapeBox)
	addRamp(t, st, e)
	r := NewRun(Route{{400, 0}})
	tick := uint64(0)
	step := func() {
		tick++
		if err := r.Step(st, tick); err != nil {
			t.Fatal(err)
		}
	}
	for range 120 {
		step()
	}
	if n := testing.AllocsPerRun(100, step); n != 0 {
		t.Fatalf("%g allocations per tick", n)
	}
}

// A free triangle spins around its centroid, which differs from both
// the box centre and the entity origin. Check the silhouette shown in Play.
func TestPolygonSpin(t *testing.T) {
	st, e, b := fallingTile(t, physics.ShapeBox)
	b.AngularVelocity = 2
	addRamp(t, st, e)
	col := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
	col.Center[0] = .25
	tr := st.Get(e, world.TransformComponentID).(*world.Transform)
	tr.Scale = mgl32.Vec3{-2, 3, 1}
	centroid := func() mgl32.Vec2 {
		box, role, s := Project(st, e)
		if role != Solid || s.Count != 3 {
			t.Fatal("missing triangle", role, s)
		}
		mid := mgl32.Vec2{(box.MinX + box.MaxX) / 2, (box.MinY + box.MaxY) / 2}
		mean := s.Vertices[0].Add(s.Vertices[1]).Add(s.Vertices[2]).Mul(1.0 / 3)
		return mid.Add(mean)
	}
	start := centroid()
	run(t, st, Route{{10, 0}})
	end := centroid()
	if tr.Rotation.V[2] == 0 || abs(start[0]-end[0]) > .0001 || start[1]-end[1] < .2 {
		t.Fatal("wrong rotation centre", start, end, tr)
	}
}
