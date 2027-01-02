package runtimeplay

import (
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

type testSystemSource struct {
	perf.Source
	window perf.SystemProfile
}

func (s *testSystemSource) SystemProfile() *perf.SystemProfile {
	w := s.window
	w.Frames, w.Systems = slices.Clone(w.Frames), slices.Clone(w.Systems)
	return &w
}
func TestEngineProfilePages(t *testing.T) {
	a := perf.SystemTime{Name: "cpu", Plugin: "math", Total: 3}
	b := perf.SystemTime{Name: "physics", Plugin: "scene", Total: 2}
	src := &testSystemSource{window: perf.SystemProfile{
		Diagnosis: perf.Diagnosis{Scene: "cave", Frames: 2, WorstFrame: 1},
		Systems:   []perf.SystemCost{{SystemTime: a, Peak: 1, OnWorst: 1}, {SystemTime: b, Peak: 2, OnWorst: 2, PerFrame: perf.Distribution{P95: 2, P99: 2}}},
		Frames:    []perf.FrameWork{{Frame: 1, Work: 5, Top: b}, {Frame: 2, Work: 1, Bytes: 12, Top: a, Period: 9}},
	}}
	read := func(q agent.PlayProfileParams) (EnginePage, error) {
		return EngineProfile(src, "cave", "shared_play", q, func(q, text string) bool { return strings.Contains(text, q) })
	}
	for _, sort := range []string{"p95", "p99", "peak", "worst"} {
		q := agent.PlayProfileParams{GroupBy: "system", Sort: sort, Limit: 1}
		page, err := read(q)
		if err != nil || page.Matches != 2 || page.Next != 1 || page.Systems[0].Name != b.Name {
			t.Fatal(sort, page, err)
		}
		q.Offset = 1
		if p, err := read(q); err != nil || p.Next != 0 || p.Systems[0].Name != a.Name {
			t.Fatal(p, err)
		}
	}
	for sort, want := range map[string]uint64{"latest": 2, "work": 1, "period": 2, "alloc": 2} {
		page, err := read(agent.PlayProfileParams{GroupBy: "frame", Sort: sort})
		if err != nil || page.Frames[0].Frame != want {
			t.Fatal(sort, err)
		}
	}
	if p, err := read(agent.PlayProfileParams{GroupBy: "frame", Query: "math"}); err != nil || p.Matches != 1 || p.Frames[0].Frame != 2 {
		t.Fatal(p, err)
	}
	for _, q := range []agent.PlayProfileParams{{GroupBy: "system", SampleTicks: 1}, {GroupBy: "frame", BaselineID: "capture"}, {GroupBy: "system", Object: "1"}, {GroupBy: "system", Sort: "logic"}, {GroupBy: "frame", Sort: "ram"}} {
		if _, err := read(q); err == nil {
			t.Fatal(q)
		}
	}
	src.window.Diagnosis.Scene = "elsewhere"
	if _, err := read(agent.PlayProfileParams{GroupBy: "system"}); err == nil {
		t.Fatal("stale scene")
	}
}
