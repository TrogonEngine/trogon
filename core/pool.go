package core

import (
	"context"
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
)

// ErrPoolNoGroup reports a pool of more than one worker created without a
// [TaskGroup] to start its goroutines in.
const ErrPoolNoGroup Error = "core: a worker pool needs a task group"

const (
	// poolInline is true on targets with a single thread, where every pool
	// runs its loops inline whatever size was asked for.
	poolInline = runtime.GOARCH == "wasm"

	// poolStackReserve is the size of the array each worker goroutine keeps
	// in its outermost frame. A frame this large forces a stack of twice the
	// next power of two (32 KiB), and because the frame stays in use the
	// collector never shrinks the stack again, so a chunk has about 15 KiB of
	// stack before it can cause a stack growth in the middle of a frame.
	poolStackReserve = 16<<10 + 512

	// cacheLinePad separates fields written by different goroutines. It is
	// the largest cache line of the supported targets (arm64 on Apple
	// hardware).
	cacheLinePad = 128

	// poolOpen is the bit of Pool.state that is set while a loop accepts
	// workers. The bits above it count the workers inside the loop.
	poolOpen   = 1
	poolWorker = 2
)

// Pool runs chunked parallel-for loops on a fixed set of worker goroutines
// that are started once and live until their [TaskGroup] shuts down. Nothing
// on the frame path starts a goroutine: [Pool.For] wakes the workers, takes
// part in the work itself and returns when every chunk is done.
//
// A pool has a number of lanes, [Pool.Workers], that run chunks at the same
// time. The caller of For is lane 0 and each worker goroutine is one more
// lane, so a pool of n starts n-1 goroutines and a pool of 1 starts none: it
// runs every loop on its caller, chunk by chunk in index order. That is the
// serial mode, and the only mode on js/wasm. A loop gives the same results
// in every mode as long as its chunks write to disjoint places and its
// outputs are merged in chunk order (see [ChunkBuffers]).
//
// The zero Pool is a pool of 1. For may be called from any goroutine.
type Pool struct {
	workers int // lanes, the caller included; 0 and 1 both mean serial

	// wake holds one token per worker to wake. Tokens are hints: a worker
	// that takes one looks at state to find out whether a loop is open.
	// Capacity is the number of worker goroutines; when it is full every
	// worker already has a wake pending, so the newest token is dropped.
	wake chan struct{}
	// done carries one signal from the last worker to leave a closed loop
	// to the caller waiting for it. Capacity 1; the caller always receives.
	done chan struct{}

	// busy is set while a loop owns the workers. A loop that finds it set
	// (a nested loop, or one from another goroutine) runs inline.
	busy atomic.Bool

	// The loop being run. The caller writes these while state is zero, that
	// is, while the loop is closed and no worker is inside it.
	fn        func(worker, lo, hi int)
	n         int
	chunkSize int
	chunks    int64

	// state is poolOpen while the loop accepts workers, plus poolWorker for
	// each worker goroutine inside it.
	state atomic.Int64
	// aborted is set when a chunk panics; lanes then stop claiming chunks.
	aborted atomic.Bool

	_ [cacheLinePad]byte
	// next is the index of the next chunk to claim. Every lane writes it, so
	// it is kept away from the fields the lanes only read.
	next atomic.Int64
	_    [cacheLinePad]byte

	panicMu    sync.Mutex
	panicChunk int64
	panicErr   *PanicError
}

// DefaultWorkers returns the pool size the engine uses when none is
// configured: GOMAXPROCS-2, leaving one core for the render loop and one for
// audio and the OS. It is at least 2, so loops still split on a small CPU,
// and never more than GOMAXPROCS. GOMAXPROCS counts only the cores the
// process may use, so a process pinned to some of them gets a pool to match.
// On js/wasm it is 1.
func DefaultWorkers() int {
	if poolInline {
		return 1
	}
	return defaultWorkers(runtime.GOMAXPROCS(0))
}

func defaultWorkers(procs int) int { return min(max(procs-2, 2), procs) }

// NewPool returns a pool with the given number of lanes, the caller of
// [Pool.For] included, and starts workers-1 goroutines in g. A workers value
// of zero or less selects [DefaultWorkers]. On js/wasm the pool is always a
// pool of 1.
//
// The worker goroutines stop when g is shut down or its context is
// cancelled. The pool stays usable after that: its loops run on the caller.
//
// g may be nil only when workers is 1; otherwise NewPool fails with
// [ErrPoolNoGroup]. It fails with [ErrTaskGroupClosed] if g is closed.
func NewPool(g *TaskGroup, workers int) (*Pool, error) {
	explicit := workers
	if workers <= 0 {
		workers = DefaultWorkers()
	}
	if poolInline {
		workers = 1
	}
	if g == nil && explicit != 1 {
		return nil, fmt.Errorf("%w: got a nil group for %d workers", ErrPoolNoGroup, workers)
	}
	p := &Pool{workers: workers}
	if workers == 1 {
		return p, nil
	}
	p.wake = make(chan struct{}, workers-1)
	p.done = make(chan struct{}, 1)
	for i := 1; i < workers; i++ {
		err := g.Go(fmt.Sprintf("pool-worker-%d", i), func(ctx context.Context) error {
			return p.work(ctx, i)
		})
		if err != nil {
			return nil, err
		}
	}
	return p, nil
}

// Workers returns the number of lanes: the worker indices passed to a loop's
// function are in [0, Workers()). Size per-worker scratch with it.
func (p *Pool) Workers() int { return max(p.workers, 1) }

// For calls fn for every chunk of the index range [0, n) and returns when
// all chunks are done. Chunk c covers [c*chunkSize, min((c+1)*chunkSize, n)),
// so the chunks depend on n and chunkSize only, never on the number of
// workers or on timing. Use [ChunkIndex] to turn a chunk's lo into c. For
// panics if chunkSize is not positive; it does nothing if n is not positive.
//
// Chunks run at the same time on up to [Pool.Workers] goroutines, the caller
// among them, in no particular order. fn gets the index of the lane running
// the chunk: within one call no two goroutines share an index, which makes
// it safe for indexing per-worker scratch. Never let a result depend on it.
// Results stay deterministic when each chunk writes only to places derived
// from its own range and outputs are merged in chunk order.
//
// A loop runs inline, on the caller, chunk by chunk in index order and with
// worker index 0, when the pool has one lane, when the range is a single
// chunk (n <= chunkSize: the chunk size is the smallest amount of work worth
// waking a worker for), or when the pool is already running a loop, which
// covers a loop started from inside a chunk. Because every such inner loop
// reports worker 0, scratch used inside a nested loop must be indexed by the
// outer loop's worker index.
//
// For does not allocate. fn is shared with the workers for the duration of
// the call, so the compiler puts a function literal that captures variables
// on the heap each time one is written at the call site. On the frame path,
// create the function once and reuse it: keep a method value or a closure
// in a field of a long-lived struct and pass each loop's inputs through
// that struct.
//
// If a chunk panics, the lanes stop claiming chunks, For waits for the
// chunks already started, and then panics on the caller with a
// *[PanicError] holding the value and stack of the panicking chunk with the
// lowest index (the same chunk a serial run stops at). The pool stays
// usable; what the loop wrote is unspecified. fn must not call
// [runtime.Goexit].
func (p *Pool) For(n, chunkSize int, fn func(worker, lo, hi int)) {
	if chunkSize <= 0 {
		panic("core: Pool.For needs a positive chunk size")
	}
	if n <= 0 {
		return
	}
	if p.workers <= 1 || n <= chunkSize || !p.busy.CompareAndSwap(false, true) {
		forInline(n, chunkSize, fn)
		return
	}

	chunks := (n-1)/chunkSize + 1
	p.fn, p.n, p.chunkSize, p.chunks = fn, n, chunkSize, int64(chunks)
	p.next.Store(0)
	p.state.Store(poolOpen)
	for range min(chunks, p.workers) - 1 {
		select {
		case p.wake <- struct{}{}:
		default:
		}
	}

	p.runChunks(0, nil)

	// Close the loop. Workers that have not entered yet will find it closed;
	// those inside are waited for.
	if p.state.Add(-poolOpen) != 0 {
		<-p.done
	}
	p.fn = nil
	var failed *PanicError
	if p.aborted.Load() {
		failed, p.panicErr = p.panicErr, nil
		p.aborted.Store(false)
	}
	p.busy.Store(false)
	if failed != nil {
		panic(failed)
	}
}

// forInline is the serial mode of For.
func forInline(n, chunkSize int, fn func(worker, lo, hi int)) {
	defer func() {
		if r := recover(); r != nil {
			panic(asPanicError(r))
		}
	}()
	for lo := 0; lo < n; {
		hi := n
		if n-lo > chunkSize {
			hi = lo + chunkSize
		}
		fn(0, lo, hi)
		lo = hi
	}
}

// work is the body of one worker goroutine.
func (p *Pool) work(ctx context.Context, worker int) error {
	var reserve [poolStackReserve]byte
	touchStack(&reserve)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-p.wake:
			p.help(worker, ctx.Done())
		}
	}
}

// touchStack makes its caller's frame hold a real array of poolStackReserve
// bytes: the compiler cannot remove an array whose address is passed to a
// function it does not inline.
//
//go:noinline
func touchStack(reserve *[poolStackReserve]byte) {
	reserve[0], reserve[len(reserve)-1] = 1, 1
}

// help joins the open loop, if there is one, and runs chunks until none are
// left.
func (p *Pool) help(worker int, stop <-chan struct{}) {
	for {
		s := p.state.Load()
		if s&poolOpen == 0 {
			return // woken late: the loop is over
		}
		if p.state.CompareAndSwap(s, s+poolWorker) {
			break
		}
	}
	// Leaving is deferred so that a chunk ending its goroutine cannot leave
	// the caller waiting for this worker forever.
	defer func() {
		if p.state.Add(-poolWorker) == 0 {
			p.done <- struct{}{} // closed and empty: release the caller
		}
	}()
	p.runChunks(worker, stop)
}

// runChunks claims chunks of the open loop and runs them as lane worker
// until none are left or a chunk has panicked. On shutdown workers leave
// the remaining chunks to the caller, whose stop channel is nil.
func (p *Pool) runChunks(worker int, stop <-chan struct{}) {
	fn, n, size, chunks := p.fn, p.n, p.chunkSize, p.chunks
	chunk := int64(-1)
	defer func() {
		if r := recover(); r != nil {
			p.fail(chunk, r)
		}
	}()
	for !p.aborted.Load() {
		if stop != nil {
			select {
			case <-stop:
				return
			default:
			}
		}
		chunk = p.next.Add(1) - 1
		if chunk >= chunks {
			return
		}
		lo := int(chunk) * size
		hi := n
		if n-lo > size {
			hi = lo + size
		}
		fn(worker, lo, hi)
	}
}

// fail records a chunk's panic, keeping the one with the lowest chunk index,
// and stops the lanes from claiming more chunks. It runs in the deferred
// call of the panicking goroutine, so the stack it captures is the panic's.
func (p *Pool) fail(chunk int64, r any) {
	pe := asPanicError(r)
	p.panicMu.Lock()
	if p.panicErr == nil || chunk < p.panicChunk {
		p.panicErr, p.panicChunk = pe, chunk
	}
	p.panicMu.Unlock()
	p.aborted.Store(true)
}

// asPanicError wraps a recovered panic value with the current stack. A value
// that already is a *PanicError, such as one re-raised by a nested loop, is
// passed through with the stack of the original panic.
func asPanicError(r any) *PanicError {
	if pe, ok := r.(*PanicError); ok {
		return pe
	}
	return &PanicError{Value: r, Stack: debug.Stack()}
}

// ChunkCount returns the number of chunks [Pool.For] cuts the range [0, n)
// into: 0 if n is not positive, otherwise n/chunkSize rounded up. It panics
// if chunkSize is not positive.
func ChunkCount(n, chunkSize int) int {
	if chunkSize <= 0 {
		panic("core: ChunkCount needs a positive chunk size")
	}
	if n <= 0 {
		return 0
	}
	return (n-1)/chunkSize + 1
}

// ChunkIndex returns the index of the chunk that starts at lo, for the
// chunkSize passed to [Pool.For]. A loop that reduces (a sum, a minimum)
// stores each chunk's partial result at this index of a slice of
// [ChunkCount] elements and combines the slice in index order afterwards, so
// the result does not depend on which worker ran which chunk.
func ChunkIndex(lo, chunkSize int) int { return lo / chunkSize }
