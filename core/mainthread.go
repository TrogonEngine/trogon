package core

import (
	"context"
	"fmt"
	"runtime"
	"sync/atomic"
)

// Sentinel errors returned (wrapped) by [ThreadExecutor].
const (
	// ErrThreadClosed reports a call that was rejected, or discarded while
	// it waited, because the executor has stopped.
	ErrThreadClosed Error = "core: thread executor is closed"
	// ErrThreadQueueFull reports a call rejected because the executor's
	// queue held as many calls as its capacity allows.
	ErrThreadQueueFull Error = "core: thread executor queue is full"
	// ErrThreadOwner reports Run or Pump called from a goroutine other than
	// the one bound to the executor's thread.
	ErrThreadOwner Error = "core: thread executor belongs to another goroutine"
)

// DefaultThreadQueueCapacity is the queue capacity a [ThreadExecutor] gets
// when given none.
const DefaultThreadQueueCapacity = 256

// ThreadExecutor runs functions on one particular OS thread. Many OS APIs
// belong to a thread (Cocoa to the main thread, COM to the thread that
// initialized it, some window calls to the thread that created the window),
// so every FFI call the engine adds goes through the executor of the thread
// it belongs to, and no other goroutine calls into that API.
//
// The executor is one goroutine locked to its thread with
// [runtime.LockOSThread]. [StartThreadExecutor] starts that goroutine on a
// thread of its own; [AdoptThread] binds the calling goroutine and the
// thread it is already on, for a caller that holds the right thread (main).
// Other goroutines hand it functions with [ThreadExecutor.Call], which waits
// for the result, and [ThreadExecutor.Post], which does not. Calls run one
// at a time in the order they were submitted.
//
// A panic in a call never takes the thread down: the executor recovers it
// and keeps serving. Call returns it to its caller as a *[PanicError]. A
// posted call has no caller to return to, so its panic goes to whoever owns
// the executor: the task group of StartThreadExecutor records it as a task
// failure, and AdoptThread takes a callback for it.
//
// On js/wasm there is one thread and locking to it does nothing, so the
// executor is an ordinary goroutine there. Everything else is the same: a
// Call hands over to that goroutine and back, which keeps calls one at a
// time and in order even when a call blocks, and needs no thread to exist.
//
// The goroutine stays locked to the thread for good. When the executor of
// StartThreadExecutor stops, its goroutine ends and the runtime ends the
// thread with it, with whatever thread-local state the calls left on it.
type ThreadExecutor struct {
	name    string
	adopted bool
	onPanic func(*PanicError) // receives the panics of posted calls; may be nil

	q callQueue
	// wake tells Run that the queue has something for it. Capacity 1: a
	// token already there covers every call queued before it is taken, so a
	// second one is dropped.
	wake chan struct{}

	// owner is the ID of the goroutine bound to the thread, 0 until there
	// is one. parked is set while that goroutine is blocked in Run waiting
	// for work, which proves a caller that sees it is some other goroutine.
	owner  atomic.Uint64
	parked atomic.Bool
}

func newThreadExecutor(name string, capacity int, onPanic func(*PanicError)) *ThreadExecutor {
	if capacity <= 0 {
		capacity = DefaultThreadQueueCapacity
	}
	ex := &ThreadExecutor{
		name:    name,
		onPanic: onPanic,
		wake:    make(chan struct{}, 1),
	}
	ex.q.init(capacity)
	return ex
}

// StartThreadExecutor starts an executor on a new OS thread of its own, as
// task name of g. The executor stops when g is shut down or its context is
// cancelled. Calls may be submitted at once; they run when the thread is up.
//
// capacity is the number of calls the queue holds; zero or less selects
// [DefaultThreadQueueCapacity]. A panic in a posted call is recorded as a
// failure of g, which reports it through the group's failure callback and
// from [TaskGroup.Shutdown].
//
// It fails with [ErrTaskGroupClosed] if g is closed.
func StartThreadExecutor(g *TaskGroup, name string, capacity int) (*ThreadExecutor, error) {
	ex := newThreadExecutor(name, capacity, func(pe *PanicError) { g.fail(name, pe) })
	if err := g.Go(name, ex.Run); err != nil {
		return nil, err
	}
	return ex, nil
}

// AdoptThread returns an executor for the OS thread the calling goroutine is
// on, and locks the goroutine to it. Use it when the caller already holds
// the thread the API needs. For the process's main thread that means: call
// [runtime.LockOSThread] in an init function, so that main starts on it and
// stays there, and call AdoptThread from main.
//
// The adopting goroutine is the executor. It must serve the queue itself,
// either by blocking in [ThreadExecutor.Run] or, when something else owns
// its loop, by calling [ThreadExecutor.Pump] from that loop. Calls from
// other goroutines wait until it does.
//
// capacity is the number of calls the queue holds; zero or less selects
// [DefaultThreadQueueCapacity]. onPanic, if not nil, is called on the
// executor's thread for each posted call that panics; with a nil onPanic
// those panics are recovered and dropped.
func AdoptThread(name string, capacity int, onPanic func(*PanicError)) *ThreadExecutor {
	ex := newThreadExecutor(name, capacity, onPanic)
	ex.adopted = true
	runtime.LockOSThread()
	var buf [64]byte
	ex.owner.Store(goroutineID(buf[:]))
	return ex
}

// Name returns the executor's name.
func (ex *ThreadExecutor) Name() string { return ex.name }

// Run serves the queue on the calling goroutine until ctx is done or the
// executor is closed, then closes the executor and returns nil. Calls still
// queued at that point are not run; see [ThreadExecutor.Close].
//
// Run has the signature of a [TaskGroup] task, and that is how
// [StartThreadExecutor] uses it. On an executor from [AdoptThread] the
// adopting goroutine calls it; from any other goroutine it fails with
// [ErrThreadOwner], as does a second Run on a started executor. On a closed
// executor it fails with [ErrThreadClosed].
func (ex *ThreadExecutor) Run(ctx context.Context) error {
	if err := ex.bind(); err != nil {
		return err
	}
	// Closing is deferred so that waiting callers are released even if this
	// goroutine is ended from inside a call.
	defer ex.Close()
	for ctx.Err() == nil && !ex.q.isClosed() {
		ex.pump(ctx, -1)
		ex.parked.Store(true)
		select {
		case <-ctx.Done():
		case <-ex.wake:
		}
		ex.parked.Store(false)
	}
	return nil
}

// bind makes the calling goroutine the executor's, or checks that it is.
func (ex *ThreadExecutor) bind() error {
	if ex.q.isClosed() {
		return fmt.Errorf("%w: cannot run %s", ErrThreadClosed, ex.name)
	}
	var buf [64]byte
	id := goroutineID(buf[:])
	if ex.adopted {
		if ex.owner.Load() != id {
			return fmt.Errorf("%w: Run on %s must be called by the goroutine that adopted the thread", ErrThreadOwner, ex.name)
		}
		return nil
	}
	runtime.LockOSThread()
	if !ex.owner.CompareAndSwap(0, id) {
		runtime.UnlockOSThread()
		return fmt.Errorf("%w: %s is already running", ErrThreadOwner, ex.name)
	}
	return nil
}

// Pump runs the calls queued so far on the calling goroutine and returns how
// many it ran, without blocking. It is for an executor from [AdoptThread]
// whose goroutine cannot block in Run because a host owns its loop: the
// goroutine calls Pump from that loop instead, and [ThreadExecutor.Close]
// when it is done.
//
// Pump runs at most the calls that were queued when it was called. Called
// from inside a call it does nothing. If there are calls to run and the
// calling goroutine is not the executor's, it panics with an error wrapping
// [ErrThreadOwner]: running them there would put them on the wrong thread.
// That check costs a few microseconds on each Pump that finds work.
func (ex *ThreadExecutor) Pump() int {
	n := ex.q.len()
	if n == 0 {
		return 0
	}
	var buf [64]byte
	if ex.owner.Load() != goroutineID(buf[:]) {
		panic(fmt.Errorf("%w: Pump on %s called from a goroutine that is not bound to its thread", ErrThreadOwner, ex.name))
	}
	return ex.pump(context.Background(), n)
}

// pump runs queued calls in order until the queue is empty, limit calls
// have been taken from it (a negative limit is none), or ctx is done. It
// does nothing if the calling goroutine is already inside a call.
func (ex *ThreadExecutor) pump(ctx context.Context, limit int) int {
	if !ex.q.beginRun() {
		return 0
	}
	defer ex.q.endRun()
	return ex.drain(ctx, limit)
}

// drain is pump for a caller that has already marked itself as running.
func (ex *ThreadExecutor) drain(ctx context.Context, limit int) int {
	ran := 0
	for ; limit != 0 && ctx.Err() == nil; limit-- {
		it, ok := ex.q.pop()
		if !ok {
			break
		}
		if !ex.q.claim(it) {
			continue // cancelled by its waiter
		}
		if it.wait != nil {
			it.wait.run(false)
		} else {
			ex.runPost(it.post)
		}
		ran++
	}
	return ran
}

// callHere runs fn on the calling goroutine, which must be the executor's,
// and turns a panic into a *PanicError.
func (ex *ThreadExecutor) callHere(fn func() error) (err error) {
	if ex.q.isClosed() {
		return fmt.Errorf("%w: %s", ErrThreadClosed, ex.name)
	}
	// Outside Run and Pump, mark the goroutine as inside a call, so that a
	// Pump made by fn does not run queued calls in the middle of this one.
	if ex.q.beginRun() {
		defer ex.q.endRun()
	}
	defer func() {
		if r := recover(); r != nil {
			err = asPanicError(r)
		}
	}()
	return fn()
}

// runPost runs a posted call and reports its panic, if any.
func (ex *ThreadExecutor) runPost(fn func()) {
	defer func() {
		if r := recover(); r != nil && ex.onPanic != nil {
			ex.onPanic(asPanicError(r))
		}
	}()
	fn()
}

// Call runs fn on the executor's thread, waits for it and returns its
// result. It fails with [ErrThreadQueueFull] or [ErrThreadClosed] if fn
// could not be queued or was still queued when the executor stopped, and
// with a *[PanicError] if fn panicked.
//
// If ctx is done before fn has started, fn is never run and Call returns
// ctx's error. If fn is already running, Call waits for it and returns its
// result. Either way, once Call has returned fn is not running and never
// will, so fn may safely use the caller's local variables.
//
// Call is re-entrant: called on the executor's own goroutine, which is to
// say from inside another call or by the goroutine that adopted the thread,
// it runs fn at once, ahead of anything queued, instead of waiting for
// itself.
//
// Call does not allocate once the executor is warm, apart from what the
// compiler allocates for fn if it is a closure; on the frame path keep the
// function in a field and reuse it. While the executor's goroutine is
// blocked in Run a Call costs one hand-over to its thread and back. While
// it is not (it is running another call, or it is an adopted goroutine
// between Pumps), Call must first find out which goroutine it is on, which
// costs a few microseconds more.
func (ex *ThreadExecutor) Call(ctx context.Context, fn func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c := ex.q.acquire(ctx, fn)
	if !ex.parked.Load() && ex.owner.Load() == goroutineID(c.idBuf[:]) {
		ex.q.release(c)
		return ex.callHere(fn)
	}
	if err := ex.pushed(ex.q.push(queuedCall{wait: c})); err != nil {
		ex.q.release(c)
		return err
	}
	ex.signal()
	err, owned := c.await(ctx)
	if owned {
		ex.q.release(c)
	}
	return err
}

// Post queues fn to run on the executor's thread and returns at once. It
// fails with [ErrThreadQueueFull] or [ErrThreadClosed], in which case fn
// will not run. It may be called from any goroutine, the executor's own
// included, and never blocks.
//
// A posted call still queued when the executor stops is discarded.
func (ex *ThreadExecutor) Post(fn func()) error {
	if err := ex.pushed(ex.q.push(queuedCall{post: fn})); err != nil {
		return err
	}
	ex.signal()
	return nil
}

func (ex *ThreadExecutor) pushed(r pushResult) error {
	switch r {
	case pushFull:
		return fmt.Errorf("%w: %s (capacity %d)", ErrThreadQueueFull, ex.name, len(ex.q.items))
	case pushClosed:
		return fmt.Errorf("%w: %s", ErrThreadClosed, ex.name)
	}
	return nil
}

// signal wakes Run if it is waiting.
func (ex *ThreadExecutor) signal() {
	select {
	case ex.wake <- struct{}{}:
	default:
	}
}

// Close stops the executor. Calls still queued are not run: each caller
// waiting in Call gets [ErrThreadClosed] unless already cancelled. Posted
// calls are discarded.
// A call that is running finishes. From then on Call and Post fail with
// [ErrThreadClosed], and Run returns.
//
// Anything that must be released on the thread has to be released with a
// Call before the executor is stopped. Close may be called from any
// goroutine and more than once.
func (ex *ThreadExecutor) Close() {
	if ex.q.close(ErrThreadClosed) {
		ex.signal()
	}
}

// Len returns the number of calls waiting to run.
func (ex *ThreadExecutor) Len() int { return ex.q.len() }

// Dropped returns how many calls have been rejected because the queue was
// full.
func (ex *ThreadExecutor) Dropped() uint64 { return ex.q.droppedCount() }
