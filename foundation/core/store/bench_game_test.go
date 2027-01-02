package store_test

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// stat is a small game component, one type for each array type K, whose
// length gives the component its ID: a game registers many types and puts
// a few of them on each entity.
type stat[K any] struct{ value float32 }

const firstStat core.ComponentID = 61000

func (stat[K]) id() core.ComponentID {
	return firstStat + core.ComponentID(reflect.TypeFor[K]().Len())
}

func (s stat[K]) Schema() core.ComponentSchema {
	return core.ComponentSchema{
		ID: s.id(), Name: "bench.stat" + strconv.Itoa(int(s.id())), Version: 1,
		Fields: []core.FieldSchema{{ID: 1, Name: "value", Kind: core.KindFloat32, Class: core.Runtime}},
	}
}

func (s *stat[K]) GetField(f core.FieldID) (core.Value, bool) {
	return core.Float32Value(s.value), f == 1
}

func (s *stat[K]) SetField(_ core.FieldID, v core.Value) error {
	s.value = v.Float32()
	return nil
}

func (s *stat[K]) HashState(h *core.StateHasher) {
	h.Uint32(uint32(s.id()))
	h.Value(core.Float32Value(s.value))
}

func (s *stat[K]) AppendState(dst []byte, classes core.ClassMask) []byte {
	if classes.Has(core.Runtime) {
		dst = core.AppendField(dst, 1, core.Float32Value(s.value))
	}
	return dst
}

func (s *stat[K]) DecodeState(src []byte, _ core.ClassMask) error {
	d := core.NewFieldDecoder(src)
	for d.Next() {
		s.value = d.Value().Float32()
	}
	return d.Err()
}

func statType[K any]() cw.ComponentType { return cw.Define[stat[K]](stat[K]{}) }

// gameTypes are the types a game registers beside the engine's: those of
// the renderer and the physics, and its own.
func gameTypes() []cw.ComponentType {
	return []cw.ComponentType{
		cw.Define[gfx.MeshInstance](gfx.DefaultMeshInstance()),
		cw.Define[gfx.SceneLight](gfx.DefaultSceneLight()),
		cw.Define[gfx.Camera](gfx.DefaultCamera()),
		cw.Define[gfx.Sun](gfx.DefaultSun()),
		cw.Define[physics.Collider](physics.DefaultCollider()),
		cw.Define[physics.CharacterBody](physics.DefaultCharacterBody()),
		cw.Define[physics.RigidBody](physics.DefaultRigidBody()),
		cw.Define[physics.Joint](physics.DefaultJoint()),
		statType[[0]int](), statType[[1]int](), statType[[2]int](), statType[[3]int](),
		statType[[4]int](), statType[[5]int](), statType[[6]int](), statType[[7]int](),
	}
}

// gameWorld is a play world of n entities with four to seven of 24 types
// each. Every tick it moves them, spawns and destroys 32 and adds a
// component to 32 others or removes it.
type gameWorld struct {
	app *core.App
	w   *core.World
	s   *store.Store
}

func newGameWorld(tb testing.TB, n int) *gameWorld {
	tb.Helper()
	spawn := func(b *cw.CommandBuffer, i uint64) {
		r := b.Spawn()
		b.Add(r, cw.TransformComponentID)
		b.Set(r, cw.TransformComponentID, 1, core.Vec3Value([3]float32{float32(i % 100), 0, float32(i / 100)}))
		b.Add(r, worldtest.BodyComponentID)
		b.Add(r, gfx.MeshInstanceComponentID)
		b.Add(r, firstStat+core.ComponentID(i%4))
		if i%2 == 0 {
			b.Add(r, physics.ColliderComponentID)
		}
		if i%8 == 0 {
			b.Add(r, physics.RigidBodyComponentID)
		}
	}
	g := &gameWorld{}
	g.app = core.NewApp(store.NewPlugin(), &game{build: func(app *core.App) error {
		if err := cw.Register(app, gameTypes()...); err != nil {
			return err
		}
		sys := app.MustResource[cw.Systems]()
		if err := sys.AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{
				Name:   "game.move",
				Reads:  core.Types(core.T[worldtest.Body]()),
				Writes: core.Types(core.T[cw.Transform]()),
				Before: []string{"world.propagate"},
			},
			Run: runMove,
		}); err != nil {
			return err
		}
		return sys.AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{
				Name:      "game.churn",
				WritesRes: core.Types(core.T[*cw.CommandBuffer]()),
				Before:    []string{"world.flush"},
			},
			Run: func(c *core.SystemCtx, w *core.World, s cw.Store) {
				b, tick := cw.Commands(c, w), c.Time().Tick
				for i := range uint64(32) {
					spawn(b, tick*32+i)
					b.Destroy(cw.RefID(s.ID(s.At(int((tick*131 + i*97) % uint64(s.Len()))))))
					e := s.At(int((tick*61 + i*89) % uint64(s.Len())))
					if c := firstStat + 5; s.Has(e, c) {
						b.Remove(cw.RefID(s.ID(e)), c)
					} else {
						b.Add(cw.RefID(s.ID(e)), c)
					}
				}
			},
		})
	}})
	if err := g.app.Start(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := g.app.Shutdown(); err != nil {
			tb.Error(err)
		}
	})
	w, err := g.app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, Seed: 7, StateHashInterval: -1})
	if err != nil {
		tb.Fatal(err)
	}
	g.w = w
	g.s, _ = store.StoreOf(w)
	var b cw.CommandBuffer
	for i := range n {
		spawn(&b, uint64(i))
	}
	b.Flush(g.s, w.Seed())
	for i := range n {
		body := g.s.Get(g.s.At(i), worldtest.BodyComponentID).(*worldtest.Body)
		body.Position = mgl32.Vec3{float32(i%13) * 0.1, float32(i%7) * 0.2, 1}
	}
	return g
}

func (g *gameWorld) tick(tb testing.TB) {
	g.app.Clock().RequestTicks(1)
	if err := g.app.Frame(0); err != nil {
		tb.Fatal(err)
	}
}

// BenchmarkRollbackTick includes both simulation and capture. Changing
// membership every tick exercises the first read of the new row order.
func BenchmarkRollbackTick(b *testing.B) {
	g := newGameWorld(b, 5000)
	var checkpoint *core.ResourceCheckpoint
	b.ReportAllocs()
	for b.Loop() {
		g.tick(b)
		var err error
		checkpoint, err = g.w.CheckpointResourcesInto(checkpoint)
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkGameTick times what one tick of a 5000-entity game costs: the
// tick, the state hash a replay or a lockstep peer takes of it, and the
// checkpoint rollback takes of it and restores.
func BenchmarkGameTick(b *testing.B) {
	b.Run("tick", func(b *testing.B) {
		g := newGameWorld(b, 5000)
		for b.Loop() {
			g.tick(b)
		}
	})
	b.Run("hash", func(b *testing.B) {
		g := newGameWorld(b, 5000)
		for b.Loop() {
			g.w.StateHash()
		}
	})
	b.Run("checkpoint", func(b *testing.B) {
		g := newGameWorld(b, 5000)
		var c *core.ResourceCheckpoint
		for b.Loop() {
			var err error
			if c, err = g.w.CheckpointResourcesInto(c); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("restore", func(b *testing.B) {
		g := newGameWorld(b, 5000)
		c, err := g.w.CheckpointResources()
		if err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			if err := g.w.RestoreResources(c); err != nil {
				b.Fatal(err)
			}
		}
	})
}
