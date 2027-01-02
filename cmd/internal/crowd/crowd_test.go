package crowd_test

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/crowd"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/testscene"
	nav "github.com/trogonengine/trogon/simulation/navigation"
	"github.com/trogonengine/trogon/testing/trogontest"
)

var everyone = sync.OnceValues(person.Make)

// game is the crowd in an App with a paused clock.
type game struct {
	testing.TB
	app    *core.App
	crowd  *crowd.Plugin
	w      *core.World
	s      world.Store
	at     *crowd.State
	land   *terrain.Map
	roads  *worlds.Network
	done   int // calls of Config.Done
	middle int // see busy
}

// setup is how to start one. The zero value draws on a GPU backend that does
// nothing, with a worker for each CPU.
type setup struct {
	seed          uint64
	workers       int
	count         int
	device        core.Plugin
	width, height uint32
	detail        float32 // 0 for adaptive detail, -1 for full geometry and poses
	free          bool    // draws from a camera of the test's, see [game.look]
}

func start(t testing.TB, c setup) *game {
	t.Helper()
	people, err := everyone()
	if err != nil {
		t.Fatal(err)
	}
	src := assetsplugin.NewMemSource()
	for _, b := range tour.Assets() {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	for _, b := range people.Assets {
		// The reference run uses the same world, materials and animation
		// but always draws the finest character mesh. Leave terrain alone.
		if c.detail < 0 {
			kind, _, _, err := assets.PeekHeader(b)
			if err != nil {
				t.Fatal(err)
			}
			if kind == assets.KindMesh {
				id, m, err := assets.DecodeMesh(b, assets.DefaultLimits())
				if err != nil {
					t.Fatal(err)
				}
				m.LODs = nil
				b = assets.EncodeMesh(id, m)
			}
		}
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	if c.device == nil {
		c.device, c.width, c.height = null.NewPlugin(null.Config{}), 64, 36
	}
	ground, chars := crowd.Terrain(), crowd.Characters(people)
	ground.Workers = c.workers
	if c.detail != 0 {
		chars.Detail = max(c.detail, 0)
		if c.detail < 0 {
			chars.Crowd = presence.CrowdLOD{MaxPoseTicks: 1}
		}
	}
	scene := scenerender.Config{World: crowd.WorldName, Width: c.width, Height: c.height}
	if c.free {
		scene.Camera = freeCamera
	}
	g := &game{TB: t}
	g.crowd = crowd.NewPlugin(crowd.Config{Seed: c.seed, Count: c.count, Workers: c.workers, People: people, Done: func(core.StateHashRecord) { g.done++ }})
	g.app = core.NewApp(c.device, render.NewPlugin(render.Config{}), store.NewPlugin(),
		assetsplugin.NewPlugin(assetsplugin.Config{Source: src}),
		scenerender.NewPlugin(scene),
		terrain.NewPlugin(ground), presence.NewPlugin(chars), g.crowd)
	if err := g.app.Start(); err != nil {
		if errors.Is(err, gfx.ErrNoAdapter) {
			t.Skipf("no adapter: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := g.app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	g.app.Clock().SetPaused(true)
	g.w, _ = g.app.World(crowd.WorldName)
	g.s, _ = world.StoreOf(g.w)
	g.at, _ = g.w.Resource[*crowd.State]()
	g.land, _ = terrain.Of(g.w)
	g.roads, _ = g.land.Network()
	if c.free {
		e, err := g.s.Spawn(freeCamera)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := g.s.Add(e, world.TransformComponentID); err != nil {
			t.Fatal(err)
		}
		cam, err := g.s.Add(e, gfx.CameraComponentID)
		if err != nil {
			t.Fatal(err)
		}
		game, _ := g.s.Lookup(crowd.CameraID())
		*cam.(*gfx.Camera) = *g.s.Get(game, gfx.CameraComponentID).(*gfx.Camera)
	}
	return g
}

var freeCamera = uuid.UUID{0xca}

// look puts the free camera somewhere, from the next tick on.
func (g *game) look(eye, at mgl32.Vec3, fov float32) {
	e, _ := g.s.Lookup(freeCamera)
	*g.s.Get(e, world.TransformComponentID).(*world.Transform) = world.Transform{Position: eye, Rotation: testscene.LookRotation(eye, at), Scale: mgl32.Vec3{1, 1, 1}}
	g.s.Get(e, gfx.CameraComponentID).(*gfx.Camera).FovY = fov
	_ = g.s.Teleport(e)
}

// place is where a person stands, and which way it faces.
func (g *game) place(i int) world.Transform {
	e, _ := g.s.Lookup(crowd.PersonID(i))
	return *g.s.Get(e, world.TransformComponentID).(*world.Transform)
}

func (g *game) tick() {
	g.Helper()
	g.app.Clock().RequestTicks(1)
	if err := g.app.Frame(time.Second / 60); err != nil {
		g.Fatal(err)
	}
}

// watch looks for what must not happen, over a run.
type watch struct {
	closest float64 // two people, in metres between their middles
	times   int     // somebody got stuck
	stuck   int     // the longest anybody was, in ticks
	since   [crowd.People]int
	way     [crowd.People]float64
	trips   uint32
}

func (v *watch) look(g *game) {
	g.Helper()
	for i := range crowd.People {
		a := &g.at.Agents[i]
		c := a.Position.Cell()
		if !g.roads.Reserved(procedural.Cell{X: int32(c.X) + g.roads.Region.MinX, Z: int32(c.Z) + g.roads.Region.MinZ}) {
			g.Fatalf("tick %d: person %d is off the road at %v", g.at.Tick, i, a.Position)
		}
		if v.since[i]++; a.State != nav.Stuck {
			v.since[i] = 0
		} else if v.since[i] == 1 {
			v.times++
		}
		v.stuck = max(v.stuck, v.since[i])
		v.way[i] += math.Hypot(a.Velocity.X, a.Velocity.Z) / 60
		v.trips = max(v.trips, g.at.Trips[i])
		for j := range i {
			b := &g.at.Agents[j]
			v.closest = min(v.closest, math.Hypot(a.Position.X-b.Position.X, a.Position.Z-b.Position.Z))
		}
	}
}

// check fails for a crowd that went wrong.
func (v *watch) check(t *testing.T, seconds float64) {
	t.Helper()
	least, sum := math.Inf(1), 0.0
	for _, w := range v.way {
		least, sum = min(least, w), sum+w/crowd.People
	}
	t.Logf("%.0f s: closest %.3f m, stuck %d times for %d ticks at most, %.1f m walked on average and %.1f m at least", seconds, v.closest, v.times, v.stuck, sum, least)
	if v.closest < .55 {
		t.Errorf("two people came to within %.3f m, their middles want .6 m", v.closest)
	}
	// A four-second stall triggers a new search for the same destination.
	if v.stuck > 130 {
		t.Errorf("somebody was stuck for %d ticks", v.stuck)
	}
	if mean := sum / seconds; mean < .8 {
		t.Errorf("people walk at %.2f m/s on average", mean)
	}
}

// finish runs to the result.
func (g *game) finish(v *watch) (ticks, hash uint64) {
	g.Helper()
	for g.at.Scene.Act != crowd.ActOver {
		g.tick()
		if v != nil {
			v.look(g)
		}
		if g.at.Tick > 60*60 {
			g.Fatalf("no end: %+v, the speaker %+v", g.at.Scene, g.at.Walkers[0])
		}
	}
	r, ok := g.crowd.Result()
	if h := g.w.StateHash(); !ok || r.Tick != g.app.Clock().Tick() || r.Hash != h {
		g.Errorf("the crowd reports %+v at tick %d with the hash %016x", r, g.app.Clock().Tick(), h)
	}
	if g.done != 1 {
		g.Errorf("Done was called %d times", g.done)
	}
	return g.app.Clock().Tick(), g.w.StateHash()
}

// The exit test of M9, the part of it that a machine can judge: one seed is
// one run, whatever the number of workers and after a restore halfway.
func TestCrowd(t *testing.T) {
	for _, seed := range []uint64{42, 1, 7} {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			v := &watch{closest: math.Inf(1)}
			ticks, want := start(t, setup{seed: seed}).finish(v)
			t.Logf("%d ticks, hash %016x", ticks, want)
			v.check(t, float64(ticks)/60)

			g := start(t, setup{seed: seed, workers: 1})
			for g.at.Tick < ticks/2 {
				g.tick()
			}
			saved, err := g.w.CheckpointResources()
			if err != nil {
				t.Fatal(err)
			}
			at, hash := g.app.Clock().Tick(), g.w.StateHash()
			if n, h := g.finish(nil); n != ticks || h != want {
				t.Errorf("one worker: hash %016x after %d ticks, want %016x after %d", h, n, want, ticks)
			}
			if err := g.w.RestoreResources(saved); err != nil {
				t.Fatal(err)
			}
			g.app.Clock().Restore(at)
			if h := g.w.StateHash(); h != hash {
				t.Errorf("restored hash %016x, want %016x", h, hash)
			}
			if n, h := g.finish(nil); n != ticks || h != want {
				t.Errorf("restored: hash %016x after %d ticks, want %016x after %d", h, n, want, ticks)
			}
		})
	}
}

// It goes on for ever, and stays well.
func TestCrowdGoesOn(t *testing.T) {
	if testing.Short() {
		t.Skip("two minutes of walking")
	}
	t.Parallel()
	g, v := start(t, setup{seed: 9}), &watch{closest: math.Inf(1)}
	const ticks = 60 * 120
	for range ticks {
		g.tick()
		v.look(g)
	}
	v.check(t, ticks/60)
	if v.trips < 3 {
		t.Errorf("nobody began more than %d ways", v.trips)
	}
	if g.at.Scene.Act != crowd.ActOver {
		t.Errorf("the scene is at %+v", g.at.Scene)
	}
}

// Another seed is another crowd.
func TestCrowdSeeds(t *testing.T) {
	a, b := start(t, setup{seed: 42}), start(t, setup{seed: 43})
	if h := a.w.StateHash(); h == b.w.StateHash() {
		t.Errorf("both have the hash %016x", h)
	}
}

// A crowd without people, or without a world store, says so.
func TestCrowdRefuses(t *testing.T) {
	app := core.NewApp(null.NewPlugin(null.Config{}), render.NewPlugin(render.Config{}), store.NewPlugin(),
		terrain.NewPlugin(crowd.Terrain()), crowd.NewPlugin(crowd.Config{}))
	if err := app.Start(); err == nil {
		t.Error("it starts without people")
		_ = app.Shutdown()
	}
}

func TestLargeCrowd(t *testing.T) {
	const n = 200
	g := start(t, setup{seed: 42, count: n, workers: 4})
	if len(g.at.Walkers) != n || len(g.at.Agents) != n+1 || len(g.at.Trips) != n {
		t.Fatalf("got %d walkers, %d agents, %d trips", len(g.at.Walkers), len(g.at.Agents), len(g.at.Trips))
	}
	initial := g.place(n - 1).Position
	packets := g.app.MustResource[*gfx.Packets]()
	seen := make(map[uuid.UUID]bool, n)
	trogontest.Until(t, "all 200 walkers drawn and the last one moving", func() bool {
		g.tick()
		packet, ok := packets.Front()
		if !ok || g.place(n-1).Position == initial {
			return false
		}
		clear(seen)
		for _, in := range packet.Instances {
			if in.Palette != 0 {
				e, _ := g.s.Lookup(in.Entity)
				piece := g.s.Get(e, presence.PieceComponentID).(*presence.Piece)
				seen[piece.Character] = true
			}
		}
		return len(seen) == n
	})
	if stats := g.app.MustResource[gfx.Renderer]().Stats(); stats.JointOverflows != 0 {
		t.Fatalf("%d joint overflows", stats.JointOverflows)
	}
	if !testing.Short() {
		ticks, hash := g.finish(nil)
		t.Logf("%d walkers, %d ticks, hash %016x", n, ticks, hash)
		one := start(t, setup{seed: 42, count: n, workers: 1})
		if steps, got := one.finish(nil); steps != ticks || got != hash {
			t.Fatalf("one worker gave %d ticks, hash %016x", steps, got)
		}
	}
}
