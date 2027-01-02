package runtimeplay

import (
	"math"
	"runtime"
	"runtime/metrics"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/allocs"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
)

func TestRuntimeUsage(t *testing.T) {
	h := metrics.Float64Histogram{Buckets: []float64{0, 0.001, 0.005, math.Inf(1)}, Counts: []uint64{0, 0, 0}}
	if p99UpperNS(&h) != 0 {
		t.Fatal("empty histogram")
	}
	h.Counts = []uint64{99, 0, 1}
	if p99UpperNS(&h) != 1000000 {
		t.Fatal("nearest rank", p99UpperNS(&h))
	}
	h.Counts = []uint64{98, 0, 2}
	if p99UpperNS(&h) != 0 {
		t.Fatal("unbounded bucket")
	}
	u := ReadProcessUsage().Runtime
	if u.Version != runtime.Version() || u.Goroutines < 1 || u.Procs < 1 || u.AllocationTracking != allocs.Enabled {
		t.Fatal(u)
	}
	if strings.Contains(u.Version, "-trogon") && u.Locked == nil {
		t.Fatal("missing wakeup metrics")
	}
}

func TestEngineProfileAllocations(t *testing.T) {
	src := &testSystemSource{window: perf.SystemProfile{
		Diagnosis: perf.Diagnosis{Scene: "level"},
		Systems: []perf.SystemCost{
			{SystemTime: perf.SystemTime{Name: "slow", Total: 100}, AllocBytes: 1},
			{SystemTime: perf.SystemTime{Name: "fast", Total: 1}, AllocBytes: 100},
		},
	}}
	q := agent.PlayProfileParams{GroupBy: "system", Sort: "allocated"}
	p, err := EngineProfile(src, "level", "standalone_game", q, strings.Contains)
	if !allocs.Enabled {
		if err == nil || !strings.Contains(err.Error(), "trogonruntime") {
			t.Fatal("missing capability error", err)
		}
		return
	}
	if err != nil || len(p.Systems) != 2 || p.Systems[0].Name != "fast" || !p.Runtime.AllocationTracking {
		t.Fatal(p, err)
	}
}
