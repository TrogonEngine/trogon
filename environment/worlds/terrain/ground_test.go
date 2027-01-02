package terrain

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// The grounds are the patches around every focus, there before the first
// step, at the heights that Map tells, and nothing else of the terrain's.
func TestGroundsFollowFoci(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{physics: true})
	g.terrain(terrainID, small())
	g.focus(focusID, 3, 5)
	foreign := uuid.UUID{0xff}
	g.space.grounds[foreign] = physics.Ground{Origin: mgl32.Vec3{0, 0, 0}, Spacing: 1, Width: 2, Depth: 2, Heights: make([]float32, 4), Layer: 1}
	g.tick()
	if g.space.stepped != 10 {
		t.Fatalf("the first step saw %d grounds, want 9 and the foreign one", g.space.stepped)
	}
	if got, want := g.cellsOf(16), square(0, 0, 1); !slices.Equal(got, want) {
		t.Fatalf("grounds %v, want %v", got, want)
	}
	for id, gr := range g.space.grounds {
		if id == foreign {
			continue
		}
		if gr.Width != 17 || gr.Depth != 17 || gr.Spacing != 1 || gr.Layer != 1 {
			t.Fatalf("ground %+v", gr)
		}
		for i, h := range gr.Heights {
			x, z := gr.Origin[0]+float32(i%17), gr.Origin[2]+float32(i/17)
			if want, ok := g.mapOf().Height(x, z); !ok || h != want {
				t.Fatalf("ground at %v,%v is %v high, the map says %v", x, z, h, want)
			}
		}
	}

	// A second focus, and one that is off, or nowhere.
	set := g.space.set
	g.focus(uuid.UUID{1}, -1, 100)
	g.focus(uuid.UUID{2}, 1000, 1000)
	e, _ := g.store.Lookup(uuid.UUID{2})
	g.store.Get(e, FocusComponentID).(*Focus).Active = false
	g.focus(uuid.UUID{3}, float32(math.NaN()), 0)
	g.focus(uuid.UUID{4}, 1e30, 0)
	g.walk(focusID, 17, 5)
	g.tick()
	want := sortCells(append(square(1, 0, 1), square(-1, 6, 1)...))
	if got := g.cellsOf(16); !slices.Equal(got, want) {
		t.Fatalf("grounds %v, want %v", got, want)
	}
	if n := g.space.set - set; n != 3+9 {
		t.Errorf("set %d grounds, want only the 12 new ones", n)
	}

	// Without foci, or a distance, or the terrain, there is no ground.
	for _, id := range []uuid.UUID{focusID, {1}, {2}, {3}, {4}} {
		g.destroy(id)
	}
	g.tick()
	if len(g.space.grounds) != 1 {
		t.Errorf("%d grounds without a focus", len(g.space.grounds))
	}
	g.focus(focusID, 0, 0)
	g.edit().PhysicsDistance = 0
	g.tick()
	if len(g.space.grounds) != 1 {
		t.Errorf("%d grounds at no distance", len(g.space.grounds))
	}
	g.edit().PhysicsDistance = 1
	g.tick()
	if len(g.space.grounds) != 10 {
		t.Errorf("%d grounds at 1 m", len(g.space.grounds))
	}
	g.destroy(terrainID)
	g.tick()
	if _, ok := g.space.grounds[foreign]; !ok || len(g.space.grounds) != 1 {
		t.Errorf("%d grounds without a terrain", len(g.space.grounds))
	}
}

// Changing what the ground is, or its layer, replaces all of it.
func TestGroundsFollowSettings(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{physics: true})
	g.terrain(terrainID, small())
	g.focus(focusID, 0, 0)
	g.tick()
	for name, change := range map[string]func(*Terrain){
		"seed":  func(c *Terrain) { c.Seed++ },
		"layer": func(c *Terrain) { c.Layer = 4 },
		"size":  func(c *Terrain) { c.PatchSize = 8 },
		"path":  func(c *Terrain) { c.PathHeight = 120 },
		"roads": func(c *Terrain) { c.Roads = true },
	} {
		had := g.space.GroundIDs(nil)
		change(g.edit())
		g.tick()
		layer := g.edit().Layer
		for id, gr := range g.space.grounds {
			if slices.Contains(had, id) || gr.Layer != layer {
				t.Errorf("%s: ground %v on layer %d is from before", name, id, gr.Layer)
			}
		}
		if len(g.space.grounds) == 0 {
			t.Errorf("%s: no ground", name)
		}
	}
	// The distance changes which, not what.
	set := g.space.set
	g.edit().PhysicsDistance = 17
	g.tick()
	if g.space.set == set || len(g.space.grounds) != 49 {
		t.Errorf("%d grounds at 17 m with 8 m patches, %d set", len(g.space.grounds), g.space.set-set)
	}
}

// The same world gives the same grounds and props, bit for bit, whatever
// the workers and the order the foci were spawned in.
func TestGroundsAreDeterministic(t *testing.T) {
	run := func(workers int, order []int) (out []uint64) {
		cfg := DefaultConfig()
		cfg.Workers, cfg.Props = workers, tree()
		g := newRig(t, cfg, parts{physics: true})
		c := small()
		c.Roads = true
		g.terrain(terrainID, c)
		for _, i := range order {
			g.focus(uuid.UUID{byte(i + 1)}, float32(i*13-20), float32(i*i*7-30))
		}
		for tick := range 30 {
			for i := range order {
				g.walk(uuid.UUID{byte(i + 1)}, float32(i*13-20)+float32(tick)*1.7, float32(i*i*7-30)-float32(tick*i))
			}
			g.tick()
			out = append(out, g.w.StateHash())
		}
		return out
	}
	want := run(1, []int{0, 1, 2, 3})
	for workers, order := range map[int][]int{3: {3, 2, 1, 0}, 8: {2, 0, 3, 1}} {
		if got := run(workers, order); !slices.Equal(got, want) {
			t.Errorf("%d workers, order %v: another world", workers, order)
		}
	}
}

// A restored checkpoint goes on as it did, without setting a ground that is
// there; and so does a plugin that never saw the world.
func TestGroundsAfterRestore(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Props = tree()
	g := newRig(t, cfg, parts{physics: true})
	c := small()
	c.Roads = true
	g.terrain(terrainID, c)
	g.focus(focusID, 0, 0)
	g.tick()
	saved, err := g.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	snapshot := world.AppendWorld(nil, g.store, core.SnapshotPersist)
	grounds := g.space.GroundIDs(nil)
	heights := map[uuid.UUID]physics.Ground{}
	for _, id := range grounds {
		heights[id], _ = g.space.Ground(id)
	}
	play := func(g *rig) (out []string) {
		for i := range 8 {
			g.walk(focusID, float32(i*6), float32(-i*5))
			g.tick()
			h := core.NewStateHasher(0)
			g.space.hash(&h)
			world.HashStore(g.store, &h)
			out = append(out, fmt.Sprintf("%x/%d", h.Sum64(), len(g.space.grounds)))
		}
		return out
	}
	want := play(g)
	if err := g.w.RestoreResources(saved); err != nil {
		t.Fatal(err)
	}
	set, removed := g.space.set, g.space.removed
	g.tick()
	if g.space.set != set || g.space.removed != removed || !slices.Equal(g.space.GroundIDs(nil), grounds) {
		t.Errorf("the tick after a restore set %d and removed %d grounds", g.space.set-set, g.space.removed-removed)
	}
	if got := play(g); !slices.Equal(got, want) {
		t.Errorf("after a restore\n%v\nwant\n%v", got, want)
	}

	fresh := newRig(t, cfg, parts{physics: true})
	if err := world.LoadWorld(fresh.store, snapshot, core.SnapshotPersist); err != nil {
		t.Fatal(err)
	}
	for id, gr := range heights {
		fresh.space.grounds[id] = gr
	}
	fresh.tick()
	if fresh.space.set != 0 || fresh.space.removed != 0 {
		t.Errorf("a new plugin set %d and removed %d grounds", fresh.space.set, fresh.space.removed)
	}
	if got := play(fresh); !slices.Equal(got, want) {
		t.Errorf("with a new plugin\n%v\nwant\n%v", got, want)
	}
}

func TestIdleTickAllocates(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Props = tree()
	g := newRig(t, cfg, parts{physics: true})
	c := small()
	c.Roads = true
	g.terrain(terrainID, c)
	g.focus(focusID, 0, 0)
	g.focus(uuid.UUID{7}, 40, 0)
	x := float32(0)
	step := func() {
		x += 0.01 // within one patch
		g.walk(focusID, x, 1)
		g.tick()
	}
	for range 5 {
		step()
	}
	if n := testing.AllocsPerRun(50, step); n != 0 {
		t.Errorf("a tick in the same patch allocates %v times", n)
	}
}

func TestWithoutPhysicsOrRenderer(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Props = tree()
	g := newRig(t, cfg, parts{})
	g.terrain(terrainID, DefaultTerrain())
	g.focus(focusID, 0, 0)
	g.tick()
	if names := g.app.SystemOrder(core.PostUpdate); slices.Contains(names, SystemDraw) {
		t.Errorf("systems without a renderer: %v", names)
	}
	// No plugin registered gfx.mesh_instance or physics.collider here.
	if n := g.store.Len(); n < 100 {
		t.Errorf("%d entities; want the props", n)
	}
	if g.log.Len() != 0 {
		t.Errorf("logged %s", g.log)
	}
}

func TestRefusedTerrain(t *testing.T) {
	nan := float32(math.NaN())
	for name, c := range map[string]struct {
		change func(*Terrain)
		why    string
	}{
		"size":       {func(c *Terrain) { c.PatchSize = 12 }, "power of two"},
		"big":        {func(c *Terrain) { c.PatchSize = 256 }, "power of two"},
		"view":       {func(c *Terrain) { c.ViewDistance = 16*32 + 1 }, "view distance"},
		"view nan":   {func(c *Terrain) { c.ViewDistance = nan }, "view distance"},
		"physics":    {func(c *Terrain) { c.PhysicsDistance = -2 }, "physics distance"},
		"physics in": {func(c *Terrain) { c.PhysicsDistance = float32(math.Inf(1)) }, "physics distance"},
		"layer":      {func(c *Terrain) { c.Layer = 0 }, "layer"},
		"path":       {func(c *Terrain) { c.PathHeight = 0 }, "path height"},
		"landmarks":  {func(c *Terrain) { c.Roads, c.Landmarks = true, 0 }, "landmark"},
		"crowded":    {func(c *Terrain) { c.Roads, c.Landmarks = true, 5000 }, "landmark sites"},
		"spacing":    {func(c *Terrain) { c.Roads, c.PropSpacing = true, -1 }, "prop spacing"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newRig(t, DefaultConfig(), parts{physics: true, render: true})
			bad := small()
			c.change(&bad)
			g.terrain(terrainID, bad)
			g.focus(focusID, 0, 0)
			for range 3 {
				g.tick()
			}
			err := g.mapOf().Err()
			if err == nil || !strings.Contains(err.Error(), c.why) || !strings.Contains(err.Error(), fmt.Sprint(terrainID)) {
				t.Errorf("error %v; want the entity and %q", err, c.why)
			}
			if n := strings.Count(g.log.String(), "\n"); n != 1 {
				t.Errorf("logged %d lines:\n%s", n, g.log)
			}
			if _, ok := g.mapOf().Height(0, 0); ok || len(g.space.grounds) != 0 || g.r.live() != 0 {
				t.Error("there is ground of a refused terrain")
			}
			*g.edit() = small()
			g.tick()
			if len(g.space.grounds) != 9 || g.mapOf().Err() != nil {
				t.Errorf("put right: %d grounds, error %v", len(g.space.grounds), g.mapOf().Err())
			}
		})
	}
}

// Of two terrains the lower ID counts, whichever came first, and the other
// is named.
func TestTwoTerrains(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{physics: true})
	low, high := uuid.UUID{1}, uuid.UUID{2}
	a, b := small(), small()
	b.Layer = 2
	g.terrain(high, b)
	g.terrain(low, a)
	g.focus(focusID, 0, 0)
	g.tick()
	for _, gr := range g.space.grounds {
		if gr.Layer != 1 {
			t.Fatalf("ground of the other terrain")
		}
	}
	if err := g.mapOf().Err(); err == nil || !strings.Contains(err.Error(), fmt.Sprint("entity ", high)) {
		t.Errorf("error %v does not name the second terrain", err)
	}
	g.destroy(low)
	g.tick()
	for _, gr := range g.space.grounds {
		if gr.Layer != 2 {
			t.Fatalf("ground of the terrain that is gone")
		}
	}
	if err := g.mapOf().Err(); err != nil || len(g.space.grounds) != 9 {
		t.Errorf("alone: %d grounds, error %v", len(g.space.grounds), err)
	}
}

func TestGroundRefused(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{physics: true})
	g.terrain(terrainID, small())
	g.focus(focusID, 0, 0)
	g.space.refuse = errors.New("no room")
	g.tick()
	g.tick()
	if n := strings.Count(g.log.String(), "no room"); n != 1 {
		t.Errorf("logged %d times:\n%s", n, g.log)
	}
	g.space.refuse = nil
	g.tick()
	if len(g.space.grounds) != 9 {
		t.Errorf("%d grounds once there is room", len(g.space.grounds))
	}
}

func tree() map[string]Prop {
	c := physics.DefaultCollider()
	c.Shape, c.Center = physics.ShapeCapsule, mgl32.Vec3{0, 1, 0}
	return map[string]Prop{"tree": {Mesh: uuid.UUID{0xaa}, Material: uuid.UUID{0xbb}, Collider: &c}}
}

// props lists the stable IDs of the entities that draw a mesh.
func (g *rig) props() (out []uuid.UUID) {
	g.store.Each([]core.ComponentID{gfx.MeshInstanceComponentID}, func(e world.Entity) bool {
		out = append(out, g.store.ID(e))
		return true
	})
	slices.SortFunc(out, compareIDs)
	return out
}

func TestProps(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Props = tree()
	withRoads := small()
	withRoads.Roads = true
	start := func() *rig {
		g := newRig(t, cfg, parts{physics: true, render: true})
		g.terrain(terrainID, withRoads)
		return g
	}
	g := start()
	g.tick()
	ids := g.props()
	net, _ := g.mapOf().Network()
	if len(ids) == 0 || len(ids) != len(net.Props) {
		t.Fatalf("%d props, the network has %d", len(ids), len(net.Props))
	}
	for _, id := range ids {
		e, _ := g.store.Lookup(id)
		tr := g.store.Get(e, world.TransformComponentID).(*world.Transform)
		p := tr.Position
		if h, _ := g.mapOf().Height(p[0], p[2]); h != p[1] || tr.Scale != (mgl32.Vec3{1, 1, 1}) || math.Abs(float64(tr.Rotation.Len()-1)) > 1e-6 {
			t.Fatalf("prop %v stands at %+v, the ground is %v high", id, tr, h)
		}
		if b, _ := g.mapOf().Biome(p[0], p[2]); b != worlds.Forest {
			t.Fatalf("a tree on %v", b)
		}
		mi := g.store.Get(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
		c := g.store.Get(e, physics.ColliderComponentID).(*physics.Collider)
		if mi.Mesh != (uuid.UUID{0xaa}) || mi.Material != (uuid.UUID{0xbb}) || *c != *cfg.Props["tree"].Collider {
			t.Fatalf("prop %v is made of %+v %+v", id, mi, c)
		}
	}
	if other := start(); func() bool { other.tick(); return !slices.Equal(other.props(), ids) }() {
		t.Error("another run gives other props")
	}

	// What gameplay destroys stays gone, through a snapshot too.
	g.destroy(ids[0])
	g.tick()
	g.tick()
	if got := g.props(); !slices.Equal(got, ids[1:]) {
		t.Errorf("%d props after one was destroyed", len(got))
	}
	for _, mask := range []core.ClassMask{core.SnapshotPersist, core.BakedPersist} {
		data := world.AppendWorld(nil, g.store, mask)
		loaded := newRig(t, cfg, parts{physics: true, render: true})
		if err := world.LoadWorld(loaded.store, data, mask); err != nil {
			t.Fatal(err)
		}
		loaded.tick()
		want := ids[1:]
		if mask == core.BakedPersist {
			want = ids // the mark is not stored: the missing one comes back, none twice
		}
		if got := loaded.props(); !slices.Equal(got, want) {
			t.Errorf("mask %v: %d props after a load, want %d", mask, len(got), len(want))
		}
	}

	// Another seed, no roads, a refused terrain, none.
	g.edit().Seed = 7
	g.tick()
	net, _ = g.mapOf().Network()
	now := g.props()
	if len(now) != len(net.Props) || slices.ContainsFunc(now, func(id uuid.UUID) bool { return slices.Contains(ids, id) }) {
		t.Errorf("%d props of the new seed, want %d and none of the old", len(now), len(net.Props))
	}
	for _, change := range []func(){
		func() { g.edit().Roads = false },
		func() { g.edit().PatchSize = 5 },
		func() { g.destroy(terrainID) },
	} {
		if len(g.props()) == 0 {
			t.Fatal("no props to take away")
		}
		change()
		g.tick()
		if n := len(g.props()); n != 0 {
			t.Errorf("%d props left", n)
		}
		if e, ok := g.store.Lookup(terrainID); ok {
			*g.store.Get(e, TerrainComponentID).(*Terrain) = withRoads
			g.tick()
		}
	}
	g.terrain(terrainID, withRoads)
	g.tick()
	if got := g.props(); !slices.Equal(got, ids) {
		t.Errorf("%d props of the first terrain again, want %d", len(got), len(ids))
	}
	// Replace the terrain between ticks, with no intervening empty tick.
	g.destroy(terrainID)
	roadless := withRoads
	roadless.Roads = false
	g.terrain(uuid.UUID{0x40, 2}, roadless)
	g.tick()
	if n := len(g.props()); n != 0 {
		t.Fatalf("new roadless terrain retained %d old props", n)
	}
}

func TestMapAnswers(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{})
	m := g.mapOf()
	if _, ok := m.Height(0, 0); ok {
		t.Error("a height without a terrain")
	}
	if _, ok := m.Biome(0, 0); ok {
		t.Error("a biome without a terrain")
	}
	if _, ok := m.Network(); ok || m.Err() != nil {
		t.Errorf("a network without a terrain, or the error %v", m.Err())
	}
	g.terrain(terrainID, DefaultTerrain()) // asked before any tick
	net, ok := m.Network()
	if !ok || m.Err() != nil {
		t.Fatalf("no network: %v", m.Err())
	}
	for _, l := range net.Landmarks {
		h, ok := m.Height(float32(l.Cell.X), float32(l.Cell.Z))
		b, _ := m.Biome(float32(l.Cell.X)+0.4, float32(l.Cell.Z)-0.4)
		if !ok || h != float32(float64(l.HeightCM)/100) || b != worlds.Path {
			t.Errorf("landmark %s at %v: %v m, %v; want %d cm of path", l.Name, l.Cell, h, b, l.HeightCM)
		}
	}
	for _, p := range [][2]float32{{float32(math.NaN()), 0}, {0, 1e9}, {float32(math.Inf(-1)), 0}} {
		if _, ok := m.Height(p[0], p[1]); ok {
			t.Errorf("a height at %v", p)
		}
		if _, ok := m.Biome(p[0], p[1]); ok {
			t.Errorf("a biome at %v", p)
		}
	}
	g.edit().Roads = false
	if _, ok := m.Network(); ok {
		t.Error("a network without roads")
	}
}

// Height lies on the triangles of the full-detail mesh.
func FuzzHeight(f *testing.F) {
	g, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		f.Fatal(err)
	}
	r := newRig(f, DefaultConfig(), parts{})
	r.terrain(terrainID, small())
	f.Add(float32(0.25), float32(0.75))
	f.Add(float32(-33.5), float32(12.5))
	f.Add(float32(7), float32(-0.001))
	f.Fuzz(func(t *testing.T, x, z float32) {
		h, ok := r.mapOf().Height(x, z)
		if !(max(x, -x) < 1<<14 && max(z, -z) < 1<<14) {
			return
		}
		w, err := g.Window(42, 16)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		c := procedural.Cell{X: int32(math.Floor(float64(x) / 16)), Z: int32(math.Floor(float64(z) / 16))}
		if _, err := w.Move(t.Context(), []procedural.Cell{c}, 1); err != nil {
			t.Fatal(err)
		}
		m, err := w.Mesh(c, 0, worlds.Seams{})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(m.Indices); i += 3 {
			a, b, d := m.Vertices[m.Indices[i]].Position, m.Vertices[m.Indices[i+1]].Position, m.Vertices[m.Indices[i+2]].Position
			if y, in := onTriangle(a, b, d, float64(x), float64(z)); in {
				if math.Abs(y-float64(h)) > 1e-4 {
					t.Fatalf("%v high at %v,%v, the mesh %v", h, x, z, y)
				}
				return
			}
		}
		t.Fatalf("no triangle under %v,%v", x, z)
	})
}

// onTriangle returns the height of the triangle a, b, c at x, z.
func onTriangle(a, b, c [3]float32, x, z float64) (float64, bool) {
	ax, az, bx, bz, cx, cz := float64(a[0]), float64(a[2]), float64(b[0]), float64(b[2]), float64(c[0]), float64(c[2])
	area := (bx-ax)*(cz-az) - (cx-ax)*(bz-az)
	v := ((x-ax)*(cz-az) - (cx-ax)*(z-az)) / area
	w := ((bx-ax)*(z-az) - (x-ax)*(bz-az)) / area
	const eps = 1e-9
	return float64(a[1])*(1-v-w) + float64(b[1])*v + float64(c[1])*w, v >= -eps && w >= -eps && v+w <= 1+eps
}

func TestGroundLoaded(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{physics: true})
	g.terrain(terrainID, small())
	g.focus(focusID, 3, 5)
	m := g.mapOf()
	c := procedural.Cell{}
	check := func(want bool) {
		t.Helper()
		if got := m.GroundLoaded(c); got != want {
			t.Fatalf("ground loaded %t, want %t", got, want)
		}
	}
	check(false)
	g.tick()
	check(true)
	for id, gr := range g.space.grounds {
		if gr.Origin == (mgl32.Vec3{}) {
			g.space.RemoveGround(id)
			break
		}
	}
	check(false)
	g.tick()
	check(true)
	g.edit().Layer = 4
	check(false)
	g.tick()
	check(true)
	g.edit().Seed++
	check(false)
	g.tick()
	check(true)
	g.edit().PhysicsDistance = 0
	check(false)
	g.tick()
	check(false)
	g.destroy(terrainID)
	check(false)
}
