package core

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
)

// This file holds what DoQueue and ThreadExecutor share: a bounded FIFO of
// closures handed from any goroutine to the one goroutine that runs them,
// and the record a caller waits on for a closure's result.

// The states of a waitCall. Exactly one side wins the move away from
// callPending: the running side claims the call, or its waiter cancels it.
const (
	callPending   uint32 = iota // queued, not started
	callClaimed                 // the running side owns it and will finish it
	callCancelled               // the waiter gave up before it started
)

// errCallGoexit is what a waiter gets when its closure ended the goroutine
// it ran on with runtime.Goexit.
const errCallGoexit Error = "core: the call ended its goroutine with runtime.Goexit"

// waitCall is one queued closure whose caller waits for the result. Records
// are reused through callQueue's free list, so waiting allocates nothing
// once the list is warm.
type waitCall struct {
	ctxDone <-chan struct{}
	fn      func() error
	err     error
	state   atomic.Uint32
	// done carries one completion signal. A true value tells the waiter
	// to return its context error. Capacity 1 keeps the sender nonblocking.
	done chan bool
	// idBuf is scratch for goroutineID.
	idBuf [64]byte
}

// finish hands the result to the waiter. Only the side that claimed the
// call may finish it.
func (c *waitCall) finish(err error) {
	c.err = err
	c.done <- false
}

// finishCancelled checks cancellation at claim time, even if the waiter
// has not resumed yet. Only the waiter calls ctx.Err(), so this is safe
// under the queue lock. The caller must own the claim.
func (c *waitCall) finishCancelled() bool {
	select {
	case <-c.ctxDone:
		c.done <- true
		return true
	default:
		return false
	}
}

// await blocks until the running side has finished c, or until ctx is done
// before c was started. In the first case it returns c's result and true:
// the caller owns the record again and must release it. In the second it
// returns ctx's error and false: the closure will never run, and the record
// now belongs to the queue.
//
// If ctx is done while the closure is already running, await waits for it,
// so when await returns the closure is neither running nor going to run.
func (c *waitCall) await(ctx context.Context) (error, bool) {
	var cancelled bool
	select {
	case cancelled = <-c.done:
	case <-c.ctxDone:
		if c.state.CompareAndSwap(callPending, callCancelled) {
			return ctx.Err(), false
		}
		cancelled = <-c.done
	}
	if cancelled {
		return ctx.Err(), true
	}
	return c.err, true
}

// run runs a claimed call and finishes it. A panic in the closure reaches
// the waiter as a *PanicError; with repanic set it then carries on up the
// stack with its original value, otherwise it stops here.
func (c *waitCall) run(repanic bool) {
	finished := false
	defer func() {
		if finished {
			return
		}
		r := recover()
		if r == nil {
			c.finish(errCallGoexit)
			return
		}
		c.finish(asPanicError(r))
		if repanic {
			panic(r)
		}
	}()
	err := c.fn()
	finished = true
	c.finish(err)
}

// queuedCall is one entry of a callQueue: a fire-and-forget closure or a
// call somebody waits for. Exactly one field is set.
type queuedCall struct {
	post func()
	wait *waitCall
}

// pushResult says what callQueue.push did.
type pushResult uint8

const (
	pushed pushResult = iota
	pushFull
	pushClosed
)

// callQueue is a bounded FIFO of closures. Any goroutine may push; it never
// blocks. When the queue is full the new entry is rejected and counted
// (drop-newest), and the pusher is told.
type callQueue struct {
	mu    sync.Mutex
	items []queuedCall // ring buffer; its length is the capacity
	head  int
	n     int
	// Only DoQueue uses the critical ring. Allocate it on the first
	// critical post. Both rings share one capacity and one lock.
	critical     []func()
	criticalHead int
	nCritical    int
	free         []*waitCall
	closed       bool
	dropped      uint64
	// running is set while the serving goroutine is inside a call; see
	// beginRun. Only ThreadExecutor uses it.
	running bool
}

func (q *callQueue) init(capacity int) {
	q.items = make([]queuedCall, capacity)
}

// acquire returns a pending record for fn.
func (q *callQueue) acquire(ctx context.Context, fn func() error) *waitCall {
	var c *waitCall
	q.mu.Lock()
	if last := len(q.free) - 1; last >= 0 {
		c = q.free[last]
		q.free[last] = nil
		q.free = q.free[:last]
	}
	q.mu.Unlock()
	if c == nil {
		c = &waitCall{done: make(chan bool, 1)}
	}
	c.ctxDone, c.fn = ctx.Done(), fn
	c.state.Store(callPending)
	return c
}

// release returns a record nobody else refers to any more to the free list.
func (q *callQueue) release(c *waitCall) {
	c.ctxDone, c.fn, c.err = nil, nil, nil
	q.mu.Lock()
	q.free = append(q.free, c)
	q.mu.Unlock()
}

func (q *callQueue) push(it queuedCall) pushResult {
	return q.enqueue(it, false)
}

func (q *callQueue) enqueue(it queuedCall, critical bool) pushResult {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return pushClosed
	}
	if q.n+q.nCritical == len(q.items) {
		q.dropped++
		return pushFull
	}
	if critical {
		if q.critical == nil {
			q.critical = make([]func(), len(q.items))
		}
		q.critical[(q.criticalHead+q.nCritical)%len(q.critical)] = it.post
		q.nCritical++
		return pushed
	}
	tail := q.head + q.n
	if tail >= len(q.items) {
		tail -= len(q.items)
	}
	q.items[tail] = it
	q.n++
	return pushed
}

func (q *callQueue) popCritical() (queuedCall, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.nCritical == 0 {
		return queuedCall{}, false
	}
	it := queuedCall{post: q.critical[q.criticalHead]}
	q.critical[q.criticalHead] = nil
	q.criticalHead = (q.criticalHead + 1) % len(q.critical)
	q.nCritical--
	return it, true
}

// pop removes and returns the oldest entry.
func (q *callQueue) pop() (queuedCall, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.popLocked()
}

func (q *callQueue) popLocked() (queuedCall, bool) {
	if q.n == 0 {
		return queuedCall{}, false
	}
	it := q.items[q.head]
	q.items[q.head] = queuedCall{}
	q.head++
	if q.head == len(q.items) {
		q.head = 0
	}
	q.n--
	return it, true
}

// claim reports whether the running side may run it now. A call cancelled by
// its waiter is not run; its record goes back to the free list.
func (q *callQueue) claim(it queuedCall) bool {
	c := it.wait
	if c == nil {
		return true
	}
	if c.state.CompareAndSwap(callPending, callClaimed) {
		return !c.finishCancelled()
	}
	q.release(c)
	return false
}

// beginRun marks the serving side as inside a call and reports whether it
// was not already. A true result must be paired with endRun.
func (q *callQueue) beginRun() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.running {
		return false
	}
	q.running = true
	return true
}

func (q *callQueue) endRun() {
	q.mu.Lock()
	q.running = false
	q.mu.Unlock()
}

func (q *callQueue) len() int {
	normal, critical := q.counts()
	return normal + critical
}

func (q *callQueue) counts() (normal, critical int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.n, q.nCritical
}

func (q *callQueue) isClosed() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.closed
}

func (q *callQueue) droppedCount() uint64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.dropped
}

// close discards posted calls and finishes pending waiters with err,
// unless they were already cancelled. It reports whether it closed q.
func (q *callQueue) close(err error) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false
	}
	q.closed = true
	q.critical = nil
	q.nCritical = 0
	for {
		it, ok := q.popLocked()
		if !ok {
			return true
		}
		c := it.wait
		if c == nil {
			continue
		}
		if c.state.CompareAndSwap(callPending, callClaimed) {
			// Decide every result before another Close can return.
			if !c.finishCancelled() {
				c.finish(err)
			}
		} else {
			c.ctxDone, c.fn, c.err = nil, nil, nil
			q.free = append(q.free, c)
		}
	}
}

// goroutineID returns the runtime's ID of the calling goroutine, read from
// the first line of its stack trace ("goroutine 42 [running]:"). buf is
// scratch of at least 32 bytes.
//
// Go offers no cheaper way to tell goroutines apart, and this one costs a
// few microseconds, more on a deep stack. It is used only to turn a certain
// deadlock (waiting on a queue from the goroutine that serves it) into an
// immediate, explained failure, and only on paths that are already slow.
func goroutineID(buf []byte) uint64 {
	n := runtime.Stack(buf, false)
	var id uint64
	for i := len("goroutine "); i < n; i++ {
		c := buf[i]
		if c < '0' || c > '9' {
			break
		}
		id = id*10 + uint64(c-'0')
	}
	return id
}
