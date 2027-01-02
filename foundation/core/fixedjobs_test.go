package core_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
)

// jobsFixture is a FixedJobs queue with an epoch and a set of live owners
// the test controls. Every test runs in a synctest bubble, so a worker left
// running at the end fails the test.
type jobsFixture struct {
	t     *testing.T
	group *core.TaskGroup
	epoch uint64
	dead  map[uuid.UUID]bool
	q     *core.FixedJobs[int]
}

func newJobsFixture(t *testing.T) *jobsFixture {
	t.Helper()
	f := &jobsFixture{t: t, epoch: 1, dead: map[uuid.UUID]bool{}}
	f.group = core.NewTaskGroup(t.Context(), "jobs", nil)
	t.Cleanup(func() { _ = f.group.Shutdown(0) })
	f.q = core.NewFixedJobs[int](f.group,
		func() uint64 { return f.epoch },
		func(id uuid.UUID) bool { return !f.dead[id] })
	return f
}

func (f *jobsFixture) async(name string, owner uuid.UUID, tick, k uint64, work func(context.Context) (int, error)) {
	f.t.Helper()
	if err := f.q.Async(name, owner, tick, k, work); err != nil {
		f.t.Fatalf("Async(%s): %v", name, err)
	}
}

// jobDelivery is one deliver callback, recorded.
type jobDelivery struct {
	owner uuid.UUID
	v     int
	err   error
}

func (f *jobsFixture) join(tick uint64) []jobDelivery {
	f.t.Helper()
	var got []jobDelivery
	if err := f.q.Join(tick, func(o uuid.UUID, v int, err error) { got = append(got, jobDelivery{o, v, err}) }); err != nil {
		f.t.Fatalf("Join(%d): %v", tick, err)
	}
	return got
}

func jobResult(v int) func(context.Context) (int, error) {
	return func(context.Context) (int, error) { return v, nil }
}

func jobValues(ds []jobDelivery) []int {
	out := make([]int, len(ds))
	for i, d := range ds {
		out[i] = d.v
	}
	return out
}

func TestFixedJobsAsyncRejectsInvalidJobs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobsFixture(t)
		f.dead[uuid.UUID{9}] = true
		ok := jobResult(1)
		for _, c := range []struct {
			name, job string
			owner     uuid.UUID
			tick, k   uint64
			work      func(context.Context) (int, error)
		}{
			{"zero delay", "a", uuid.UUID{1}, 5, 0, ok},
			{"join tick overflows", "a", uuid.UUID{1}, math.MaxUint64, 1, ok},
			{"delay overflows", "a", uuid.UUID{1}, 2, math.MaxUint64, ok},
			{"no name", "", uuid.UUID{1}, 5, 1, ok},
			{"no work", "a", uuid.UUID{1}, 5, 1, nil},
			{"dead owner", "a", uuid.UUID{9}, 5, 1, ok},
		} {
			if err := f.q.Async(c.job, c.owner, c.tick, c.k, c.work); err == nil {
				t.Errorf("%s: Async accepted the job", c.name)
			}
		}
		if f.q.Len() != 0 {
			t.Fatalf("rejected jobs queued: Len = %d", f.q.Len())
		}
		// The largest join tick that fits is accepted.
		f.async("edge", uuid.UUID{1}, math.MaxUint64-1, 1, ok)
		if f.q.Len() != 1 {
			t.Fatalf("Len = %d, want 1", f.q.Len())
		}
	})
}

func TestFixedJobsAsyncOnClosedGroup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobsFixture(t)
		if err := f.group.Shutdown(0); err != nil {
			t.Fatal(err)
		}
		err := f.q.Async("late", uuid.UUID{1}, 1, 1, jobResult(1))
		if !errors.Is(err, core.ErrTaskGroupClosed) {
			t.Fatalf("Async on a closed group = %v, want ErrTaskGroupClosed", err)
		}
		if f.q.Len() != 0 {
			t.Fatal("a job that never started was queued")
		}
		if got := f.join(2); len(got) != 0 {
			t.Fatalf("delivered %v", got)
		}
	})
}

// Results arrive exactly at their join tick, in request order, whatever
// order the workers finish in.
func TestFixedJobsDeliversInRequestOrderAtJoinTick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobsFixture(t)
		// Job i finishes after (10-i) ms: the last submitted finishes first.
		for i, k := range []uint64{2, 1, 2, 3, 2, 1} {
			delay := time.Duration(10-i) * time.Millisecond
			f.async(fmt.Sprint("job", i), uuid.UUID{byte(i + 1)}, 10, k, func(context.Context) (int, error) {
				time.Sleep(delay)
				return i, nil
			})
		}
		if got := f.join(10); len(got) != 0 {
			t.Fatalf("delivered before any join tick: %v", got)
		}
		want := map[uint64][]int{11: {1, 5}, 12: {0, 2, 4}, 13: {3}}
		for tick := uint64(11); tick <= 13; tick++ {
			got := f.join(tick)
			if !slices.Equal(jobValues(got), want[tick]) {
				t.Fatalf("tick %d delivered %v, want %v", tick, jobValues(got), want[tick])
			}
			for _, d := range got {
				if d.owner != (uuid.UUID{byte(d.v + 1)}) || d.err != nil {
					t.Fatalf("tick %d: jobDelivery %+v", tick, d)
				}
			}
		}
		if f.q.Len() != 0 {
			t.Fatalf("Len = %d after the last join", f.q.Len())
		}
		if got := f.join(14); len(got) != 0 {
			t.Fatalf("delivered twice: %v", got)
		}
	})
}

// The same submissions give the same deliveries whatever the scheduling:
// the queue's promise to a lockstep simulation.
func TestFixedJobsDeterministicUnderRandomFinishOrder(t *testing.T) {
	run := func(seed uint64) []jobDelivery {
		var out []jobDelivery
		group := core.NewTaskGroup(context.Background(), "det", nil)
		defer func() { _ = group.Shutdown(0) }()
		q := core.NewFixedJobs[int](group, func() uint64 { return 1 }, func(uuid.UUID) bool { return true })
		rng := rand.New(rand.NewPCG(seed, seed))
		for tick := uint64(1); tick <= 40; tick++ {
			for i := range 8 {
				spin := rng.IntN(2000)
				v := int(tick)*100 + i
				if err := q.Async("p", uuid.UUID{byte(i)}, tick, uint64(1+i%3), func(context.Context) (int, error) {
					s := 0
					for j := range spin {
						s += j
					}
					_ = s
					return v, nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			if err := q.Join(tick, func(o uuid.UUID, v int, err error) { out = append(out, jobDelivery{o, v, err}) }); err != nil {
				t.Fatal(err)
			}
		}
		for tick := uint64(41); q.Len() > 0; tick++ {
			if err := q.Join(tick, func(o uuid.UUID, v int, err error) { out = append(out, jobDelivery{o, v, err}) }); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	want := run(1)
	if len(want) != 40*8 {
		t.Fatalf("delivered %d results, want %d", len(want), 40*8)
	}
	for seed := uint64(2); seed < 6; seed++ {
		if got := run(seed); !slices.Equal(got, want) {
			t.Fatalf("seed %d delivered a different sequence", seed)
		}
	}
}

// Join blocks on a worker that is late and reports the wait.
func TestFixedJobsJoinWaitsAndReportsStall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobsFixture(t)
		type stall struct {
			name    string
			tick    uint64
			elapsed time.Duration
		}
		var stalls []stall
		f.q.OnStall = func(name string, tick uint64, elapsed time.Duration) {
			stalls = append(stalls, stall{name, tick, elapsed})
		}
		f.async("fast", uuid.UUID{1}, 1, 1, jobResult(1))
		f.async("slow", uuid.UUID{2}, 1, 1, func(context.Context) (int, error) {
			time.Sleep(50 * time.Millisecond)
			return 2, nil
		})
		synctest.Wait() // fast has returned; slow sleeps
		got := f.join(2)
		if !slices.Equal(jobValues(got), []int{1, 2}) {
			t.Fatalf("delivered %v", jobValues(got))
		}
		if !slices.Equal(stalls, []stall{{"slow", 2, 50 * time.Millisecond}}) {
			t.Fatalf("stalls = %+v", stalls)
		}

		// Without OnStall a late worker is still waited for.
		f.q.OnStall = nil
		f.async("slow", uuid.UUID{2}, 2, 1, func(context.Context) (int, error) {
			time.Sleep(time.Millisecond)
			return 3, nil
		})
		if got := f.join(3); !slices.Equal(jobValues(got), []int{3}) {
			t.Fatalf("delivered %v", jobValues(got))
		}
	})
}

func TestFixedJobsOnStallInvalidatesResult(t *testing.T) {
	owner := uuid.UUID{1}
	for _, tc := range []struct {
		name       string
		invalidate func(*jobsFixture)
		want       []int
	}{
		{"dead owner", func(f *jobsFixture) { f.dead[owner] = true }, []int{2}},
		{"new epoch", func(f *jobsFixture) { f.epoch++ }, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newJobsFixture(t)
				f.q.OnStall = func(string, uint64, time.Duration) { tc.invalidate(f) }
				f.async("slow", owner, 1, 1, func(context.Context) (int, error) {
					time.Sleep(time.Millisecond)
					return 1, nil
				})
				f.async("other", uuid.UUID{2}, 1, 1, jobResult(2))
				synctest.Wait()
				if got := jobValues(f.join(2)); !slices.Equal(got, tc.want) {
					t.Fatalf("delivered %v after OnStall, want %v", got, tc.want)
				}
			})
		})
	}
}

func TestFixedJobsMissedJoinTick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobsFixture(t)
		f.async("path", uuid.UUID{1}, 1, 2, jobResult(1)) // due at 3
		err := f.q.Join(4, func(uuid.UUID, int, error) { t.Fatal("delivered after its tick") })
		if err == nil || !strings.Contains(err.Error(), "missed join tick 3") || !strings.Contains(err.Error(), "path") {
			t.Fatalf("Join past the tick = %v", err)
		}
		if f.q.Len() != 1 {
			t.Fatal("a failed Join changed the queue")
		}
		// The job still arrives at its own tick.
		if got := f.join(3); !slices.Equal(jobValues(got), []int{1}) {
			t.Fatalf("delivered %v", jobValues(got))
		}

		// A missed tick is no error once the owner is gone or the epoch
		// moved on: that work is dropped.
		f.async("dead", uuid.UUID{2}, 3, 1, jobResult(2))
		f.async("stale", uuid.UUID{3}, 3, 1, jobResult(3))
		f.dead[uuid.UUID{2}] = true
		f.epoch++
		f.async("fresh", uuid.UUID{3}, 9, 1, jobResult(4))
		if got := f.join(9); len(got) != 0 {
			t.Fatalf("delivered %v", got)
		}
		if f.q.Len() != 1 {
			t.Fatalf("Len = %d, want only the fresh job", f.q.Len())
		}
		if got := f.join(10); !slices.Equal(jobValues(got), []int{4}) {
			t.Fatalf("delivered %v", jobValues(got))
		}
	})
}

// A requester destroyed before the join tick, or a world restored to a new
// epoch, gets no callback, and the queue forgets the job.
func TestFixedJobsDropsDeadOwnersAndStaleEpochs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobsFixture(t)
		f.async("a", uuid.UUID{1}, 1, 2, jobResult(1))
		f.async("b", uuid.UUID{2}, 1, 2, jobResult(2))
		f.async("c", uuid.UUID{3}, 1, 5, jobResult(3))
		f.dead[uuid.UUID{1}] = true
		if got := f.join(3); !slices.Equal(jobValues(got), []int{2}) {
			t.Fatalf("delivered %v", jobValues(got))
		}
		if f.q.Len() != 1 {
			t.Fatalf("Len = %d, want 1", f.q.Len())
		}
		f.epoch++
		if got := f.join(6); len(got) != 0 {
			t.Fatalf("stale epoch delivered %v", got)
		}
		if f.q.Len() != 0 {
			t.Fatalf("stale job kept: Len = %d", f.q.Len())
		}
	})
}

// Callbacks run on the owner thread and may submit work, destroy other
// requesters, change the epoch or join again.
func TestFixedJobsCallbacks(t *testing.T) {
	t.Run("submit", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := newJobsFixture(t)
			f.async("a", uuid.UUID{1}, 1, 1, jobResult(1))
			f.async("b", uuid.UUID{2}, 1, 2, jobResult(2))
			var lens []int
			err := f.q.Join(2, func(o uuid.UUID, v int, _ error) {
				lens = append(lens, f.q.Len()) // only outstanding work
				f.async("again", o, 2, 1, jobResult(v+10))
				lens = append(lens, f.q.Len())
			})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(lens, []int{1, 2}) {
				t.Fatalf("Len inside the callback = %v, want [1 2]", lens)
			}
			if got := f.join(3); !slices.Equal(jobValues(got), []int{2, 11}) {
				t.Fatalf("delivered %v, want [2 11]", jobValues(got))
			}
		})
	})
	t.Run("destroy", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := newJobsFixture(t)
			for i := range 3 {
				f.async("j", uuid.UUID{byte(i + 1)}, 1, 1, jobResult(i))
			}
			var got []int
			if err := f.q.Join(2, func(_ uuid.UUID, v int, _ error) {
				got = append(got, v)
				f.dead[uuid.UUID{2}] = true
			}); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, []int{0, 2}) {
				t.Fatalf("delivered %v, want [0 2]", got)
			}
		})
	})
	t.Run("new epoch", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := newJobsFixture(t)
			for i := range 3 {
				f.async("j", uuid.UUID{byte(i + 1)}, 1, 1, jobResult(i))
			}
			f.async("later", uuid.UUID{4}, 1, 2, jobResult(3))
			var got []int
			if err := f.q.Join(2, func(_ uuid.UUID, v int, _ error) {
				got = append(got, v)
				f.epoch++
			}); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, []int{0}) {
				t.Fatalf("delivered %v, want [0]", got)
			}
			if got := f.join(3); len(got) != 0 {
				t.Fatalf("old epoch delivered %v", got)
			}
		})
	})
	t.Run("join again", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			f := newJobsFixture(t)
			f.async("a", uuid.UUID{1}, 1, 1, jobResult(1))
			f.async("b", uuid.UUID{2}, 1, 1, jobResult(2))
			f.async("c", uuid.UUID{3}, 1, 2, jobResult(3))
			var outer, inner []int
			nested := false
			if err := f.q.Join(2, func(_ uuid.UUID, v int, _ error) {
				outer = append(outer, v)
				if nested {
					return
				}
				nested = true
				if err := f.q.Join(2, func(_ uuid.UUID, v int, _ error) { inner = append(inner, v) }); err != nil {
					t.Fatal(err)
				}
			}); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(outer, []int{1, 2}) || len(inner) != 0 {
				t.Fatalf("outer %v inner %v: a job was delivered twice or lost", outer, inner)
			}
			if got := f.join(3); !slices.Equal(jobValues(got), []int{3}) {
				t.Fatalf("delivered %v", jobValues(got))
			}
		})
	})
}

// A worker's error is delivered as is; a worker that panics delivers the
// zero value with an error, and the group records the panic.
func TestFixedJobsWorkerErrorAndPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var failures []*core.TaskError
		group := core.NewTaskGroup(t.Context(), "jobs", func(te *core.TaskError) { failures = append(failures, te) })
		q := core.NewFixedJobs[int](group, func() uint64 { return 1 }, func(uuid.UUID) bool { return true })
		boom := errors.New("no path")
		for _, c := range []struct {
			name string
			work func(context.Context) (int, error)
		}{
			{"err", func(context.Context) (int, error) { return 7, boom }},
			{"panic", func(context.Context) (int, error) { panic("worker blew up") }},
			{"ok", jobResult(9)},
		} {
			if err := q.Async(c.name, uuid.UUID{1}, 1, 1, c.work); err != nil {
				t.Fatal(err)
			}
		}
		var got []jobDelivery
		if err := q.Join(2, func(o uuid.UUID, v int, err error) { got = append(got, jobDelivery{o, v, err}) }); err != nil {
			t.Fatal(err)
		}
		if len(got) != 3 {
			t.Fatalf("delivered %d results, want 3", len(got))
		}
		if got[0].v != 7 || !errors.Is(got[0].err, boom) {
			t.Errorf("error job delivered %+v", got[0])
		}
		if got[1].v != 0 || got[1].err == nil || !strings.Contains(got[1].err.Error(), `worker "panic" did not return`) {
			t.Errorf("panicking job delivered %+v", got[1])
		}
		if got[2].v != 9 || got[2].err != nil {
			t.Errorf("ok job delivered %+v", got[2])
		}
		err := group.Shutdown(0)
		var pe *core.PanicError
		if !errors.As(err, &pe) || pe.Value != "worker blew up" || pe.Error() != "panic: worker blew up" || len(pe.Stack) == 0 {
			t.Fatalf("Shutdown = %v, want the recorded panic", err)
		}
		if len(failures) != 1 || failures[0].Task != "panic" {
			t.Fatalf("onFailure got %v", failures)
		}
	})
}

// A cancelled group still finishes the queue: each job reports the
// cancellation at its own tick.
func TestFixedJobsCancelledGroup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobsFixture(t)
		f.async("wait", uuid.UUID{1}, 1, 1, func(ctx context.Context) (int, error) {
			<-ctx.Done()
			return 0, ctx.Err()
		})
		synctest.Wait()
		if err := f.group.Shutdown(0); err != nil {
			t.Fatal(err)
		}
		got := f.join(2)
		if len(got) != 1 || !errors.Is(got[0].err, context.Canceled) {
			t.Fatalf("delivered %+v, want a cancellation", got)
		}
	})
}

// Capture waits for live work and snapshots it; the restore puts those
// results back, re-stamped with the new epoch, without running the work
// again, and drops everything submitted since.
func TestFixedJobsCaptureRestore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobsFixture(t)
		var runs atomic.Int32
		counted := func(v int, d time.Duration) func(context.Context) (int, error) {
			return func(context.Context) (int, error) {
				runs.Add(1)
				time.Sleep(d)
				return v, nil
			}
		}
		f.async("a", uuid.UUID{1}, 1, 2, counted(1, 10*time.Millisecond)) // due 3
		f.async("b", uuid.UUID{2}, 1, 4, counted(2, 30*time.Millisecond)) // due 5
		f.async("gone", uuid.UUID{3}, 1, 2, counted(3, 0))
		f.dead[uuid.UUID{3}] = true

		start := time.Now()
		restore, err := f.q.Capture()
		if err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(start); waited != 30*time.Millisecond {
			t.Fatalf("Capture waited %v, want the slowest live job (30ms)", waited)
		}
		if f.q.Len() != 3 {
			t.Fatalf("Capture changed the queue: Len = %d", f.q.Len())
		}

		// Play on: deliver a, submit more work.
		if got := f.join(3); !slices.Equal(jobValues(got), []int{1}) {
			t.Fatalf("delivered %v", jobValues(got))
		}
		f.async("after", uuid.UUID{2}, 3, 1, counted(4, 0))

		// Roll back: the world starts a new epoch, then the restore runs.
		for range 2 { // a checkpoint can be restored more than once
			f.epoch++
			if err := restore(); err != nil {
				t.Fatal(err)
			}
			if f.q.Len() != 2 {
				t.Fatalf("Len after restore = %d, want 2 (a, b)", f.q.Len())
			}
			synctest.Wait() // for the job "after", which may not have started yet
			before := runs.Load()
			if got := f.join(3); !slices.Equal(jobValues(got), []int{1}) {
				t.Fatalf("restored tick 3 delivered %v", jobValues(got))
			}
			if got := f.join(4); len(got) != 0 {
				t.Fatalf("restored tick 4 delivered %v (work submitted after the capture)", got)
			}
			if got := f.join(5); !slices.Equal(jobValues(got), []int{2}) {
				t.Fatalf("restored tick 5 delivered %v", jobValues(got))
			}
			if runs.Load() != before {
				t.Fatal("a restored job ran its work again")
			}
		}
	})
}

// Capture skips work from an older epoch and does not wait for it.
func TestFixedJobsCaptureSkipsStaleWork(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newJobsFixture(t)
		release := make(chan struct{})
		f.async("old", uuid.UUID{1}, 1, 1, func(context.Context) (int, error) { <-release; return 1, nil })
		f.epoch++
		restore, err := f.q.Capture() // would deadlock if it waited for old
		if err != nil {
			t.Fatal(err)
		}
		close(release)
		f.epoch++
		if err := restore(); err != nil {
			t.Fatal(err)
		}
		if f.q.Len() != 0 {
			t.Fatalf("Len = %d, want 0", f.q.Len())
		}
		if got := f.join(2); len(got) != 0 {
			t.Fatalf("delivered %v", got)
		}
	})
}

// The owner joins while many workers finish on their own goroutines. Run
// with -race: the result a worker writes must be visible to the owner.
func TestFixedJobsConcurrentWorkers(t *testing.T) {
	group := core.NewTaskGroup(t.Context(), "race", nil)
	defer func() {
		if err := group.Shutdown(0); err != nil {
			t.Error(err)
		}
	}()
	q := core.NewFixedJobs[[]int](group, func() uint64 { return 1 }, func(uuid.UUID) bool { return true })
	var stalls atomic.Int32
	q.OnStall = func(string, uint64, time.Duration) { stalls.Add(1) }
	const ticks, perTick = 50, 16
	next := 0
	for tick := uint64(1); tick <= ticks+2; tick++ {
		if tick <= ticks {
			for i := range perTick {
				if err := q.Async("w", uuid.UUID{byte(i)}, tick, uint64(1+i%2), func(ctx context.Context) ([]int, error) {
					out := make([]int, 64)
					for j := range out {
						out[j] = int(tick)*perTick + i + j
					}
					return out, nil
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := q.Join(tick, func(_ uuid.UUID, v []int, err error) {
			if err != nil || len(v) != 64 || v[63]-v[0] != 63 {
				t.Errorf("tick %d: bad result %v %v", tick, len(v), err)
			}
			next++
		}); err != nil {
			t.Fatal(err)
		}
	}
	if next != ticks*perTick || q.Len() != 0 {
		t.Fatalf("delivered %d of %d, %d left", next, ticks*perTick, q.Len())
	}
}
