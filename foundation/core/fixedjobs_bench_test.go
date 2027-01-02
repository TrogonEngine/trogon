package core_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// BenchmarkFixedJobs submits jobs jobs a tick, each due three ticks later,
// and joins every tick: the steady state of a path-finding queue.
func BenchmarkFixedJobs(b *testing.B) {
	const jobs = 16
	group := core.NewTaskGroup(context.Background(), "bench", nil)
	defer func() { _ = group.Shutdown(0) }()
	q := core.NewFixedJobs[int](group, func() uint64 { return 1 }, func(uuid.UUID) bool { return true })
	work := func(context.Context) (int, error) { return 1, nil }
	deliver := func(uuid.UUID, int, error) {}
	var tick uint64
	for b.Loop() {
		tick++
		for range jobs {
			if err := q.Async("path", uuid.UUID{1}, tick, 3, work); err != nil {
				b.Fatal(err)
			}
		}
		if err := q.Join(tick, deliver); err != nil {
			b.Fatal(err)
		}
	}
}
