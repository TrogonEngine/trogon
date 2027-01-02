package tour_test

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

// game is the tour in an App with a paused clock, drawn by a GPU backend
// that does nothing.
type game struct {
	t        testing.TB
	app      *core.App
	tour     *tour.Plugin
	w        *core.World
	s        world.Store
	land     *terrain.Map
	crossing bool
	done     int // calls of Config.Done
}

func start(t testing.TB, seed uint64, workers int) *game {
	t.Helper()
	return startOn(t, null.NewPlugin(null.Config{}), 64, 36, seed, workers)
}

// startOn starts the game on a GPU backend, drawing offscreen.
func startOn(t testing.TB, device core.Plugin, width, height uint32, seed uint64, workers int, edits ...worlds.Edit) *game {
	t.Helper()
	cfg := tour.Terrain()
	cfg.Workers = workers
	cfg.Edits = edits
	return startGame(t, device, width, height, seed, cfg, false)
}

func startGame(t testing.TB, device core.Plugin, width, height uint32, seed uint64, cfg terrain.Config, crossing bool) *game {
	t.Helper()
	src := assetsplugin.NewMemSource()
	for _, b := range tour.Assets() {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	g := &game{t: t, crossing: crossing}
	g.tour = tour.NewPlugin(tour.Config{Seed: seed, Crossing: crossing, Done: func(core.StateHashRecord) { g.done++ }})
	g.app = core.NewApp(device, render.NewPlugin(render.Config{}),
		store.NewPlugin(), assetsplugin.NewPlugin(assetsplugin.Config{Source: src}),
		scenerender.NewPlugin(scenerender.Config{World: tour.WorldName, Width: width, Height: height}),
		physicsplugin.NewPlugin(), terrain.NewPlugin(cfg), g.tour)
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
	if g.crossing {
		hit, resident := g.land.SurfaceBelow(at.Add(mgl32.Vec3{0, .5, 0}), 1)
		h, ok = hit.Point[1], resident
	}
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
	if want := len(g.tour.Landmarks()); p.Visited != want || !g.crossing && want != 5 || g.crossing && want != 6 {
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
	// Seed 85 used to stall crossing a steep bank on the return from landmark/2.
	seeds := []uint64{42, 1, 7, 85}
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

func TestTourStreaming(t *testing.T) {
	g := start(t, 42, 2)
	g.tick()
	if s := g.land.Streaming(); s.Owners != 2 || s.Required == 0 || s.Requests < 2 {
		t.Fatal("expected path and destination alongside collision ground", s)
	}
	g.finish()
	if s := g.land.Streaming(); s.Owners != 0 || s.Required != s.Resident || s.Queued != 0 {
		t.Fatal("prefetch retained after arrival", s)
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
	caps := r.Caps()
	b.Logf("adapter %s, backend %v, driver %s", caps.Adapter, caps.Backend, caps.Driver)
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
	b.ReportMetric(float64(to.Device.Memory.Total()), "tagged-GPU-bytes")
	stats := g.land.Streaming()
	b.ReportMetric(float64(stats.SampleBytes), "stream-sample-bytes")
}

func TestEditedTour(t *testing.T) {
	data, err := os.ReadFile("testdata/grove.json")
	if err != nil {
		t.Fatal(err)
	}
	edits, err := worlds.DecodeEdits(data)
	if err != nil {
		t.Fatal(err)
	}
	g := startOn(t, null.NewPlugin(null.Config{}), 64, 36, 42, 4, edits...)
	n, ok := g.land.Network()
	if !ok || len(n.Conflicts()) != 0 {
		t.Fatal("unresolved edits", g.land.Err())
	}
	l, ok := n.Landmark("landmark/0")
	if !ok || l.Cell.X != -30 || l.Cell.Z != 17 {
		t.Fatal(l)
	}
	for _, e := range edits {
		if e.Revision != n.Revision() {
			t.Fatal("review generator changes for tour fixture", e)
		}
	}
	for g.app.Clock().Tick() < 1800 {
		g.tick()
	}
	at := g.app.Clock().Tick()
	checkpoint, err := g.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	ticks, want := g.finish()
	if err := g.w.RestoreResources(checkpoint); err != nil {
		t.Fatal(err)
	}
	g.app.Clock().Restore(at)
	if last, got := g.finish(); last != ticks || got != want {
		t.Fatalf("restored %d %016x, expected %d %016x", last, got, ticks, want)
	}
	t.Logf("edited seed 42, %d landmarks, %d ticks, state hash %016x", len(g.tour.Landmarks()), ticks, want)
}

func TestCrossingTour(t *testing.T) {
	var ticks, want uint64
	for _, workers := range []int{1, 4} {
		cfg := tour.CrossingTerrain()
		cfg.Workers = workers
		g := startGame(t, null.NewPlugin(null.Config{}), 64, 36, 42, cfg, true)
		at, _ := g.w.Resource[*tour.Progress]()
		var surfaces [4]bool
		for g.app.Clock().Tick() < 4500 {
			g.tick()
			e, _ := g.s.Lookup(tour.CharacterID())
			p := g.s.Get(e, world.TransformComponentID).(*world.Transform).Position
			if p[0] > -1 && p[0] < 1 {
				upper := p[1] > 4.9 && p[1] < 5.1
				lower := p[1] > .9 && p[1] < 1.1
				if p[2] > 13 && p[2] < 15 {
					surfaces[0] = surfaces[0] || upper
					surfaces[1] = surfaces[1] || lower
				}
				if p[2] > -1 && p[2] < 1 {
					surfaces[2] = surfaces[2] || upper
					surfaces[3] = surfaces[3] || lower
				}
				if at.Visited == 4 && surfaces == [4]bool{true, true, true, true} {
					break
				}
			}
		}
		if at.Visited != 4 || surfaces != [4]bool{true, true, true, true} {
			t.Fatal("missing levels", surfaces, *at)
		}
		save, err := g.w.CheckpointResources()
		if err != nil {
			t.Fatal(err)
		}
		mid := g.app.Clock().Tick()
		n, h := g.finish()
		if workers == 1 {
			ticks, want = n, h
		}
		if n != ticks || h != want {
			t.Fatal("worker divergence", n, h)
		}
		if err := g.w.RestoreResources(save); err != nil {
			t.Fatal(err)
		}
		g.app.Clock().Restore(mid)
		if n, h := g.finish(); n != ticks || h != want {
			t.Fatal("changed after restoring below roof", n, h)
		}
		t.Logf("%d workers, checkpoint %d, %d visits, %d ticks, hash %016x", workers, mid, at.Visited, ticks, want)
	}
}
