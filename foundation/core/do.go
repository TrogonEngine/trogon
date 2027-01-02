package core

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"
)

// Sentinel errors returned (wrapped) by [DoQueue].
const (
	// ErrDoQueueFull reports a thunk rejected because the queue held as many
	// thunks as its capacity allows.
	ErrDoQueueFull Error = "core: do queue is full"
	// ErrDoQueueClosed reports a thunk that was rejected, or discarded while
	// it waited, because the queue has been closed.
	ErrDoQueueClosed Error = "core: do queue is closed"
	// ErrDoDeadlock is the value [DoQueue.Do] panics with (wrapped) when it
	// is called from a thunk the queue is running, where it could never
	// return.
	ErrDoDeadlock Error = "core: Do called from the goroutine that drains the queue"
)

// DefaultDoQueueCapacity is the capacity [NewDoQueue] uses when given none.
const DefaultDoQueueCapacity = 1024

// Under continuous demand the ninth turn goes to ordinary work. Keep
// the turn across frames, even when only one job fits the frame budget.
const criticalBurst = 8

// DoQueue is the queue behind app.Do: the door through which goroutines
// outside the frame loop (asset loaders, agent connections, file watchers)
// reach state that only the frame loop may touch. They hand it a closure, a
// thunk; the frame loop runs the queued thunks at its safe point in
// PreUpdate by calling [DoQueue.Drain].
//
// [DoQueue.Post], [DoQueue.PostCritical] and [DoQueue.Do] are safe to call
// from any goroutine and never block on a full queue. Each priority runs
// in enqueue order. Do and Post use ordinary priority.
// Drain, and so every thunk, runs on the frame loop's goroutine.
//
// The queue is bounded. When it is full a new thunk is rejected with
// [ErrDoQueueFull] and counted (see [DoQueue.Dropped]); the caller decides
// whether to retry. The frame loop is never made to wait.
//
// A thunk that panics is a programmer error in code that touches the world,
// and the queue treats it as one: the panic carries on out of Drain on the
// frame loop's goroutine, exactly as a panicking system's does, and a caller
// waiting in Do gets it as a *[PanicError].
type DoQueue struct {
	q           callQueue
	criticalRun int           // owned by the drainer
	budget      time.Duration // set by the App before its next safe point
	adaptive    bool

	// draining is set while Drain runs thunks, and drainer is then the ID of
	// the goroutine doing it. Do uses them to recognise a call made from a
	// thunk.
	draining atomic.Bool
	drainer  atomic.Uint64
	idBuf    [64]byte // Drain's scratch for goroutineID
}

// NewDoQueue returns a queue that holds up to capacity thunks. A capacity of
// zero or less selects [DefaultDoQueueCapacity].
func NewDoQueue(capacity int) *DoQueue {
	if capacity <= 0 {
		capacity = DefaultDoQueueCapacity
	}
	q := &DoQueue{}
	q.q.init(capacity)
	return q
}

// Post enqueues fn to run at the next safe point and returns at once: fire
// and forget. It fails with [ErrDoQueueFull] or [ErrDoQueueClosed], in which
// case fn will not run. A thunk may Post.
//
// A posted thunk still queued when the queue is closed is discarded.
func (q *DoQueue) Post(fn func()) error {
	return q.pushed(q.q.push(queuedCall{post: fn}))
}

// PostCritical is Post for short, latency-sensitive jobs independent of
// earlier ordinary jobs. Critical work runs first, with an ordinary turn
// after eight critical jobs while both classes have work. It shares the
// same queue capacity, frame budget and safe point as Post.
func (q *DoQueue) PostCritical(fn func()) error {
	return q.pushed(q.q.enqueue(queuedCall{post: fn}, true))
}

// Do enqueues fn, waits until the frame loop has run it and returns fn's
// result. It fails with [ErrDoQueueFull] or [ErrDoQueueClosed] if fn could
// not be queued or was still queued when the queue was closed, and with a
// *[PanicError] if fn panicked.
//
// If ctx is done before fn has started, fn is never run and Do returns
// ctx's error. If fn is already running, Do waits for it and returns its
// result. Either way, once Do has returned fn is not running and never
// will, so fn may safely use the caller's local variables.
//
// Do must not be called from the goroutine that drains the queue: nothing
// would be left to run the thunk. Called from a thunk it panics with an
// error wrapping [ErrDoDeadlock]; a thunk that needs to run something later
// uses [DoQueue.Post]. The frame loop's other code (systems, scripts) and
// threads that must stay responsive (the render and main threads) must not
// wait in Do either; for those the queue cannot tell and the call hangs
// until ctx ends.
//
// Do does not allocate once the queue is warm, apart from what the compiler
// allocates for fn if it is a closure.
func (q *DoQueue) Do(ctx context.Context, fn func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c := q.q.acquire(ctx, fn)
	if q.draining.Load() && q.drainer.Load() == goroutineID(c.idBuf[:]) {
		q.q.release(c)
		panic(fmt.Errorf("%w: a thunk cannot wait for another thunk; use Post", ErrDoDeadlock))
	}
	if err := q.pushed(q.q.push(queuedCall{wait: c})); err != nil {
		q.q.release(c)
		return err
	}
	err, owned := c.await(ctx)
	if owned {
		q.q.release(c)
	}
	return err
}

func (q *DoQueue) pushed(r pushResult) error {
	switch r {
	case pushFull:
		return fmt.Errorf("%w (capacity %d)", ErrDoQueueFull, len(q.q.items))
	case pushClosed:
		return ErrDoQueueClosed
	}
	return nil
}

// Drain runs queued thunks in FIFO order per priority, on the calling
// goroutine, and returns how many it ran. The frame loop calls it once per
// frame at its safe point. Only one goroutine may drain at a time, and a
// thunk must not call Drain; both panic.
//
// Drain runs at most the thunks that were queued when it was called: a
// thunk enqueued during the drain, by a thunk or by anyone else, waits for
// the next one. If budget is positive, Drain also stops once that much time
// has passed, after the thunk that used it up; it always runs at least one
// thunk, so a slow thunk delays the others but cannot stop the queue. The
// thunks left over stay at the front. A budget of zero or less is no limit.
//
// Drain does not block and does not allocate.
//
// If a thunk panics, the panic propagates out of Drain with its original
// value once the thunk's waiter, if any, has been given a *[PanicError].
// The thunks behind it stay queued.
func (q *DoQueue) Drain(budget time.Duration) int {
	normal, critical := q.q.counts()
	if normal+critical == 0 {
		return 0
	}
	if !q.draining.CompareAndSwap(false, true) {
		panic("core: DoQueue.Drain called while the queue is draining")
	}
	q.drainer.Store(goroutineID(q.idBuf[:]))
	defer q.draining.Store(false)

	var start time.Time
	if budget > 0 {
		start = time.Now()
	}
	ran := 0
	for normal+critical > 0 {
		var it queuedCall
		var ok bool
		if critical > 0 && (normal == 0 || q.criticalRun < criticalBurst) {
			it, ok = q.q.popCritical()
			critical--
			if normal > 0 {
				q.criticalRun++
			} else {
				q.criticalRun = 0
			}
		} else {
			it, ok = q.q.pop()
			normal--
			q.criticalRun = 0
		}
		if !ok {
			break // closed meanwhile
		}
		if !q.q.claim(it) {
			continue // cancelled by its waiter
		}
		if it.wait != nil {
			it.wait.run(true)
		} else {
			it.post()
		}
		ran++
		if budget > 0 && time.Since(start) >= budget {
			break
		}
	}
	return ran
}

// Close closes the queue. Thunks still queued are not run: each caller
// waiting in Do gets [ErrDoQueueClosed] unless already cancelled. Posted
// thunks are discarded.
// From then on Post and Do fail with [ErrDoQueueClosed] and Drain does
// nothing. Close may be called from any goroutine and more than once.
func (q *DoQueue) Close() { q.q.close(ErrDoQueueClosed) }

// Len returns the number of thunks waiting to run.
func (q *DoQueue) Len() int { return q.q.len() }

// Dropped returns how many thunks have been rejected because the queue was
// full.
func (q *DoQueue) Dropped() uint64 { return q.q.droppedCount() }
