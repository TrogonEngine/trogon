package map2d

import (
	"bytes"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestBodyPersistence(t *testing.T) {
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
	id, err := d.Spawn("crate", []world.SceneComponent{{Name: "world.transform"}, {Name: "physics.collider"}, {Name: "game.label", Raw: []byte(`{"type":"wood"}`)}})
	check(err)
	assert := func(want Body, present bool) {
		t.Helper()
		st, _ := world.StoreOf(d.World())
		e, ok := st.Lookup(id)
		if !ok || st.Has(e, BodyComponentID) != present || GetBody(st, e) != want {
			t.Fatalf("body %+v, want %+v", GetBody(st, e), want)
		}
		if raw, err := d.Opaque(id, "game.label"); err != nil || !bytes.Contains(raw, []byte("wood")) {
			t.Fatalf("lost unrelated data: %s, %v", raw, err)
		}
	}
	b := DefaultBody()
	check(SetBody(d, id, b))
	assert(b, false)
	b.Dynamic = true
	check(SetBody(d, id, b))
	assert(b, true)
	check(d.Undo())
	assert(DefaultBody(), false)
	check(d.Redo())
	changed := Body{Dynamic: true, Mass: 12, VelocityX: -2, VelocityY: 3, Friction: .2, Restitution: .6, FixedRotation: true, AngularVelocity: 1.5}
	check(SetBody(d, id, changed))
	check(d.Undo())
	assert(b, true)
	check(d.Redo())
	assert(changed, true)
	if err := SetOneWay(d, id, true); err == nil {
		t.Fatal("enabled one-way on a dynamic collider")
	}
	for _, invalid := range []Body{{Dynamic: true}, {Dynamic: true, Mass: -1}, {Dynamic: true, Mass: 1, Restitution: 1.5}, {Dynamic: true, Mass: 1, Friction: -1}, {Dynamic: true, Mass: 1, VelocityX: float32(math.Inf(1))}} {
		if err := SetBody(d, id, invalid); err == nil {
			t.Fatalf("saved invalid settings %+v", invalid)
		}
	}
	assert(changed, true)
	check(d.Save())
	check(d.Close())
	d, err = document.Open(a, root, "level.scene", false)
	check(err)
	defer d.Close()
	assert(changed, true)
	changed.Dynamic = false
	check(SetBody(d, id, changed))
	assert(changed, true)
	check(SetOneWay(d, id, true))
	if err := SetBody(d, id, b); err == nil {
		t.Fatal("one-way tile became dynamic")
	}
}

func fallingTile(t *testing.T, shape uint8) (world.Store, world.Entity, *Body) {
	t.Helper()
	st := build(t, player, floor, piece{at: mgl32.Vec2{2, 3}, half: mgl32.Vec2{.5, .5}, shape: shape})
	for _, b := range mustRead(t, st).Solids {
		if b.MinY <= 0 {
			continue
		}
		e, _ := st.Lookup(b.ID)
		v, err := st.Add(e, BodyComponentID)
		if err != nil {
			t.Fatal(err)
		}
		cfg := v.(*Body)
		if *cfg != DefaultBody() {
			t.Fatalf("default body %+v", cfg)
		}
		cfg.Dynamic = true
		return st, e, cfg
	}
	t.Fatal("no tile")
	return nil, world.Entity{}, nil
}

func TestBodyPlay(t *testing.T) {
	for _, shape := range []uint8{physics.ShapeBox, physics.ShapeSphere, physics.ShapeCapsule} {
		st, e, cfg := fallingTile(t, shape)
		cfg.FixedRotation = true
		tr := st.Get(e, world.TransformComponentID).(*world.Transform)
		tr.Position[2] = 7
		r := NewRun(Route{{120, 0}, {60, Right}})
		for tick := uint64(1); !r.Done(); tick++ {
			if err := r.Step(st, tick); err != nil {
				t.Fatal(err)
			}
			b, ok := r.Body(st.ID(e))
			if !ok || tr.Position != (mgl32.Vec3{b.Position[0], b.Position[1], 7}) {
				t.Fatal("incorrect written pose", b.Position, tr.Position)
			}
			switch tick {
			case 10:
				if abs(b.Velocity[1]+10*Gravity*TickSeconds) > 1e-4 || b.Position[1] >= 3 {
					t.Fatal("gravity", b)
				}
			case 120:
				bounds, _ := Bounds(st, e)
				if abs(bounds.MinY) > .01 || !b.Sleeping {
					t.Fatalf("shape %d did not settle: %+v sleeping=%v", shape, bounds, b.Sleeping)
				}
			case 180:
				if b.Position[0] <= 3.5 || r.Result().X <= 2 {
					t.Fatalf("shape %d not pushed: %v, player %v", shape, b.Position, r.Result())
				}
			}
		}
	}
}

func fixedBodyScene(st world.Store, e world.Entity) (*world.Scene, uuid.UUID) {
	sc := world.Capture(st, core.ScenePersist)
	// Give each role a fixed ID so independent processes can compare hashes.
	id := uuid.UUID{3}
	for i := range sc.Entities {
		item := &sc.Entities[i]
		entity, _ := st.Lookup(item.ID)
		switch {
		case item.ID == st.ID(e):
			item.ID = id
		case st.Has(entity, physics.CharacterBodyComponentID):
			item.ID = uuid.UUID{1}
		default:
			item.ID = uuid.UUID{2}
		}
	}
	sc.Sort()
	return sc, id
}

func TestBodyReplay(t *testing.T) {
	st, e, cfg := fallingTile(t, physics.ShapeSphere)
	cfg.VelocityX, cfg.AngularVelocity, cfg.Restitution = 1, 2, .8
	sc, id := fixedBodyScene(st, e)
	route := Route{{120, 0}}
	play := func(live bool, velocity float32) Result {
		copy := build(t)
		if _, err := world.Instantiate(copy, sc, core.ScenePersist); err != nil {
			t.Fatal(err)
		}
		tile, _ := copy.Lookup(id)
		copy.Get(tile, BodyComponentID).(*Body).VelocityX = velocity
		r := NewRun(route)
		var bounced bool
		for i := uint64(1); i <= route.Len(); i++ {
			var err error
			if live {
				err = r.StepInput(copy, i, route.At(i))
			} else {
				err = r.Step(copy, i)
			}
			if err != nil {
				t.Fatal(err)
			}
			b, _ := r.Body(id)
			if b.Velocity[1] > 1 {
				bounced = true
			}
		}
		if !bounced || copy.Get(tile, world.TransformComponentID).(*world.Transform).Rotation.V[2] == 0 {
			t.Fatal("ball never bounced or rotated")
		}
		return r.Result()
	}
	a, b, c := play(false, 1), play(true, 1), play(false, 2)
	// This rotating, bouncing ball must produce the same bits on every CPU.
	const want = "e578ee912f744046ee86001e9767c1d6fb8d118b930a2ea5fca0498c21ed4f04"
	if hex.EncodeToString(a.Hash[:]) != want {
		t.Fatalf("tick %d, state hash %x, want %s", a.Ticks, a.Hash, want)
	}
	if a.Hash != b.Hash || a.Hash == c.Hash || a.X != c.X || a.Y != c.Y {
		t.Fatal("body-only divergence missing or replay mismatch", a, b, c)
	}
	if tr := st.Get(e, world.TransformComponentID).(*world.Transform); tr.Position[1] != 3 || cfg.VelocityX != 1 {
		t.Fatal("changed authored scene")
	}
}

func TestBodyValidation(t *testing.T) {
	for _, kind := range []string{"trigger", "mesh", "character", "kinematic", "one-way", "parent", "mass"} {
		t.Run(kind, func(t *testing.T) {
			st, e, cfg := fallingTile(t, physics.ShapeBox)
			c := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
			switch kind {
			case "trigger":
				c.Trigger = true
			case "mesh":
				c.Shape = physics.ShapeMesh
			case "character":
				if _, err := st.Add(e, physics.CharacterBodyComponentID); err != nil {
					t.Fatal(err)
				}
			case "kinematic":
				c.Motion = physics.MotionKinematic
			case "one-way":
				p, _ := st.Add(e, PlatformComponentID)
				p.(*Platform).OneWay = true
			case "parent":
				p, _ := st.Add(e, world.ParentComponentID)
				p.(*world.Parent).Entity = uuid.NewV4()
			case "mass":
				cfg.Mass = 0
			}
			r := NewRun(DefaultRoute)
			if err := r.Step(st, 1); err == nil || !strings.Contains(err.Error(), st.ID(e).String()) || r.Result().Ticks != 0 {
				t.Fatal("bad body", err)
			}
		})
	}
}

func TestBodyLayersAndOneWay(t *testing.T) {
	st, e, _ := fallingTile(t, physics.ShapeBox)
	p, _ := st.Lookup(mustRead(t, st).Player)
	st.Get(p, physics.CharacterBodyComponentID).(*physics.CharacterBody).Mask = 1
	col := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
	col.Layer, col.Mask = 2, 4
	// This ledge is invisible to the player but catches the body.
	ledge, err := st.Spawn(uuid.NewV4())
	if err != nil {
		t.Fatal(err)
	}
	v, _ := st.Add(ledge, world.TransformComponentID)
	v.(*world.Transform).Position = mgl32.Vec3{2, 1, 0}
	v, _ = st.Add(ledge, physics.ColliderComponentID)
	v.(*physics.Collider).Layer = 4
	v, _ = st.Add(ledge, PlatformComponentID)
	v.(*Platform).OneWay = true
	if m := mustRead(t, st); len(m.Solids) != 1 || len(m.Bodies) != 1 {
		t.Fatal("masked solids", m)
	}
	result := run(t, st, Route{{120, Drop}})
	b, _ := Bounds(st, e)
	if abs(b.MinY-1.5) > .01 || abs(result.Y-.005) > .001 {
		t.Fatal("layer masks or one-way platform ignored", b, result)
	}
}

func TestBodyFallBoundary(t *testing.T) {
	st, e, _ := fallingTile(t, physics.ShapeBox)
	for _, b := range mustRead(t, st).Solids {
		if b.ID != st.ID(e) {
			ground, _ := st.Lookup(b.ID)
			if err := st.Remove(ground, physics.ColliderComponentID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := run(t, st, Route{{600, 0}}); !got.Fell || got.Ticks >= 60 {
		t.Fatal("falling box lowered the fall boundary", got)
	}
}

func TestBodyLiveEdits(t *testing.T) {
	st, e, cfg := fallingTile(t, physics.ShapeSphere)
	id := st.ID(e)
	cfg.AngularVelocity = 2
	tr := st.Get(e, world.TransformComponentID).(*world.Transform)
	col := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
	col.Center[0] = .25
	tr.Scale = mgl32.Vec3{2, 1, 1}
	r := NewRun(Route{{200, 0}})
	tick := uint64(0)
	step := func() {
		t.Helper()
		tick++
		if err := r.Step(st, tick); err != nil {
			t.Fatal(err)
		}
	}
	for range 10 {
		step()
	}
	// Off-centre rotation preserves the horizontal centre of mass.
	box, _ := Bounds(st, e)
	if abs((box.MinX+box.MaxX)/2-2.5) > .0001 || tr.Position[0] == 2 {
		t.Fatal("wrong pivot", tr, box)
	}
	cfg.FixedRotation = true
	tr.Position[0] = 5
	cfg.VelocityX = 3
	step()
	if b, _ := r.Body(id); b.AngularVelocity != 0 || abs(b.Position[0]-5.05) > .001 {
		t.Fatal("teleport and velocity edit", b.Position)
	}
	cfg.Dynamic = false
	stationary := *tr
	step()
	if _, ok := r.Body(id); ok || *tr != stationary {
		t.Fatal("dynamic body still moving")
	}
	cfg.Dynamic = true
	step()
	if _, ok := r.Body(id); !ok || *tr == stationary {
		t.Fatal("body was not re-enabled")
	}
	if err := st.Remove(e, BodyComponentID); err != nil {
		t.Fatal(err)
	}
	step()
	if _, ok := r.Body(id); ok {
		t.Fatal("removed body still in space")
	}
}

func TestBodyAllocs(t *testing.T) {
	st, _, _ := fallingTile(t, physics.ShapeBox)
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

func TestBodyPushLimit(t *testing.T) {
	st, e, cfg := fallingTile(t, physics.ShapeBox)
	// At rest 100 kg with friction .5 needs 1000 N to slide.
	cfg.Mass, cfg.FixedRotation = 100, true
	result := run(t, st, Route{{120, 0}, {60, Right}})
	b, _ := Bounds(st, e)
	if abs(b.MinX-1.5) > .02 || abs(result.X-1.195) > .02 {
		t.Fatal("push exceeded the force limit", b, result)
	}
}
