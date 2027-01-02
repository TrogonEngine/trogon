package life_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/life"
	"github.com/trogonengine/trogon/foundation/core"
	cp "github.com/trogonengine/trogon/foundation/core/contracts/physics"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/simulation/physics"
)

// A fixed 8x8 window sees 64 objects as the rest of the campaign grows.
// Each one-cell pan exchanges eight objects, including across X=0.
func objectConfig(tb testing.TB, count int) life.Config {
	tb.Helper()
	tr, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		tb.Fatal(err)
	}
	gen, err := tr.Roads(worlds.DefaultRoadConfig())
	if err != nil {
		tb.Fatal(err)
	}
	n, err := gen.Generate(tb.Context(), 42, 1)
	if err != nil {
		tb.Fatal(err)
	}
	items := make([]life.Item, count)
	for i := range items {
		at := procedural.Cell{X: int32(i%128) - 64, Z: int32(i/128%96) - 64}
		if at.Z >= -16 {
			at.Z += 32
		}
		if i < 72 {
			at = procedural.Cell{X: int32(i%9) - 4, Z: int32(i/9) - 4}
		}
		items[i] = life.Item{ID: fmt.Sprintf("tool-%06d", i), Kind: "hammer", Count: 1, Placement: life.Placement{Cell: at}}
	}
	return life.Config{Network: n, Options: life.Options{PersistentDrops: true}, Items: items}
}

var localWindow = procedural.Region{MinX: -4, MinZ: -4, MaxX: 4, MaxZ: 4}

func benchmarkWorld(b *testing.B, cfg life.Config, region procedural.Region, extra ...core.Plugin) (*life.Town, *core.World, func()) {
	b.Helper()
	plugins := append([]core.Plugin{store.NewSimulation(), life.NewPlugin(cfg)}, extra...)
	app := core.NewApp(plugins...)
	if err := app.Start(); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			b.Error(err)
		}
	})
	w, err := app.CreateWorld(core.WorldConfig{Name: "scale", Mode: core.WorldPlay, StepOnly: true})
	if err != nil {
		b.Fatal(err)
	}
	t, _ := life.Of(w)
	t.SetRegion(region)
	tick := func() {
		if err := w.RequestTicks(1); err != nil {
			b.Fatal(err)
		}
		app.Clock().RequestTicks(1)
		if err := app.Frame(time.Millisecond); err != nil {
			b.Fatal(err)
		}
	}
	tick()
	tick()
	s, _ := cw.StoreOf(w)
	if s.Len() != len(t.GroundItems(region))+len(cfg.Residents) {
		b.Fatal("wrong initial population")
	}
	return t, w, tick
}

// Keep every resident in the live region. Time whole fixed frames, including
// the projection of the simulated population into world transforms, their
// propagation and physics. The residents here have no colliders.
func BenchmarkResidentFrame(b *testing.B) {
	for _, moving := range []int{0, 16, 1024} {
		b.Run(fmt.Sprintf("moving-%d", moving), func(b *testing.B) {
			cfg := objectConfig(b, 0)
			cfg.Options = life.Options{Routines: true, Roaming: true}
			for i := range 1024 {
				r := life.Resident{ID: fmt.Sprintf("resident-%05d", i), Home: "hub", RestSeconds: 3}
				if moving == 0 || i%(1024/moving) != 0 {
					r.Shifts = []life.Shift{{Activity: "home", Place: "hub"}}
				}
				cfg.Residents = append(cfg.Residents, r)
			}
			_, _, tick := benchmarkWorld(b, cfg, cfg.Network.Region, physics.NewPlugin())
			b.ReportAllocs()
			for b.Loop() {
				tick()
			}
		})
	}
}

// A fixed frame in a populated world. The simulation clock runs, but the
// live resident and item roots keep their poses and all have colliders.
func BenchmarkIdleTownFrame(b *testing.B) {
	cfg := objectConfig(b, 4096)
	cfg.Options.Routines = true
	for i := range 1024 {
		cfg.Residents = append(cfg.Residents, life.Resident{
			ID: fmt.Sprintf("resident-%05d", i), Home: "hub",
			Shifts: []life.Shift{{Activity: "home", Place: "hub"}},
		})
	}
	cfg.OnSpawn = func(buf *cw.CommandBuffer, ref cw.Ref, _ life.Spawn) {
		buf.Add(ref, cp.ColliderComponentID)
	}
	_, w, tick := benchmarkWorld(b, cfg, cfg.Network.Region, physics.NewPlugin())
	s, _ := cw.StoreOf(w)
	tick()
	rev := s.Changes()
	b.ReportAllocs()
	for b.Loop() {
		tick()
	}
	if s.Changes() != rev {
		b.Fatal("idle world invalidated the scene")
	}
}

// All residents continue roaming even when the live world has no roots.
func BenchmarkUnloadedResidents(b *testing.B) {
	cfg := objectConfig(b, 0)
	cfg.Options = life.Options{Roaming: true}
	for i := range 1024 {
		cfg.Residents = append(cfg.Residents, life.Resident{ID: fmt.Sprintf("resident-%05d", i), Home: "hub", RestSeconds: 3})
	}
	town, w, tick := benchmarkWorld(b, cfg, cfg.Network.Region, physics.NewPlugin())
	town.SetRegion(procedural.Region{})
	tick()
	tick()
	if s, _ := cw.StoreOf(w); s.Len() != 0 {
		b.Fatal("unload left resident entities in the world")
	}
	b.ReportAllocs()
	for b.Loop() {
		tick()
	}
}

// A small active area inside a larger simulated town. Both groups stay
// home, but the 992 residents outside the region still follow the clock.
func BenchmarkPartialTownFrame(b *testing.B) {
	cfg := objectConfig(b, 0)
	cfg.Options.Routines = true
	for i := range 1024 {
		home := cfg.Network.Landmarks[1].Name
		if i%32 == 0 {
			home = cfg.Network.Landmarks[0].Name
		}
		cfg.Residents = append(cfg.Residents, life.Resident{
			ID: fmt.Sprintf("resident-%05d", i), Home: home,
			Shifts: []life.Shift{{Activity: "home", Place: home}},
		})
	}
	town, w, tick := benchmarkWorld(b, cfg, cfg.Network.Region, physics.NewPlugin())
	cell := cfg.Network.Landmarks[0].Cell
	town.SetRegion(procedural.Region{MinX: cell.X, MaxX: cell.X + 1, MinZ: cell.Z, MaxZ: cell.Z + 1})
	tick()
	tick()
	s, _ := cw.StoreOf(w)
	if s.Len() != 32 {
		b.Fatalf("got %d roots, want 32", s.Len())
	}
	rev := s.Changes()
	b.ReportAllocs()
	for b.Loop() {
		tick()
	}
	if s.Len() != 32 || s.Changes() != rev {
		b.Fatal("stationary region changed")
	}
}

func BenchmarkObjectScale(b *testing.B) {
	for _, n := range []int{1000, 10000, 100000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			cfg := objectConfig(b, n)
			b.Run("Query", func(b *testing.B) {
				t, err := life.NewCampaign(cfg)
				if err != nil {
					b.Fatal(err)
				}
				for b.Loop() {
					if len(t.GroundItems(localWindow)) != 64 {
						b.Fatal("query")
					}
				}
			})
			b.Run("Pan", func(b *testing.B) {
				t, _, tick := benchmarkWorld(b, cfg, localWindow)
				r := localWindow
				for b.Loop() {
					if r == localWindow {
						r.MinX++
						r.MaxX++
					} else {
						r = localWindow
					}
					t.SetRegion(r)
					tick()
				}
			})
			b.Run("PickupDrop", func(b *testing.B) {
				t, _, tick := benchmarkWorld(b, cfg, localWindow)
				it := cfg.Items[0]
				for b.Loop() {
					if err := t.PickUp(life.Player, it.ID, it.Placement.Cell); err != nil {
						b.Fatal(err)
					}
					tick()
					if err := t.Drop(life.Player, it.ID, it.Placement); err != nil {
						b.Fatal(err)
					}
					tick()
				}
			})
			b.Run("StateHash", func(b *testing.B) {
				_, w, _ := benchmarkWorld(b, cfg, localWindow)
				for b.Loop() {
					w.StateHash()
				}
			})
			b.Run("Move", func(b *testing.B) {
				t, _, tick := benchmarkWorld(b, cfg, localWindow)
				it := cfg.Items[0]
				for b.Loop() {
					it.Placement.OffsetCM[0] ^= 16
					if err := t.Settle(it.ID, it.Placement); err != nil {
						b.Fatal(err)
					}
					tick()
				}
			})
		})
	}
}

func BenchmarkDenseObjects(b *testing.B) {
	cfg := objectConfig(b, 4096)
	_, _, tick := benchmarkWorld(b, cfg, cfg.Network.Region)
	for b.Loop() {
		tick()
	}
}

func BenchmarkReverseLoad(b *testing.B) {
	cfg := objectConfig(b, 10000)
	slices.Reverse(cfg.Items)
	for b.Loop() {
		if _, err := life.NewCampaign(cfg); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCheckpointObjects(b *testing.B) {
	cfg := objectConfig(b, 100000)
	t, w, _ := benchmarkWorld(b, cfg, localWindow)
	it := cfg.Items[0]
	if _, err := w.CheckpointResources(); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		it.Placement.OffsetCM[0] ^= 16
		if err := t.Settle(it.ID, it.Placement); err != nil {
			b.Fatal(err)
		}
		if _, err := w.CheckpointResources(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAppendGroundItems(b *testing.B) {
	cfg := objectConfig(b, 100000)
	t, err := life.NewCampaign(cfg)
	if err != nil {
		b.Fatal(err)
	}
	buf := t.AppendGroundItems(nil, localWindow)
	for b.Loop() {
		buf = t.AppendGroundItems(buf[:0], localWindow)
		if len(buf) != 64 {
			b.Fatal("query")
		}
	}
}

// The standard SDK simulation also installs the physics plugin.
func BenchmarkDenseWithPhysics(b *testing.B) {
	cfg := objectConfig(b, 4096)
	_, _, tick := benchmarkWorld(b, cfg, cfg.Network.Region, physics.NewPlugin())
	for b.Loop() {
		tick()
	}
}

func BenchmarkDenseColliders(b *testing.B) {
	cfg := objectConfig(b, 4096)
	cfg.OnSpawn = func(buf *cw.CommandBuffer, ref cw.Ref, _ life.Spawn) {
		buf.Add(ref, cp.ColliderComponentID)
	}
	_, w, tick := benchmarkWorld(b, cfg, cfg.Network.Region, physics.NewPlugin())
	s, _ := cw.StoreOf(w)
	sp, _ := cp.SpaceOf(w)
	id := life.ItemEntity(cfg.Items[0].ID)
	e, _ := s.Lookup(id)
	pos := s.Get(e, cw.TransformComponentID).(*cw.Transform).Position
	pos[1] += 2
	if hit, ok := sp.RayCast(pos, [3]float32{0, -1, 0}, 3, 1); !ok || hit.Entity != id {
		b.Fatal("missing static collider")
	}
	for b.Loop() {
		tick()
	}
}

// Exercise the update path for a moving subset of a dense scene.
func BenchmarkDenseMoving(b *testing.B) {
	cfg := objectConfig(b, 4096)
	t, _, tick := benchmarkWorld(b, cfg, cfg.Network.Region, physics.NewPlugin())
	for b.Loop() {
		for i := 0; i < len(cfg.Items); i += 32 {
			it := &cfg.Items[i]
			it.Placement.OffsetCM[0] ^= 16
			if err := t.Settle(it.ID, it.Placement); err != nil {
				b.Fatal(err)
			}
		}
		tick()
	}
}
