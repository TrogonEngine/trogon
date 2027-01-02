package store_test

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// tickScene is a FixedUpdate stage shaped like a game's: per-world
// systems over n entities (movement, a read-only tally, tagging,
// propagation, the command flush) and app-scoped subsystems that each own
// a resource (AI, audio, navigation stand-ins). Its state hash covers the
// entities and every resource, so runs can be compared bit for bit.
type tickScene struct {
	app    *core.App
	w      *core.World
	ai     *simBuffer
	audio  *simBuffer
	nav    *simBuffer
	tally  *simTally
	spawns int
}

// simBuffer is a subsystem's private state: a buffer it rewrites each
// tick with float work whose result depends on every earlier tick.
type simBuffer struct{ v []float64 }

func (b *simBuffer) step(tick uint64, salt float64) {
	for i := range b.v {
		x := b.v[i] + salt + float64(tick%97)*1e-3
		b.v[i] = math.Sin(x)*0.5 + math.Sqrt(math.Abs(x))*0.25
	}
}

// simTally is what the read-only system computes from the entities.
type simTally struct{ sum, n float64 }

func (b *simBuffer) hash(h *core.StateHasher) {
	for _, f := range b.v {
		h.Float64(f)
	}
}

func newTickScene(tb testing.TB, entities, workers int, setup func(*core.App) error) *tickScene {
	tb.Helper()
	sc := &tickScene{
		ai:    &simBuffer{v: make([]float64, 6000)},
		audio: &simBuffer{v: make([]float64, 6000)},
		nav:   &simBuffer{v: make([]float64, 6000)},
		tally: &simTally{},
	}
	build := func(app *core.App) error {
		app.SetResource(sc.ai)
		app.SetResource(sc.tally)
		sub := func(name string, salt float64, get func(*core.SystemCtx) *simBuffer, res core.TypeID) error {
			return app.AddSystem(core.FixedUpdate, core.System{
				Name:      name,
				WritesRes: core.Types(res),
				Run:       func(c *core.SystemCtx) { get(c).step(c.Time().Tick, salt) },
			})
		}
		if err := sub("ai.think", 1, func(c *core.SystemCtx) *simBuffer { return c.MustResource[*simBuffer]() }, core.T[*simBuffer]()); err != nil {
			return err
		}
		if err := sub("audio.mix", 2, func(c *core.SystemCtx) *simBuffer { return (*simBuffer)(c.MustResource[*audioBuffer]()) }, core.T[*audioBuffer]()); err != nil {
			return err
		}
		if err := sub("nav.plan", 3, func(c *core.SystemCtx) *simBuffer { return (*simBuffer)(c.MustResource[*navBuffer]()) }, core.T[*navBuffer]()); err != nil {
			return err
		}
		app.SetResource((*audioBuffer)(sc.audio))
		app.SetResource((*navBuffer)(sc.nav))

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
		if err := sys.AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{
				Name:      "game.tally",
				Reads:     core.Types(core.T[worldtest.Body]()),
				WritesRes: core.Types(core.T[*simTally]()),
			},
			Run: func(c *core.SystemCtx, _ *core.World, s cw.Store) {
				t := c.MustResource[*simTally]()
				body := cw.Read[worldtest.Body](c, s)
				s.Each([]core.ComponentID{worldtest.BodyComponentID}, func(e cw.Entity) bool {
					b := body.Get(e)
					t.sum += math.Sqrt(float64(b.Health)*b.Mass) + math.Cos(float64(b.Position[0]))
					t.n++
					return true
				})
			},
		}); err != nil {
			return err
		}
		if err := sys.AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{
				Name:   "game.tag",
				Reads:  core.Types(core.T[worldtest.Body]()),
				Writes: core.Types(core.T[worldtest.Marker]()),
			},
			Run: func(c *core.SystemCtx, _ *core.World, s cw.Store) {
				body, mark := cw.Read[worldtest.Body](c, s), cw.Write[worldtest.Marker](c, s)
				tick := c.Time().Tick
				s.Each([]core.ComponentID{worldtest.BodyComponentID, worldtest.MarkerComponentID}, func(e cw.Entity) bool {
					b := body.Get(e)
					x := math.Sin(float64(b.Position[1])+float64(tick)) * float64(b.Health)
					mark.Get(e).Kind = uint8(int(math.Abs(x)) % 7)
					return true
				})
			},
		}); err != nil {
			return err
		}
		if err := sys.AddSystem(core.FixedUpdate, cw.System{
			Decl: core.System{
				Name:      "game.spawn",
				Reads:     core.Types(core.T[worldtest.Marker]()),
				WritesRes: core.Types(core.T[*cw.CommandBuffer]()),
				After:     []string{"game.tag"},
				Before:    []string{"world.flush"},
			},
			Run: func(c *core.SystemCtx, w *core.World, _ cw.Store) {
				if c.Time().Tick%8 == 0 && sc.spawns < 64 {
					sc.spawns++
					b := cw.Commands(c, w)
					r := b.Spawn()
					b.Add(r, cw.TransformComponentID)
					b.Add(r, worldtest.BodyComponentID)
				}
			},
		}); err != nil {
			return err
		}
		if setup != nil {
			return setup(app)
		}
		return nil
	}
	sc.app = core.NewApp(store.NewPlugin(), &game{build: build})
	if err := sc.app.SetSystemWorkers(workers); err != nil {
		tb.Fatal(err)
	}
	if err := sc.app.Start(); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := sc.app.Shutdown(); err != nil {
			tb.Error(err)
		}
	})
	w, err := sc.app.CreateWorld(core.WorldConfig{Name: "pie", Mode: core.WorldPlay, Seed: 7})
	if err != nil {
		tb.Fatal(err)
	}
	sc.w = w
	if err := w.AddStateHashSource("bench.subsystems", func(h *core.StateHasher) {
		sc.ai.hash(h)
		sc.audio.hash(h)
		sc.nav.hash(h)
		h.Float64(sc.tally.sum)
		h.Float64(sc.tally.n)
	}); err != nil {
		tb.Fatal(err)
	}
	s, _ := cw.StoreOf(w)
	for i := range entities {
		e, _ := s.Spawn(worldtest.ID(i))
		tr, _ := s.Add(e, cw.TransformComponentID)
		tr.(*cw.Transform).Position = mgl32.Vec3{float32(i), 0, 0}
		if i >= 4 {
			p, _ := s.Add(e, cw.ParentComponentID)
			p.(*cw.Parent).Entity = worldtest.ID(i / 4)
		}
		b, _ := s.Add(e, worldtest.BodyComponentID)
		b.(*worldtest.Body).Position = mgl32.Vec3{float32(i%13) * 0.1, float32(i%7) * 0.2, 1}
		b.(*worldtest.Body).Health = float32(i % 100)
		if i%3 == 0 {
			_, _ = s.Add(e, worldtest.MarkerComponentID)
		}
	}
	return sc
}

// audioBuffer and navBuffer give the other two subsystems resource types
// of their own.
type (
	audioBuffer simBuffer
	navBuffer   simBuffer
)

func runMove(c *core.SystemCtx, _ *core.World, s cw.Store) {
	body, xf := cw.Read[worldtest.Body](c, s), cw.Write[cw.Transform](c, s)
	dt := float32(1.0 / 60)
	s.Each([]core.ComponentID{worldtest.BodyComponentID, cw.TransformComponentID}, func(e cw.Entity) bool {
		b, t := body.Get(e), xf.Get(e)
		v := b.Position.Mul(float32(math.Sin(float64(t.Position[0]) * 0.01)))
		t.Position = t.Position.Add(v.Mul(dt))
		return true
	})
}

// tick runs one fixed tick.
func (sc *tickScene) tick(tb testing.TB) {
	sc.app.Clock().RequestTicks(1)
	if err := sc.app.Frame(0); err != nil {
		tb.Fatal(err)
	}
}

// BenchmarkScheduleTick times one frame with one tick of the scene: the
// scheduler running the FixedUpdate stage and the frame's other stages,
// with 1 (serial), 2, 4 and 8 workers.
func BenchmarkScheduleTick(b *testing.B) {
	for _, workers := range []int{1, 2, 4, 8} {
		b.Run(fmt.Sprint("workers=", workers), func(b *testing.B) {
			sc := newTickScene(b, 10000, workers, nil)
			for range 16 {
				sc.tick(b)
			}
			b.ReportAllocs()
			for b.Loop() {
				sc.tick(b)
			}
		})
	}
}

// TestParallelSystemsDeterminism runs the scene, with a second command
// queueing system, for many ticks with 1, 2 and 8 workers and compares the
// world's state hash after every tick: the entities, the spawns queued by
// both systems and every subsystem's resource, bit for bit.
func TestParallelSystemsDeterminism(t *testing.T) {
	ticks := 120
	if testing.Short() {
		ticks = 40
	}
	var want []uint64
	for _, workers := range []int{1, 2, 8} {
		t.Run(fmt.Sprint("workers=", workers), func(t *testing.T) {
			spawned := 0
			sc := newTickScene(t, 2000, workers, func(app *core.App) error {
				return app.MustResource[cw.Systems]().AddSystem(core.FixedUpdate, cw.System{
					Decl: core.System{
						Name:      "game.respawn",
						Reads:     core.Types(core.T[worldtest.Body]()),
						WritesRes: core.Types(core.T[*cw.CommandBuffer]()),
						After:     []string{"game.spawn"},
						Before:    []string{"world.flush"},
					},
					Run: func(c *core.SystemCtx, w *core.World, _ cw.Store) {
						if c.Time().Tick%5 == 0 && spawned < 40 {
							spawned++
							b := cw.Commands(c, w)
							r := b.Spawn()
							b.Add(r, worldtest.MarkerComponentID)
							b.Add(r, worldtest.BodyComponentID)
						}
					},
				})
			})
			if workers > 1 {
				batches := sc.app.SystemBatches(core.FixedUpdate)
				if !slices.ContainsFunc(batches, func(b []string) bool { return len(b) > 2 }) {
					t.Fatalf("no batch of more than two systems: %v", batches)
				}
			}
			got := make([]uint64, 0, ticks)
			for range ticks {
				sc.tick(t)
				got = append(got, sc.w.StateHash())
			}
			if s, _ := cw.StoreOf(sc.w); s.Len() != 2000+ticks/8+ticks/5 {
				t.Fatalf("%d entities, want %d", s.Len(), 2000+ticks/8+ticks/5)
			}
			if want == nil {
				want = got
				return
			}
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("tick %d: state hash %016x, want %016x as with one worker", i+1, got[i], want[i])
				}
			}
		})
	}
}
