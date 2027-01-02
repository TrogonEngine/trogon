package terrain

import (
	"math"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/environment/procedural"
)

// Split, merge and teleport two independent owners while the queue is busy.
func TestStreamRequests(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Stream = StreamBudget{LoadsPerTick: 1, MaxPatches: 4, MaxSampleBytes: 4 * 19 * 19 * 5, MaxRequests: 12}
	g := newRig(t, cfg, parts{})
	g.terrain(terrainID, small())
	m := g.mapOf()
	camera, player := uuid.UUID{1}, uuid.UUID{2}
	cells := func(xs ...int32) []procedural.Cell {
		out := make([]procedural.Cell, len(xs))
		for i, x := range xs {
			out[i].X = x
		}
		return out
	}
	request := func(owner uuid.UUID, p StreamPriority, xs ...int32) {
		path := cells(xs...)
		if err := m.RequestPatches(owner, p, path); err != nil {
			t.Fatal(err)
		}
		clear(path) // the caller may immediately reuse its input
	}
	tick := func(generated uint64, queued, deferred int, xs ...int32) {
		t.Helper()
		g.tick()
		s := m.Streaming()
		t.Logf("resident %v stats %+v", xs, s)
		if s.Generated != generated || s.Queued != queued || s.Deferred != deferred || s.Resident != len(xs) || s.SampleBytes != int64(len(xs)*19*19*5) || s.Loaded > 1 || s.OverBudget {
			t.Fatal(s)
		}
		for _, c := range cells(xs...) {
			if _, ok := m.Patch(c); !ok {
				t.Fatalf("missing %+v", c)
			}
		}
	}
	request(camera, RemoteCamera, 1, 2, 3)
	request(player, PlayerPath, 3, 3, 4)
	tick(1, 3, 0, 3)
	shared, _ := m.Patch(procedural.Cell{X: 3})
	tick(2, 2, 0, 3, 4)
	tick(3, 1, 0, 3, 4, 1)
	tick(4, 0, 0, 3, 4, 1, 2)
	request(camera, RemoteCamera, -1, -2, -3)
	tick(5, 1, 1, 3, 4, -1)
	request(camera, RemoteCamera, 3, 4)
	tick(5, 0, 0, 3, 4)
	if p, _ := m.Patch(procedural.Cell{X: 3}); p != shared {
		t.Fatal("shared patch rebuilt")
	}
	request(player, PlayerPath, 700, 701, 702, 703)
	tick(6, 3, 2, 700)
	m.ReleasePatches(camera)
	m.ReleasePatches(camera)
	tick(7, 2, 0, 700, 701)
	tick(8, 1, 0, 700, 701, 702)
	tick(9, 0, 0, 700, 701, 702, 703)
	if m.Streaming().Owners != 1 {
		t.Fatal("stale owner")
	}
	request(player, PlayerPath)
	tick(9, 0, 0)
}

func TestStreamCapacity(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Stream = StreamBudget{LoadsPerTick: 4, MaxPatches: 8, MaxSampleBytes: 2 * 19 * 19 * 5, MaxRequests: 4}
	g := newRig(t, cfg, parts{physics: true})
	g.terrain(terrainID, small())
	m := g.mapOf()
	cell, ok := m.PatchCell(-.5, 32)
	if !ok || cell != (procedural.Cell{X: -1, Z: 2}) {
		t.Fatal(cell, ok)
	}
	owner := uuid.UUID{1}
	path := []procedural.Cell{cell, {X: 22}, {X: 23}}
	if err := m.RequestPatches(owner, Mission, path); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct {
		id    uuid.UUID
		p     StreamPriority
		cells []procedural.Cell
	}{
		{uuid.UUID{}, Mission, path}, {owner, 9, path}, {owner, Mission, []procedural.Cell{{Z: math.MaxInt32}}},
		{uuid.UUID{3}, Mission, path}, {owner, Mission, make([]procedural.Cell, 5)},
	} {
		if err := m.RequestPatches(bad.id, bad.p, bad.cells); err == nil {
			t.Fatal("invalid replacement", bad)
		}
	}
	g.tick()
	if s := m.Streaming(); s.Resident != 2 || s.Deferred != 1 || s.Queued != 0 || s.SampleBytes != cfg.Stream.MaxSampleBytes || len(g.cellsOf(16)) != 0 {
		t.Fatal(s)
	}
	if _, ok := m.Patch(cell); !ok {
		t.Fatal("lost valid request")
	}
	g.focus(focusID, 0, 0)
	g.tick()
	if s := m.Streaming(); !s.OverBudget || s.Required != 9 || s.Resident != 9 || s.Deferred != 3 || len(g.cellsOf(16)) != 9 {
		t.Fatal(s)
	}
	g.walk(focusID, 1600, 1600)
	g.tick()
	if !slices.Equal(g.cellsOf(16), square(100, 100, 1)) {
		t.Fatal("collision was deferred")
	}
	g.destroy(focusID)
	g.tick()
	if s := m.Streaming(); s.Resident != 2 || s.OverBudget || s.Deferred != 1 {
		t.Fatal(s)
	}
	g.edit().Seed++
	g.tick()
	if s := m.Streaming(); s.Resident != 0 || s.Owners != 0 {
		t.Fatal("requests survived new terrain", s)
	}
	g.destroy(terrainID)
	g.tick()
	if err := m.RequestPatches(owner, Mission, path); err == nil {
		t.Fatal("request without terrain")
	}
	cfg.Stream.LoadsPerTick = 0
	if NewPlugin(cfg).Build(nil) == nil {
		t.Fatal("invalid stream budget")
	}
}

func TestStreamSharing(t *testing.T) {
	g := newRig(t, DefaultConfig(), parts{physics: true, render: true})
	g.terrain(terrainID, small())
	g.focus(focusID, 0, 0)
	g.tick()
	g.settle()
	m := g.mapOf()
	centre := procedural.Cell{}
	drawn, ok := g.p.draw.window.Patch(centre)
	if v, found := m.Patch(centre); !ok || !found || v != drawn {
		t.Fatal("drawing rebuilt collision patch")
	}
	next := procedural.Cell{X: 2}
	drawn, ok = g.p.draw.window.Patch(next)
	if !ok {
		t.Fatal("no camera samples")
	}
	if err := m.RequestPatches(uuid.UUID{1}, RemoteCamera, []procedural.Cell{next, centre}); err != nil {
		t.Fatal(err)
	}
	g.tick()
	if v, ok := m.Patch(next); !ok || v != drawn || m.Streaming().Reused != 1 || m.Streaming().Generated != 9 {
		t.Fatal("stream rebuilt a visible patch", m.Streaming())
	}
	if n := testing.AllocsPerRun(30, g.tick); n != 0 {
		t.Fatal("idle allocations", n)
	}
}

func TestStreamOrder(t *testing.T) {
	run := func(workers int, reverse bool) []StreamStats {
		cfg := DefaultConfig()
		cfg.Workers = workers
		cfg.Stream.LoadsPerTick = 2
		g := newRig(t, cfg, parts{})
		g.terrain(terrainID, small())
		m := g.mapOf()
		first, second := []procedural.Cell{{X: 2}, {X: 3}, {X: 1}}, []procedural.Cell{{X: 4}, {X: 1}, {X: 5}}
		if reverse {
			first, second = second, first
		}
		for i, path := range [][]procedural.Cell{first, second} {
			if err := m.RequestPatches(uuid.UUID{byte(i + 1)}, Mission, path); err != nil {
				t.Fatal(err)
			}
		}
		var stats []StreamStats
		for _, xs := range [][]int32{{2, 4}, {1, 3}, {5}} {
			g.tick()
			for _, x := range xs {
				if _, ok := m.Patch(procedural.Cell{X: x}); !ok {
					t.Fatal("rank", x)
				}
			}
			stats = append(stats, m.Streaming())
		}
		return stats
	}
	if !slices.Equal(run(1, false), run(8, true)) {
		t.Fatal("order or worker dependency")
	}
}

func BenchmarkStream(b *testing.B) {
	for _, moving := range []bool{false, true} {
		name := "idle"
		if moving {
			name = "teleport"
		}
		b.Run(name, func(b *testing.B) {
			cfg := DefaultConfig()
			cfg.Stream.LoadsPerTick = 4
			g := newRig(b, cfg, parts{physics: true})
			g.terrain(terrainID, small())
			g.focus(focusID, 0, 0)
			m := g.mapOf()
			path := square(10, 0, 2)
			issue := func() {
				if err := m.RequestPatches(uuid.UUID{1}, RemoteCamera, path); err != nil {
					b.Fatal(err)
				}
			}
			issue()
			for range 8 {
				g.tick()
			}
			b.ReportAllocs()
			for b.Loop() {
				if moving {
					for i := range path {
						path[i].X = -path[i].X
					}
					issue()
				}
				g.tick()
			}
			s := m.Streaming()
			b.ReportMetric(float64(s.Queued), "queued")
			b.ReportMetric(float64(s.Loaded), "loads/tick")
			b.ReportMetric(float64(s.SampleBytes), "sample-bytes")
		})
	}
}
