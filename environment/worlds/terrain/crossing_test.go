package terrain

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

func crossing(alongX bool) worlds.Crossing {
	floor := procedural.Region{MinX: -3, MaxX: 3, MinZ: -8, MaxZ: 10}
	if alongX {
		floor.MinX, floor.MinZ, floor.MaxX, floor.MaxZ = floor.MinZ, floor.MinX, floor.MaxZ, floor.MaxX
	}
	return worlds.Crossing{Floor: floor, AlongX: alongX, FloorCM: 100, TopCM: 400, ThicknessCM: 50, ApproachM: 4,
		Covers: []worlds.Cover{{Start: -2, End: 2}, {Start: 5, End: 7}}}
}

// Test both orientations, with the cave roof straddling four patches.
// Every crossing of a bank and patch edge is by the real controller.
func TestStreamedCrossings(t *testing.T) {
	for _, alongX := range []bool{false, true} {
		point := func(x, y, z float32) mgl32.Vec3 {
			if alongX {
				return mgl32.Vec3{z, y, x}
			}
			return mgl32.Vec3{x, y, z}
		}
		for _, route := range []struct {
			name     string
			start, v mgl32.Vec3
		}{
			{"roof", point(-6, 4, .5), point(3, 0, 0)},
			{"bridge", point(-6, 4, 6), point(3, 0, 0)},
			{"interior", point(.5, 1, -5), point(0, 0, 3)},
		} {
			t.Run(fmt.Sprintf("%s/X=%v", route.name, alongX), func(t *testing.T) {
				cfg := DefaultConfig()
				cfg.Crossings = []worlds.Crossing{crossing(alongX)}
				cfg.Workers = 2
				app := core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin(), NewPlugin(cfg))
				cfg.Crossings[0].Covers[0].End = 0 // the plugin owns a deep copy
				cfg.Crossings[0].FloorCM = 800
				must := func(err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
				}
				must(app.Start())
				t.Cleanup(func() { must(app.Shutdown()) })
				app.Clock().SetPaused(true)
				w, err := app.CreateWorld(core.WorldConfig{Name: "crossing", Mode: core.WorldPlay})
				must(err)
				s, _ := world.StoreOf(w)
				sp, _ := physics.SpaceOf(w)
				m, _ := Of(w)
				g := rig{t: t, app: app, w: w, store: s}
				land := small()
				land.PatchSize, land.PhysicsDistance, land.ViewDistance = 8, 8, 0
				g.terrain(terrainID, land)
				g.focus(focusID, 0, 0)
				g.add(focusID, physics.CharacterBodyComponentID)
				entity := func() world.Entity {
					e, ok := s.Lookup(focusID)
					if !ok {
						t.Fatal("lost character")
					}
					return e
				}
				transform := func() *world.Transform { return s.Get(entity(), world.TransformComponentID).(*world.Transform) }
				body := func() *physics.CharacterBody {
					return s.Get(entity(), physics.CharacterBodyComponentID).(*physics.CharacterBody)
				}
				focus := func() *Focus { return s.Get(entity(), FocusComponentID).(*Focus) }
				transform().Position = route.start
				body().Layer = 2
				var offset float64
				check := func() {
					t.Helper()
					p := transform().Position
					offset = max(offset, math.Abs(float64(p[1]-route.start[1])))
					if offset > .02 || !body().OnFloor {
						t.Fatalf("tick %d: position %v on floor %v, offset %v", app.Clock().Tick(), p, body().OnFloor, offset)
					}
					origin := p.Add(mgl32.Vec3{0, .25, 0})
					support, ok := m.SurfaceBelow(origin, 1)
					actual, hit := sp.RayCast(origin, mgl32.Vec3{0, -1, 0}, 1, land.Layer)
					if !ok || !hit || support != actual || math.Abs(float64(support.Point[1]-route.start[1])) > .002 {
						t.Fatalf("wrong support at %v: map %+v space %+v", p, support, actual)
					}
				}
				advance := func(v mgl32.Vec3, n int) {
					for range n {
						b := body()
						b.Velocity = mgl32.Vec3{v[0], b.Velocity[1] - 9.81/60, v[2]}
						g.tick()
						check()
					}
				}
				advance(route.v, 120)
				before := transform().Position
				if before.Sub(route.start.Add(route.v.Mul(2))).Len() > .02 {
					t.Fatal("did not reach centre", before)
				}
				// Both covers share a patch with the lower passage. Up and down
				// queries must distinguish the floor, roof and bridge by ID.
				var ids []uuid.UUID
				for _, z := range []float32{.5, 6} {
					below := point(.5, 2, z)
					a, ok := m.SurfaceBelow(below, 5)
					b, up := sp.RayCast(below, mgl32.Vec3{0, 1, 0}, 5, land.Layer)
					c, down := m.SurfaceBelow(point(.5, 5, z), 5)
					if !ok || !up || !down || a.Point[1] != 1 || b.Point[1] != 3.5 || c.Point[1] != 4 || a.Entity == c.Entity || b.Entity != c.Entity || slices.Contains(ids, c.Entity) {
						t.Fatal(a, b, c)
					}
					ids = append(ids, c.Entity)
				}
				if h, ok := m.Height(.5, .5); !ok || h != 1 {
					t.Fatal("missing passage", h)
				}
				if _, ok := m.SurfaceBelow(point(.5, 3, .5), .5); ok {
					t.Fatal("short cast hit ground")
				}
				at := app.Clock().Tick()
				saved, err := w.CheckpointResources()
				must(err)
				unload := func() {
					focus().Active = false
					body().Velocity = mgl32.Vec3{}
					g.tick()
					if _, ok := m.SurfaceBelow(point(.5, 5, .5), 8); ok || len(sp.GroundIDs(nil)) != 0 {
						t.Fatal("stale terrain")
					}
					if _, ok := sp.RayCast(point(.5, 5, .5), mgl32.Vec3{0, -1, 0}, 8, land.Layer); ok {
						t.Fatal("stale roof")
					}
				}
				travel := func() uint64 {
					unload()
					focus().Active = true
					advance(mgl32.Vec3{}, 1)
					if p := transform().Position; p.Sub(before).Len() > .01 {
						t.Fatal("moved on reload", before, p)
					}
					for i, z := range []float32{.5, 6} {
						hit, ok := m.SurfaceBelow(point(.5, 5, z), 5)
						if !ok || hit.Entity != ids[i] {
							t.Fatal("reloaded a different deck", hit)
						}
					}
					advance(route.v, 120)
					if p := transform().Position; p.Sub(route.start.Add(route.v.Mul(4))).Len() > .02 {
						t.Fatal("outbound", p)
					}
					advance(route.v.Mul(-1), 240)
					if p := transform().Position; p.Sub(route.start).Len() > .02 {
						t.Fatal("return", p)
					}
					return w.StateHash()
				}
				want := travel()
				unload()
				must(w.RestoreResources(saved))
				app.Clock().Restore(at)
				check() // before terrain gets a chance to reinstall anything
				if got := travel(); got != want {
					t.Fatalf("after restore %x, want %x", got, want)
				}
				t.Logf("reload at %v, return %v hash %016x max feet offset %.6f m", before, transform().Position, want, offset)
			})
		}
	}
}

// The drawer must retain both faces of a crossing when the camera is
// far enough for the surrounding terrain to switch to coarser meshes.
func TestDrawnCrossings(t *testing.T) {
	cfg := DefaultConfig()
	cfg.DetailDistance, cfg.Uploads = 4, 2
	cfg.Crossings = []worlds.Crossing{crossing(false)}
	g := newRig(t, cfg, parts{render: true, physics: true})
	g.terrain(terrainID, small())
	g.focus(focusID, 1, 1)
	g.scene.eye = mgl32.Vec3{55, 7, 14}
	g.tick()
	g.settle()
	tiles, _ := g.drawn(16)
	pieces := 0
	for _, gr := range g.space.grounds {
		if len(gr.Decks) == 0 {
			continue
		}
		c := procedural.Cell{X: int32(gr.Origin[0]) / 16, Z: int32(gr.Origin[2]) / 16}
		in, ok := tiles[c]
		if !ok {
			t.Fatalf("missing deck patch %v", c)
		}
		mesh := g.r.meshes[in.Mesh]
		const stride = gfx.MeshFullVertexFloats
		if len(mesh.Vertices) != (17*17+24*len(gr.Decks))*stride {
			t.Fatalf("missing full detail at %v", c)
		}
		vertex := func(i int) mgl32.Vec3 {
			v := mesh.Vertices[i*stride:]
			return mgl32.Vec3{v[0] + gr.Origin[0], v[1], v[2] + gr.Origin[2]}
		}
		for i := 0; i < 17*17; i++ {
			p := vertex(i)
			if y, ok := g.mapOf().Height(p[0], p[2]); !ok || p[1] != y {
				t.Fatalf("drawn floor %v, map %v", p, y)
			}
		}
		for i, d := range gr.Decks {
			pieces++
			start := len(mesh.Indices) - (len(gr.Decks)-i)*36
			for k := start; k < start+36; k += 3 {
				a, b, c := int(mesh.Indices[k]), int(mesh.Indices[k+1]), int(mesh.Indices[k+2])
				v := mesh.Vertices[a*stride:]
				normal := mgl32.Vec3{v[3], v[4], v[5]}
				if vertex(b).Sub(vertex(a)).Cross(vertex(c).Sub(vertex(a))).Dot(normal) <= 0 {
					t.Fatal("inward winding")
				}
				for _, index := range []int{a, b, c} {
					delta := vertex(index).Sub(d.Center)
					for axis, h := range d.HalfExtents {
						if math.Abs(float64(delta[axis])) != float64(h) {
							t.Fatal("vertex off collider", delta, d)
						}
					}
				}
			}
		}
	}
	if pieces != 6 {
		t.Fatal("expected four roof and two bridge pieces", pieces)
	}
	t.Logf("matched %d clipped solids, tops, sides and undersides", pieces)
}

func TestCrossingValidation(t *testing.T) {
	good := crossing(false)
	for _, mutate := range []func(*worlds.Crossing){
		func(c *worlds.Crossing) { c.BankM = -1 },
		func(c *worlds.Crossing) { c.ApproachM = -1 },
		func(c *worlds.Crossing) { c.ThicknessCM = 301 },
		func(c *worlds.Crossing) { c.Floor.MinX = 12 },
		func(c *worlds.Crossing) { c.Floor.MaxZ = math.MaxInt32 },
		func(c *worlds.Crossing) { c.Covers = nil },
		func(c *worlds.Crossing) { c.Covers[1].Start = 1 },
		func(c *worlds.Crossing) { c.Covers[1].End = 13 },
		func(c *worlds.Crossing) { c.Floor.MinX = -2000; c.Floor.MinZ = -2000 },
	} {
		bad := crossing(false)
		mutate(&bad)
		cfg := DefaultConfig()
		cfg.Crossings = []worlds.Crossing{bad}
		if err := cfg.check(); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	cfg := DefaultConfig()
	cfg.Crossings = []worlds.Crossing{good, good}
	if cfg.check() == nil {
		t.Fatal("overlapping passages")
	}
}

func TestCrossingRefusal(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Crossings = []worlds.Crossing{crossing(false)}
	g := newRig(t, cfg, parts{physics: true})
	g.terrain(terrainID, small())
	g.focus(focusID, 0, 0)
	g.tick()
	before := g.space.GroundIDs(nil)
	g.walk(focusID, 500, 500)
	g.space.refuseAfter = g.space.set + 3
	g.space.refuse = fmt.Errorf("load interrupted")
	g.tick()
	if g.space.set != g.space.refuseAfter || g.space.removed != 3 || !slices.Equal(before, g.space.GroundIDs(nil)) {
		t.Fatal("partial window left on refusal", g.space.set, g.space.removed)
	}
	g.space.refuse = nil
	g.tick()
	for _, gr := range g.space.grounds {
		if len(gr.Decks) != 0 {
			t.Fatal("stale deck after retry")
		}
	}
	g.walk(focusID, 0, 0)
	g.tick()
	if !slices.Equal(before, g.space.GroundIDs(nil)) {
		t.Fatal("changed patch IDs on return")
	}
}

// Crossing samples inside the road network must reach planar navigation
// as well as render and physics. A conflicting placement is refused.
func TestCrossingRoads(t *testing.T) {
	cfg := DefaultConfig()
	base := newRig(t, cfg, parts{})
	base.terrain(terrainID, DefaultTerrain())
	n, ok := base.mapOf().Network()
	if !ok || len(n.Props) == 0 {
		t.Fatal("missing fixture network")
	}
	original := n.Revision()
	stamp := func(x, z int32) worlds.Stamp {
		return worlds.Stamp{Cell: procedural.Cell{X: x, Z: z}, Path: true, HeightCM: 90}
	}
	for _, bad := range []worlds.Stamp{stamp(n.Landmarks[0].Cell.X, n.Landmarks[0].Cell.Z), stamp(n.Props[0].X, n.Props[0].Z)} {
		if got, err := n.WithPassages([]worlds.Stamp{bad}); err == nil || got != nil {
			t.Fatal("erased road or prop", bad)
		}
	}
	if n.Revision() != original {
		t.Fatal("modified original network")
	}
	// Find a free site along the west boundary. The part outside the
	// network must be stamped into the terrain window too.
	var layer worlds.Crossing
	for z := int32(-60); z < 60; z++ {
		c := worlds.Crossing{Floor: procedural.Region{MinX: -65, MaxX: -62, MinZ: z, MaxZ: z + 3}, FloorCM: 100, TopCM: 400, ThicknessCM: 50, Covers: []worlds.Cover{{Start: z + 1, End: z + 2}}}
		var placements []worlds.Stamp
		for j := z; j <= z+3; j++ {
			for i := int32(-64); i <= -61; i++ {
				placements = append(placements, stamp(i, j))
			}
		}
		if _, err := n.WithPassages(placements); err == nil {
			layer = c
			break
		}
	}
	if layer.Covers == nil {
		t.Fatal("no clear site")
	}
	cfg.Crossings = []worlds.Crossing{layer}
	g := newRig(t, cfg, parts{physics: true})
	g.terrain(terrainID, DefaultTerrain())
	z := layer.Floor.MinZ + 1
	g.focus(focusID, -64, float32(z))
	g.tick()
	m := g.mapOf()
	updated, ok := m.Network()
	if !ok || updated.Revision() != original {
		t.Fatal("unexpected generator change", m.Err())
	}
	for x := int32(-65); x <= -62; x++ {
		if x >= -64 {
			h, b, ok := updated.Ground(procedural.Cell{X: x, Z: z})
			if !ok || h != 100 || b != worlds.Path {
				t.Fatal("stale navigation", x, h, b)
			}
		}
		at, _ := m.PatchCell(float32(x), float32(z))
		patch, ok := m.Patch(at)
		if !ok || !m.GroundLoaded(at) {
			t.Fatal("unloaded patch", at)
		}
		if h, b := patch.At(x, z); h != 100 || b != worlds.Path {
			t.Fatal("missed stamp", x, h, b)
		}
	}
}

// A deck shares the material of the ground, so its faces need the tangent
// and the bitangent to run along the texture as they do there.
func TestDeckTangents(t *testing.T) {
	var m gfx.MeshData
	(&drawer{}).deck(&m, 16, mgl32.Vec3{8, 3, 8}, mgl32.Vec3{4, .5, 2})
	at := func(i uint32) []float32 {
		return m.Vertices[i*gfx.MeshFullVertexFloats:][:gfx.MeshFullVertexFloats]
	}
	for i := 0; i < len(m.Indices); i += 3 {
		a, b, c := at(m.Indices[i]), at(m.Indices[i+1]), at(m.Indices[i+2])
		n, tan := mgl32.Vec3{a[3], a[4], a[5]}, mgl32.Vec3{a[8], a[9], a[10]}
		if n.Dot(tan) != 0 || tan.Len() != 1 {
			t.Fatalf("tangent %v of normal %v", tan, n)
		}
		if n[0] != 0 {
			continue // U does not change on these faces
		}
		if tan != (mgl32.Vec3{1, 0, 0}) {
			t.Errorf("tangent %v of the face to %v, but U follows X", tan, n)
		}
		if side := n.Cross(tan).Mul(a[11]); n[1] != 0 && side != (mgl32.Vec3{0, 0, -1}) {
			t.Errorf("bitangent %v of the face to %v, the ground has it along -Z", side, n)
		}
		// The faces still look outwards.
		p := func(v []float32) mgl32.Vec3 { return mgl32.Vec3{v[0], v[1], v[2]} }
		if p(b).Sub(p(a)).Cross(p(c).Sub(p(a))).Dot(n) <= 0 {
			t.Errorf("a triangle faces away from %v", n)
		}
	}
}
