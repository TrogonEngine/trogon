package tour_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	assetsplugin "github.com/trogonengine/assets"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/physics"
	"github.com/trogonengine/core/contracts/world"
	worldplugin "github.com/trogonengine/core/world"
	physicsplugin "github.com/trogonengine/physics"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/null"
	"github.com/trogonengine/render/scenerender"
	"github.com/trogonengine/render/testscene"
	"github.com/trogonengine/render/wgpu"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	"github.com/trogonengine/worlds/terrain"
)

// game is the tour in an App with a paused clock, drawn by a GPU backend
// that does nothing.
type game struct {
	t    testing.TB
	app  *core.App
	tour *tour.Plugin
	w    *core.World
	s    world.Store
	land *terrain.Map
	done int // calls of Config.Done
}

func start(t testing.TB, seed uint64, workers int) *game {
	t.Helper()
	return startOn(t, null.NewPlugin(null.Config{}), 64, 36, seed, workers)
}

// startOn starts the game on a GPU backend, drawing offscreen.
func startOn(t testing.TB, device core.Plugin, width, height uint32, seed uint64, workers int) *game {
	t.Helper()
	src := assetsplugin.NewMemSource()
	for _, b := range testscene.Assets() {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	cfg := tour.Terrain()
	cfg.Workers = workers
	g := &game{t: t}
	g.tour = tour.New(tour.Config{Seed: seed, Done: func(core.StateHashRecord) { g.done++ }})
	g.app = core.NewApp(device, render.NewPlugin(render.Config{}),
		worldplugin.New(), assetsplugin.NewPlugin(assetsplugin.Config{Source: src}),
		scenerender.New(scenerender.Config{World: tour.WorldName, Width: width, Height: height}),
		physicsplugin.New(), terrain.New(cfg), g.tour)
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
	g.w, _ = g.app.World(tour.WorldName)
	g.s, _ = world.StoreOf(g.w)
	g.land, _ = terrain.Of(g.w)
	return g
}

// tick runs one tick and checks that the character is on the ground.
func (g *game) tick() {
	g.t.Helper()
	g.app.Clock().RequestTicks(1)
	if err := g.app.Frame(time.Second / 60); err != nil {
		g.t.Fatal(err)
	}
	e, _ := g.s.Lookup(tour.CharacterID())
	at := g.s.Get(e, world.TransformComponentID).(*world.Transform).Position
	h, ok := g.land.Height(at[0], at[2])
	// A round foot on a slope touches beside its lowest point, so it hangs
	// a little over the ground under its middle.
	if !ok || at[1] < h-0.02 || at[1] > h+0.35 {
		g.t.Fatalf("tick %d: the character is at %v, the ground at %v", g.app.Clock().Tick(), at, h)
	}
}

// finish walks to the last landmark and returns the hash there.
func (g *game) finish() (ticks, hash uint64) {
	g.t.Helper()
	for !g.tour.Done(g.w) {
		if g.tick(); g.app.Clock().Tick() > 60*300 {
			p, _ := g.w.Resource[*tour.Progress]()
			e, _ := g.s.Lookup(tour.CharacterID())
			g.t.Fatalf("stuck at %v with %+v, body %+v", g.s.Get(e, world.TransformComponentID).(*world.Transform).Position, *p,
				*g.s.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody))
		}
	}
	p, _ := g.w.Resource[*tour.Progress]()
	if want := len(g.tour.Landmarks()); p.Visited != want || want != 5 {
		g.t.Fatalf("visited %d of the landmarks %v", p.Visited, g.tour.Landmarks())
	}
	r, ok := g.tour.Result()
	if h := g.w.StateHash(); !ok || r.Tick != g.app.Clock().Tick() || r.Hash != h {
		g.t.Errorf("the tour reports %+v at tick %d with the hash %016x", r, g.app.Clock().Tick(), h)
	}
	if g.done != 1 {
		g.t.Errorf("Done was called %d times", g.done)
	}
	return g.app.Clock().Tick(), g.w.StateHash()
}

// The exit test of M8: the character reaches every landmark, and a run
// restored from a checkpoint halfway, or made with another number of
// workers, ends with the same state hash.
func TestTour(t *testing.T) {
	seeds := []uint64{42, 1, 7}
	for _, seed := range seeds {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			ticks, want := start(t, seed, 0).finish()
			t.Logf("%d ticks, hash %016x", ticks, want)

			g := start(t, seed, 1)
			for g.app.Clock().Tick() < ticks/2 {
				g.tick()
			}
			saved, err := g.w.CheckpointResources()
			if err != nil {
				t.Fatal(err)
			}
			at, hash := g.app.Clock().Tick(), g.w.StateHash()
			if n, h := g.finish(); n != ticks || h != want {
				t.Errorf("one worker: hash %016x after %d ticks, want %016x after %d", h, n, want, ticks)
			}
			if err := g.w.RestoreResources(saved); err != nil {
				t.Fatal(err)
			}
			g.app.Clock().Restore(at)
			if h := g.w.StateHash(); h != hash {
				t.Errorf("restored hash %016x, want %016x", h, hash)
			}
			if n, h := g.finish(); n != ticks || h != want {
				t.Errorf("restored: hash %016x after %d ticks, want %016x after %d", h, n, want, ticks)
			}
		})
	}
}

// Another seed is another world.
func TestTourSeeds(t *testing.T) {
	a, b := start(t, 42, 0), start(t, 43, 0)
	if h := a.w.StateHash(); h == b.w.StateHash() {
		t.Errorf("both worlds have the hash %016x", h)
	}
	if !slices.Equal(a.tour.Landmarks(), b.tour.Landmarks()) {
		t.Errorf("landmarks %v and %v", a.tour.Landmarks(), b.tour.Landmarks())
	}
}

// What a frame costs along the way, one tick each, at 1920 by 1080 on the
// machine's own GPU. Frames wait for the GPU when it falls behind, so over
// many of them this is the slower of the two.
func BenchmarkTourFrame(b *testing.B) {
	g := startOn(b, wgpu.NewPlugin(wgpu.Config{}), 1920, 1080, 42, 0)
	r := g.app.MustResource[gfx.Renderer]()
	for range 300 { // the ground in view is there, the pipelines are built
		g.tick()
	}
	from := r.Stats()
	times := make([]time.Duration, 0, b.N)
	for b.Loop() {
		at := time.Now()
		g.tick()
		times = append(times, time.Since(at))
	}
	to := r.Stats()
	slices.Sort(times)
	n := float64(to.Frames - from.Frames)
	b.ReportMetric(float64(times[len(times)*99/100].Microseconds()), "p99-µs")
	b.ReportMetric(float64(to.Draws-from.Draws)/n, "draws/op")
	b.ReportMetric(float64(to.Instances-from.Instances)/n, "instances/op")
	b.ReportMetric(float64(to.Device.HeapUsage>>20), "GPU-MiB")
}
