//go:build agentapi

package agentapi_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

// fakePerf is a diagnostics plugin's source, with an asset registry's
// counters beside it.
type fakePerf struct {
	core.BasePlugin
	mu     sync.Mutex
	stats  perf.Stats
	frames []perf.FrameStats
}

func (*fakePerf) ID() string { return "test.perf" }

func (f *fakePerf) Build(app *core.App) error {
	app.SetResource[perf.Source](f)
	app.SetResource[assets.Registry](pendingAssets{})
	app.SetResource[assets.VRAM](fakeVRAM{})
	return nil
}

func (f *fakePerf) Stats() perf.Stats {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stats
}

func (f *fakePerf) Frames(dst []perf.FrameStats) []perf.FrameStats { return append(dst, f.frames...) }

func (f *fakePerf) set(fn func(*perf.Stats)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(&f.stats)
}

type pendingAssets struct{ assets.Registry }

func (pendingAssets) Pending() int                        { return 3 }
func (pendingAssets) Subscribe(func(assets.Event)) func() { return func() {} }

type fakeVRAM struct{ assets.VRAM }

func (fakeVRAM) Stats() assets.VRAMStats { return assets.VRAMStats{Used: 1234} }

func TestPerfStats(t *testing.T) {
	f := &fakePerf{stats: perf.Stats{Frames: 9, Tick: 8, Hitches: 1, LastHitchReport: "/home/someone/secret/hitch-1.json", LastHitchTrace: "/home/someone/secret/hitch-1.trace"}}
	for i := range 9 {
		f.frames = append(f.frames, perf.FrameStats{Frame: uint64(i + 1), Period: time.Millisecond})
	}
	h := newHarness(t, agentapi.Config{}, f)
	a := h.session("a", tokenA)
	a.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	a.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: room()}, nil)
	c := h.session("reader", tokenR)
	var got agent.PerfStatsResult
	c.ok(agent.MethodPerfStats, nil, &got)
	if got.Stats.Frames != 9 || got.Stats.Tick != 8 || got.Frames != nil || got.SchemaEpoch == "" {
		t.Errorf("stats %+v", got)
	}
	if got.Stats.LastHitchReport != "hitch-1.json" || got.Stats.LastHitchTrace != "hitch-1.trace" {
		t.Errorf("the host's paths leak: %q %q", got.Stats.LastHitchReport, got.Stats.LastHitchTrace)
	}
	if e := got.Engine; e.Worlds != 1 || e.Entities != 6 || e.Texts != core.TextTableLen() || e.PendingLoads == nil || *e.PendingLoads != 3 || e.VRAM == nil || e.VRAM.Used != 1234 {
		t.Errorf("engine %+v", e)
	}
	c.ok(agent.MethodPerfStats, agent.PerfStatsParams{Frames: 2}, &got)
	if len(got.Frames) != 2 || got.Frames[0].Frame != 8 || got.Frames[1].Frame != 9 {
		t.Errorf("newest frames %+v", got.Frames)
	}
	c.fail(agent.MethodPerfStats, agent.PerfStatsParams{Frames: 301}, core.CodeInvalid)
	c.fail(agent.MethodPerfStats, agent.PerfStatsParams{Frames: -1}, core.CodeInvalid)
	c.fail(agent.MethodPerfStats, map[string]any{"bogus": 1}, core.CodeInvalid)
}

// TestPerfWithoutDiagnostics: a host with no source says so; it never
// answers zeros.
func TestPerfWithoutDiagnostics(t *testing.T) {
	c := newHarness(t, agentapi.Config{}).session("reader", tokenR)
	for _, m := range []string{agent.MethodPerfStats, agent.MethodPerfHitch} {
		if e := c.fail(m, nil, core.CodeNotFound); !strings.Contains(e.Message, "diagnostics") {
			t.Errorf("%s: %s", m, e.Message)
		}
	}
}

func TestPerfHitch(t *testing.T) {
	dir := t.TempDir()
	f := &fakePerf{}
	h := newHarness(t, agentapi.Config{Limits: agent.Limits{MaxResponseBytes: 12 << 10}}, f)
	c := h.session("reader", tokenR)
	c.fail(agent.MethodPerfHitch, nil, core.CodeNotFound) // no hitch yet

	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	report := []byte(`{"frame":7,"frames":[{"frame":6},{"frame":7}]}`)
	f.set(func(s *perf.Stats) { s.Hitches, s.LastHitchReport = 1, write("h1.json", report) })
	var got agent.PerfHitchResult
	c.ok(agent.MethodPerfHitch, nil, &got)
	if got.Name != "h1.json" || !bytes.Equal(got.Report, report) || got.TraceBytes != 0 || got.Trace != nil {
		t.Errorf("report %+v", got)
	}
	if e := c.fail(agent.MethodPerfHitch, agent.PerfHitchParams{Trace: true}, core.CodeNotFound); !strings.Contains(e.Message, "flight recorder") {
		t.Errorf("no trace: %s", e.Message)
	}

	// The trace comes in chunks that fit an answer.
	trace := bytes.Repeat([]byte("trace!\x00"), 4000)
	f.set(func(s *perf.Stats) { s.LastHitchTrace = write("h1.trace", trace) })
	var joined []byte
	prm := agent.PerfHitchParams{Trace: true}
	for n := 0; ; n++ {
		got = agent.PerfHitchResult{}
		c.ok(agent.MethodPerfHitch, prm, &got)
		if got.Report != nil || got.TraceBytes != int64(len(trace)) || got.Offset != prm.Offset || len(got.Trace) == 0 || n > 10 {
			t.Fatalf("chunk %d: %d bytes at %d of %d", n, len(got.Trace), got.Offset, got.TraceBytes)
		}
		joined = append(joined, got.Trace...)
		if got.NextOffset == 0 {
			break
		}
		prm.Offset, prm.Report, prm.Limit = got.NextOffset, got.Name, 5000
	}
	if !bytes.Equal(joined, trace) {
		t.Errorf("joined %d bytes, want %d", len(joined), len(trace))
	}
	got = agent.PerfHitchResult{}
	c.ok(agent.MethodPerfHitch, agent.PerfHitchParams{Trace: true, Offset: int64(len(trace))}, &got)
	if len(got.Trace) != 0 || got.NextOffset != 0 {
		t.Errorf("at the end: %+v", got)
	}
	c.fail(agent.MethodPerfHitch, agent.PerfHitchParams{Trace: true, Offset: int64(len(trace)) + 1}, core.CodeInvalid)
	c.fail(agent.MethodPerfHitch, agent.PerfHitchParams{Trace: true, Offset: -1}, core.CodeInvalid)
	c.fail(agent.MethodPerfHitch, agent.PerfHitchParams{Offset: 1}, core.CodeInvalid)
	c.fail(agent.MethodPerfHitch, map[string]any{"path": "/etc/passwd"}, core.CodeInvalid)

	// A newer hitch ends the paging; a name is compared, never opened.
	f.set(func(s *perf.Stats) { s.LastHitchReport, s.LastHitchTrace = write("h2.json", []byte("{")), "" })
	if e := c.fail(agent.MethodPerfHitch, prm, core.CodeConflict); !strings.Contains(e.Message, "h2.json") {
		t.Errorf("replaced: %s", e.Message)
	}
	c.fail(agent.MethodPerfHitch, agent.PerfHitchParams{Report: "../h1.json"}, core.CodeConflict)

	// Bad files are refused without their path.
	for name, tt := range map[string]struct {
		path string
		code core.ErrorCode
	}{
		"half written": {filepath.Join(dir, "h2.json"), core.CodeInternal},
		"too large":    {write("big.json", append(append([]byte(`"`), bytes.Repeat([]byte("x"), 9000)...), '"')), core.CodeQuota},
		"gone":         {filepath.Join(dir, "gone.json"), core.CodeNotFound},
		"a directory":  {dir, core.CodeInternal},
	} {
		f.set(func(s *perf.Stats) { s.LastHitchReport = tt.path })
		c = h.session("reader", tokenR) // a fresh circuit breaker
		if e := c.fail(agent.MethodPerfHitch, nil, tt.code); strings.Contains(e.Message, filepath.Dir(dir)) {
			t.Errorf("%s: the path leaks: %s", name, e.Message)
		}
	}
	f.set(func(s *perf.Stats) { s.LastHitchReport, s.LastHitchTrace = write("h3.json", report), dir+"/gone.trace" })
	c.fail(agent.MethodPerfHitch, agent.PerfHitchParams{Trace: true}, core.CodeNotFound)
	c.ok(agent.MethodPerfHitch, nil, nil) // the report stands without it
}
