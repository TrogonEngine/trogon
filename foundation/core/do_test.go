package core_test

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// The tests that involve waiting run inside a synctest bubble: time is
// virtual, synctest.Wait says when every other goroutine has blocked, and a
// goroutine still waiting in Do at the end fails the test.

// TestDoQueueRunsInEnqueueOrder is the FIFO gate: posted and waited thunks
// share one queue and run in the order they arrived.
func TestDoQueueRunsInEnqueueOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := core.NewDoQueue(64)
		var order []int
		var wg sync.WaitGroup
		for i := range 30 {
			if i%3 == 1 {
				wg.Go(func() {
					if err := q.Do(t.Context(), func() error { order = append(order, i); return nil }); err != nil {
						t.Errorf("Do %d: %v", i, err)
					}
				})
				synctest.Wait() // the caller is now queued and waiting
				continue
			}
			if err := q.Post(func() { order = append(order, i) }); err != nil {
				t.Fatalf("Post %d: %v", i, err)
			}
		}
		if len(order) != 0 {
			t.Fatalf("%d thunks ran before Drain", len(order))
		}
		if q.Len() != 30 {
			t.Fatalf("Len = %d, want 30", q.Len())
		}

		if ran := q.Drain(0); ran != 30 {
			t.Fatalf("Drain ran %d thunks, want 30", ran)
		}
		wg.Wait()
		want := make([]int, 30)
		for i := range want {
			want[i] = i
		}
		if !slices.Equal(order, want) {
			t.Fatalf("thunks ran in order %v, want enqueue order", order)
		}
		if q.Len() != 0 || q.Drain(0) != 0 {
			t.Fatal("the queue is not empty after a full drain")
		}
	})
}

func TestDoQueueDoReturnsTheThunksResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := core.NewDoQueue(0)
		errRefused := errors.New("refused")

		var answer int
		var errs [2]error
		var wg sync.WaitGroup
		wg.Go(func() {
			errs[0] = q.Do(t.Context(), func() error { answer = 42; return nil })
		})
		synctest.Wait()
		wg.Go(func() {
			errs[1] = q.Do(t.Context(), func() error { return errRefused })
		})
		synctest.Wait()
		if answer != 0 {
			t.Fatal("the thunk ran before the frame loop drained the queue")
		}

		q.Drain(0)
		wg.Wait()
		if errs[0] != nil || answer != 42 {
			t.Fatalf("Do = %v with answer %d, want nil and 42", errs[0], answer)
		}
		if errs[1] != errRefused {
			t.Fatalf("Do = %v, want the thunk's own error", errs[1])
		}
	})
}

// TestDoQueueOverflow checks the overflow policy: a full queue rejects the
// new thunk with an error, at once, and counts it.
func TestDoQueueOverflow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := core.NewDoQueue(2)
		var ran []string
		post := func(name string) error { return q.Post(func() { ran = append(ran, name) }) }

		if err := errors.Join(post("a"), post("b")); err != nil {
			t.Fatal(err)
		}
		if err := post("c"); !errors.Is(err, core.ErrDoQueueFull) {
			t.Fatalf("Post on a full queue = %v, want ErrDoQueueFull", err)
		}
		// Do does not wait for room either: no other goroutine exists that
		// could unblock it, so a blocking Do would deadlock the bubble.
		err := q.Do(t.Context(), func() error { ran = append(ran, "d"); return nil })
		if !errors.Is(err, core.ErrDoQueueFull) {
			t.Fatalf("Do on a full queue = %v, want ErrDoQueueFull", err)
		}
		if q.Dropped() != 2 {
			t.Fatalf("Dropped = %d, want 2", q.Dropped())
		}

		q.Drain(0)
		if err := post("e"); err != nil {
			t.Fatalf("Post after the drain made room: %v", err)
		}
		q.Drain(0)
		if !slices.Equal(ran, []string{"a", "b", "e"}) {
			t.Fatalf("ran %v; rejected thunks must never run", ran)
		}
	})
}

func TestDoQueueClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := core.NewDoQueue(8)
		var ran atomic.Int32
		if err := q.Post(func() { ran.Add(1) }); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var waiterErr error
		wg.Go(func() {
			waiterErr = q.Do(t.Context(), func() error { ran.Add(1); return nil })
		})
		synctest.Wait()

		q.Close()
		wg.Wait()
		if !errors.Is(waiterErr, core.ErrDoQueueClosed) {
			t.Fatalf("a waiting Do got %v when the queue closed, want ErrDoQueueClosed", waiterErr)
		}
		if err := q.Post(func() { ran.Add(1) }); !errors.Is(err, core.ErrDoQueueClosed) {
			t.Fatalf("Post after Close = %v, want ErrDoQueueClosed", err)
		}
		if err := q.Do(t.Context(), func() error { ran.Add(1); return nil }); !errors.Is(err, core.ErrDoQueueClosed) {
			t.Fatalf("Do after Close = %v, want ErrDoQueueClosed", err)
		}
		q.Close() // harmless
		if n := q.Drain(0); n != 0 || ran.Load() != 0 {
			t.Fatalf("after Close, Drain ran %d thunks and %d ran in total; want none", n, ran.Load())
		}
	})
}

func TestDoQueueContextCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := core.NewDoQueue(8)

		// Already cancelled: nothing is queued.
		dead, cancel := context.WithCancel(t.Context())
		cancel()
		if err := q.Do(dead, func() error { t.Error("ran with a dead context"); return nil }); !errors.Is(err, context.Canceled) {
			t.Fatalf("Do with a cancelled context = %v", err)
		}
		if q.Len() != 0 {
			t.Fatal("a Do with a cancelled context left a thunk in the queue")
		}

		// A deadline passes while the thunk waits: Do returns then, and the
		// thunk is never run, however late the next drain comes.
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		start := time.Now()
		err := q.Do(ctx, func() error { t.Error("a thunk ran after its Do gave up"); return nil })
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 5*time.Second {
			t.Fatalf("Do = %v after %v, want DeadlineExceeded after 5s", err, time.Since(start))
		}
		if ran := q.Drain(0); ran != 0 {
			t.Fatalf("Drain ran %d thunks, want 0: the only one was cancelled", ran)
		}

		// Cancelled while the thunk runs: Do waits for it and returns its
		// result, so the thunk never outlives the call.
		ctx2, cancel2 := context.WithCancel(t.Context())
		errResult := errors.New("result")
		var finished atomic.Bool
		var wg sync.WaitGroup
		var got error
		var finishedAtReturn bool
		wg.Go(func() {
			got = q.Do(ctx2, func() error {
				cancel2()
				time.Sleep(time.Second)
				finished.Store(true)
				return errResult
			})
			finishedAtReturn = finished.Load()
		})
		synctest.Wait()
		q.Drain(0)
		wg.Wait()
		if got != errResult || !finishedAtReturn {
			t.Fatalf("Do = %v with the thunk finished = %v; want the thunk's result after it finished", got, finishedAtReturn)
		}
	})
}

// TestDoQueueDrainBudget checks the time budget: Drain stops after the thunk
// that uses the budget up, always runs at least one, and leaves the rest at
// the front in order.
func TestDoQueueDrainBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := core.NewDoQueue(8)
		var order []int
		for i := range 6 {
			q.Post(func() {
				time.Sleep(10 * time.Millisecond)
				order = append(order, i)
			})
		}
		if ran := q.Drain(25 * time.Millisecond); ran != 3 {
			t.Fatalf("Drain(25ms) ran %d thunks of 10ms each, want 3", ran)
		}
		if ran := q.Drain(time.Nanosecond); ran != 1 {
			t.Fatalf("Drain(1ns) ran %d thunks, want exactly 1", ran)
		}
		if q.Len() != 2 {
			t.Fatalf("Len = %d, want the 2 left over", q.Len())
		}
		if ran := q.Drain(0); ran != 2 {
			t.Fatalf("Drain(0) ran %d thunks, want the 2 left over", ran)
		}
		if !slices.Equal(order, []int{0, 1, 2, 3, 4, 5}) {
			t.Fatalf("order = %v", order)
		}
	})
}

// TestDoQueueDrainRunsOnlyWhatWasQueued: a thunk that enqueues another
// cannot keep the frame loop in Drain.
func TestDoQueueDrainRunsOnlyWhatWasQueued(t *testing.T) {
	q := core.NewDoQueue(8)
	var runs int
	var again func()
	again = func() {
		runs++
		if err := q.Post(again); err != nil {
			t.Errorf("Post from a thunk: %v", err)
		}
	}
	q.Post(again)
	for frame := 1; frame <= 3; frame++ {
		if ran := q.Drain(0); ran != 1 || runs != frame {
			t.Fatalf("frame %d: Drain ran %d thunks (%d in total), want 1 per frame", frame, ran, runs)
		}
	}
}

// drainPanic calls Drain and returns what it panicked with.
func drainPanic(q *core.DoQueue) (r any) {
	defer func() { r = recover() }()
	q.Drain(0)
	return nil
}

// TestDoQueueThunkPanic checks the panic policy: the panic reaches the frame
// loop with its original value, the waiter gets a PanicError, and the queue
// stays consistent.
func TestDoQueueThunkPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := core.NewDoQueue(8)
		errBroken := errors.New("broken invariant")

		var wg sync.WaitGroup
		var waiterErr error
		wg.Go(func() {
			waiterErr = q.Do(t.Context(), func() error { panic(errBroken) })
		})
		synctest.Wait()
		var later []string
		q.Post(func() { later = append(later, "posted") })
		q.Post(func() { panic("posted thunk") })
		q.Post(func() { later = append(later, "last") })

		if r := drainPanic(q); r != errBroken {
			t.Fatalf("Drain panicked with %v, want the thunk's own panic value", r)
		}
		wg.Wait()
		var pe *core.PanicError
		if !errors.As(waiterErr, &pe) || pe.Value != errBroken {
			t.Fatalf("the waiter got %v, want a PanicError carrying the panic value", waiterErr)
		}
		if !strings.Contains(string(pe.Stack), "do_test.go") {
			t.Fatalf("the stack does not point at the thunk:\n%s", pe.Stack)
		}
		if len(later) != 0 || q.Len() != 3 {
			t.Fatalf("after the panic %d thunks ran and %d are queued; want 0 and 3", len(later), q.Len())
		}

		// The queue still drains: the next thunk runs, then the posted
		// panic comes through the same way.
		if r := drainPanic(q); r != "posted thunk" {
			t.Fatalf("second Drain panicked with %v, want the posted thunk's panic", r)
		}
		if ran := q.Drain(0); ran != 1 || !slices.Equal(later, []string{"posted", "last"}) {
			t.Fatalf("third Drain ran %d; thunks run so far: %v", ran, later)
		}
	})
}

// TestDoQueueDoFromAThunkPanics: a thunk that waits for another thunk waits
// for itself. The queue turns that deadlock into a panic, and does not
// mistake other goroutines calling Do during a drain for it.
func TestDoQueueDoFromAThunkPanics(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := core.NewDoQueue(8)
		var wg sync.WaitGroup

		var fromThunk any
		var outsiderErr error
		outsiderRan := false
		q.Post(func() {
			// Another goroutine may call Do while this thunk runs.
			wg.Go(func() {
				outsiderErr = q.Do(t.Context(), func() error { outsiderRan = true; return nil })
			})
			synctest.Wait()

			defer func() { fromThunk = recover() }()
			q.Do(t.Context(), func() error { t.Error("a thunk's thunk ran"); return nil })
		})
		q.Drain(0)

		err, ok := fromThunk.(error)
		if !ok || !errors.Is(err, core.ErrDoDeadlock) {
			t.Fatalf("Do from a thunk panicked with %v, want an error wrapping ErrDoDeadlock", fromThunk)
		}
		if outsiderRan || q.Len() != 1 {
			t.Fatalf("the outside goroutine's thunk ran = %v, queued = %d; want it queued for the next drain", outsiderRan, q.Len())
		}
		q.Drain(0)
		wg.Wait()
		if outsiderErr != nil || !outsiderRan {
			t.Fatalf("Do from another goroutine during a drain = %v, ran = %v", outsiderErr, outsiderRan)
		}

		// Drain from a thunk is refused too.
		var nested any
		q.Post(func() {
			defer func() { nested = recover() }()
			q.Drain(0)
		})
		q.Post(func() {})
		q.Drain(0)
		if nested == nil {
			t.Fatal("Drain from a thunk did not panic")
		}
	})
}

// TestDoQueueAllocatesNothing is the allocation gate: once warm, Post, Drain
// and a complete Do round trip allocate nothing beyond the closures the
// caller brings.
func TestDoQueueAllocatesNothing(t *testing.T) {
	q := core.NewDoQueue(64)
	var count int
	thunk := func() { count++ }
	waited := func() error { count++; return nil }

	if allocs := testing.AllocsPerRun(200, func() {
		for range 32 {
			q.Post(thunk)
		}
		q.Drain(time.Second)
	}); allocs != 0 {
		t.Errorf("Post and Drain allocated %v times per frame, want 0", allocs)
	}

	// A goroutine stands in for the frame loop and drains while Do waits.
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				q.Drain(0)
				runtime.Gosched()
			}
		}
	})
	ctx := context.Background()
	for range 10 {
		q.Do(ctx, waited) // warm up the record free list
	}
	if allocs := testing.AllocsPerRun(200, func() {
		if err := q.Do(ctx, waited); err != nil {
			t.Error(err)
		}
	}); allocs != 0 {
		t.Errorf("a Do round trip allocated %v times, want 0", allocs)
	}
	close(stop)
	wg.Wait()
	if count == 0 {
		t.Fatal("no thunk ran")
	}
}

// TestDoQueueManyProducers hammers the queue from real threads: every thunk
// runs exactly once, and each producer's thunks run in the order it enqueued
// them.
func TestDoQueueManyProducers(t *testing.T) {
	const producers, perProducer = 8, 400
	q := core.NewDoQueue(32)
	var last [producers]int // written by thunks, which all run on the drainer
	var ran atomic.Int32
	var outOfOrder atomic.Int32

	var wg sync.WaitGroup
	for p := range producers {
		wg.Go(func() {
			for i := 1; i <= perProducer; i++ {
				body := func() {
					if last[p] != i-1 {
						outOfOrder.Add(1)
					}
					last[p] = i
					ran.Add(1)
				}
				for {
					var err error
					if i%4 == 0 {
						err = q.Do(context.Background(), func() error { body(); return nil })
					} else {
						err = q.Post(body)
					}
					if err == nil {
						break
					}
					if !errors.Is(err, core.ErrDoQueueFull) {
						t.Errorf("producer %d: %v", p, err)
						return
					}
					runtime.Gosched() // full: let the drainer catch up
				}
			}
		})
	}
	for ran.Load() < producers*perProducer && !t.Failed() {
		q.Drain(time.Millisecond)
		runtime.Gosched()
	}
	wg.Wait()
	if outOfOrder.Load() != 0 {
		t.Fatalf("%d thunks ran out of their producer's order", outOfOrder.Load())
	}
	if q.Len() != 0 {
		t.Fatalf("%d thunks left over", q.Len())
	}
}

func BenchmarkDoQueue(b *testing.B) {
	b.Run("post+drain/thunks=32", func(b *testing.B) {
		q := core.NewDoQueue(64)
		var count int
		thunk := func() { count++ }
		b.ReportAllocs()
		for b.Loop() {
			for range 32 {
				q.Post(thunk)
			}
			q.Drain(0)
		}
	})
	b.Run("drain/empty", func(b *testing.B) {
		q := core.NewDoQueue(64)
		b.ReportAllocs()
		for b.Loop() {
			q.Drain(0)
		}
	})
}

func TestClaimAfterEarlierThunkCancels(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := core.NewDoQueue(2)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		if err := q.Post(cancel); err != nil {
			t.Fatal(err)
		}
		result := make(chan error, 1)
		ran := false
		go func() { result <- q.Do(ctx, func() error { ran = true; return nil }) }()
		synctest.Wait()
		if n := q.Drain(0); n != 1 {
			t.Fatalf("ran %d calls", n)
		}
		if err := <-result; err != context.Canceled || ran {
			t.Fatalf("ran=%v result=%v", ran, err)
		}
	})
}

func TestDoQueueCancelBeforeClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := core.NewDoQueue(2)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		result := make(chan error, 1)
		go func() {
			result <- q.Do(ctx, func() error { t.Error("cancelled call ran"); return nil })
		}()
		synctest.Wait()
		cancel()
		q.Close()
		if err := <-result; err != context.Canceled {
			t.Fatalf("Do returned %v after cancellation followed by close", err)
		}
	})
}

// Pausing a caller-supplied context exposes the moment Close decides
// which waiters are already cancelled.
type delayedQueueContext struct {
	context.Context
	checks  atomic.Int32
	release chan struct{}
}

func (c *delayedQueueContext) Err() error {
	if c.checks.Add(1) == 2 {
		<-c.release
	}
	return c.Context.Err()
}

func TestDoQueueConcurrentClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := core.NewDoQueue(2)
		first := &delayedQueueContext{Context: t.Context(), release: make(chan struct{})}
		second, cancel := context.WithCancel(t.Context())
		defer cancel()
		results := make(chan error, 2)
		enqueue := func(ctx context.Context) {
			go func() { results <- q.Do(ctx, func() error { t.Error("cancelled call ran"); return nil }) }()
			synctest.Wait()
		}
		enqueue(first)
		enqueue(second)
		go q.Close()
		synctest.Wait()
		q.Close()
		cancel() // cancellation after Close returned must not change the result
		close(first.release)
		for range 2 {
			if err := <-results; err != core.ErrDoQueueClosed {
				t.Errorf("Do returned %v after Close", err)
			}
		}
	})
}
