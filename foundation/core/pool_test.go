package core_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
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

// startPool returns a pool with the given number of lanes whose workers live
// in a group that only its own Shutdown stops: the group's parent is the
// background context, so a test that forgets to shut it down, or a pool
// whose workers ignore the shutdown, leaves goroutines behind.
func startPool(t *testing.T, workers int) (*core.Pool, *core.TaskGroup) {
	t.Helper()
	g := core.NewTaskGroup(context.Background(), "pool", nil)
	p, err := core.NewPool(g, workers)
	if err != nil {
		t.Fatalf("NewPool(%d): %v", workers, err)
	}
	return p, g
}

// needThreads skips a test that needs chunks to run at the same time. On
// js/wasm there is one thread and every pool is a pool of 1.
func needThreads(t *testing.T) {
	t.Helper()
	if runtime.GOARCH == "wasm" {
		t.Skip("every pool runs inline on wasm")
	}
}

// realPool is startPool for tests that run outside a synctest bubble, on
// real threads. The workers are stopped when the test ends.
func realPool(t testing.TB, workers int) *core.Pool {
	t.Helper()
	g := core.NewTaskGroup(context.Background(), "pool", nil)
	p, err := core.NewPool(g, workers)
	if err != nil {
		t.Fatalf("NewPool(%d): %v", workers, err)
	}
	t.Cleanup(func() {
		if err := g.Shutdown(10 * time.Second); err != nil {
			t.Errorf("pool shutdown: %v", err)
		}
	})
	return p
}

// TestPoolWorkersStopOnShutdown is the leak gate for the pool. The synctest
// bubble fails the test if a goroutine started inside it is still alive at
// the end, and nothing but the group's Shutdown can stop these workers.
func TestPoolWorkersStopOnShutdown(t *testing.T) {
	needThreads(t)
	synctest.Test(t, func(t *testing.T) {
		p, g := startPool(t, 4)
		if p.Workers() != 4 {
			t.Fatalf("Workers = %d, want 4", p.Workers())
		}
		synctest.Wait()
		want := []string{"pool-worker-1", "pool-worker-2", "pool-worker-3"}
		if got := g.Running(); !slices.Equal(got, want) {
			t.Fatalf("a pool of 4 runs %v, want %v (the caller is the fourth lane)", got, want)
		}

		// Shut down both an idle pool and one that has just worked.
		var sum atomic.Int64
		p.For(1000, 10, func(_, lo, hi int) {
			for i := lo; i < hi; i++ {
				sum.Add(int64(i))
			}
		})
		if sum.Load() != 999*1000/2 {
			t.Fatalf("sum = %d", sum.Load())
		}

		if err := g.Shutdown(time.Second); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
		if got := g.Running(); len(got) != 0 {
			t.Fatalf("workers still running after Shutdown: %v", got)
		}

		// The pool outlives its workers: loops now run on the caller alone.
		sum.Store(0)
		p.For(1000, 10, func(_, lo, hi int) { sum.Add(int64(hi - lo)) })
		if sum.Load() != 1000 {
			t.Fatalf("after Shutdown the loop covered %d of 1000 items", sum.Load())
		}
	})
}

// TestPoolForRunsOnEveryLane proves the workers and the caller all take
// part: each of four chunks waits until four chunks are running at once,
// which needs four goroutines. If a lane were missing, every goroutine would
// block and the bubble would report the deadlock.
func TestPoolForRunsOnEveryLane(t *testing.T) {
	needThreads(t)
	synctest.Test(t, func(t *testing.T) {
		const lanes = 4
		p, g := startPool(t, lanes)

		var arrived atomic.Int32
		var perWorker [lanes]atomic.Int32
		together := make(chan struct{})
		p.For(lanes, 1, func(worker, lo, hi int) {
			if !p.BusyForTest() {
				t.Error("a loop of several chunks ran inline")
			}
			perWorker[worker].Add(1)
			if arrived.Add(1) == lanes {
				close(together)
			}
			<-together
		})
		for w := range perWorker {
			if n := perWorker[w].Load(); n != 1 {
				t.Errorf("worker index %d ran %d chunks, want 1: indices must be unique per goroutine", w, n)
			}
		}
		if err := g.Shutdown(time.Second); err != nil {
			t.Fatal(err)
		}
	})
}

// TestPoolChunkingIsFixed checks that the chunks depend on n and the chunk
// size only: the same bounds in serial and parallel mode, covering every
// index exactly once.
func TestPoolChunkingIsFixed(t *testing.T) {
	parallel := realPool(t, 4)
	serial := realPool(t, 1)
	for _, tc := range []struct{ n, size int }{
		{1, 1}, {7, 1}, {7, 3}, {8, 4}, {9, 4}, {100, 7}, {100, 100}, {100, 101},
		{1000, 1}, {1023, 64}, {1024, 64}, {1025, 64}, {5, math.MaxInt / 2},
	} {
		chunks := core.ChunkCount(tc.n, tc.size)
		if want := (tc.n + tc.size - 1) / tc.size; int64(tc.size) < 1<<32 && chunks != want {
			t.Fatalf("ChunkCount(%d, %d) = %d, want %d", tc.n, tc.size, chunks, want)
		}
		for _, p := range []*core.Pool{serial, parallel} {
			bounds := make([][2]int, chunks)
			visits := make([]int32, tc.n)
			calls := make([]int32, chunks)
			p.For(tc.n, tc.size, func(_, lo, hi int) {
				c := core.ChunkIndex(lo, tc.size)
				bounds[c] = [2]int{lo, hi}
				atomic.AddInt32(&calls[c], 1)
				for i := lo; i < hi; i++ {
					visits[i]++
				}
			})
			for c := range chunks {
				lo := c * tc.size
				hi := min(tc.n, lo+min(tc.size, tc.n))
				if bounds[c] != [2]int{lo, hi} || calls[c] != 1 {
					t.Fatalf("n=%d size=%d workers=%d: chunk %d ran %d times with bounds %v, want once with [%d %d]",
						tc.n, tc.size, p.Workers(), c, calls[c], bounds[c], lo, hi)
				}
			}
			for i, v := range visits {
				if v != 1 {
					t.Fatalf("n=%d size=%d workers=%d: index %d visited %d times", tc.n, tc.size, p.Workers(), i, v)
				}
			}
		}
	}
}

// mergeJob is a loop whose result depends on the order its per-chunk
// outputs are combined in: a float32 sum (float addition is not
// associative) and a filtered list. It follows the pattern the frame path
// uses: the chunk function is bound once and the buffers are reused.
type mergeJob struct {
	data    []float32
	size    int
	partial []float32
	kept    core.ChunkBuffers[int32]
	merged  []int32
	scratch [][]float32 // per-worker scratch, indexed by worker
	run     func(worker, lo, hi int)
}

func newMergeJob(data []float32, size, workers int) *mergeJob {
	j := &mergeJob{
		data:    data,
		size:    size,
		partial: make([]float32, core.ChunkCount(len(data), size)),
		scratch: make([][]float32, workers),
	}
	j.run = j.chunk // the one allocation of the method value
	return j
}

func (j *mergeJob) chunk(worker, lo, hi int) {
	// Per-worker scratch: private to the goroutine for the whole chunk.
	tmp := append(j.scratch[worker][:0], j.data[lo:hi]...)
	j.scratch[worker] = tmp

	var sum float32
	kept := j.kept.Chunk(lo)
	for i, v := range tmp {
		sum = float32(sum + v)
		if v > 0.5 {
			*kept = append(*kept, int32(lo+i))
		}
	}
	j.partial[core.ChunkIndex(lo, j.size)] = sum
}

// do runs the loop on p and merges in chunk order. It returns the sum and
// an order-sensitive hash of the filtered list.
func (j *mergeJob) do(p *core.Pool) (float32, uint64) {
	j.kept.Reset(len(j.data), j.size)
	p.For(len(j.data), j.size, j.run)

	var sum float32
	for _, s := range j.partial {
		sum = float32(sum + s)
	}
	j.merged = j.kept.AppendTo(j.merged[:0])
	hash := uint64(14695981039346656037)
	for _, k := range j.merged {
		hash = (hash ^ uint64(uint32(k))) * 1099511628211
	}
	return sum, hash
}

func mergeData(n int) []float32 {
	r := rand.New(rand.NewPCG(1, 2))
	data := make([]float32, n)
	scale := [...]float32{1e-3, 1, 1e3, 1e7}
	for i := range data {
		data[i] = float32(r.NormFloat64()) * scale[r.IntN(len(scale))]
	}
	return data
}

// TestPoolSerialAndParallelAgree is the determinism gate: an order-sensitive
// merge gives bit-identical results on one lane and on many, run after run.
func TestPoolSerialAndParallelAgree(t *testing.T) {
	const n, size = 10_000, 64
	data := mergeData(n)

	// The reference is computed without a pool, chunk by chunk in order.
	var wantSum, reversed float32
	var wantKept []int32
	chunks := core.ChunkCount(n, size)
	partial := make([]float32, chunks)
	for c := range chunks {
		for i := c * size; i < min(n, (c+1)*size); i++ {
			partial[c] = float32(partial[c] + data[i])
			if data[i] > 0.5 {
				wantKept = append(wantKept, int32(i))
			}
		}
	}
	for c := range chunks {
		wantSum = float32(wantSum + partial[c])
		reversed = float32(reversed + partial[chunks-1-c])
	}
	if wantSum == reversed {
		t.Fatal("the test data does not make the sum depend on merge order; the test would prove nothing")
	}

	serial := newMergeJob(data, size, 1)
	serialSum, serialHash := serial.do(realPool(t, 1))
	if serialSum != wantSum || !slices.Equal(serial.merged, wantKept) {
		t.Fatalf("serial pool: sum %v and %d kept, want %v and %d", serialSum, len(serial.merged), wantSum, len(wantKept))
	}

	for _, workers := range []int{2, 3, 4, 8} {
		p := realPool(t, workers)
		j := newMergeJob(data, size, workers)
		for run := range 200 {
			sum, hash := j.do(p)
			if sum != serialSum || hash != serialHash {
				t.Fatalf("workers=%d run %d: sum %v hash %x, serial gave %v %x", workers, run, sum, hash, serialSum, serialHash)
			}
		}
		if !slices.Equal(j.merged, wantKept) {
			t.Fatalf("workers=%d: merged list differs from the serial order", workers)
		}
	}
}

// TestPoolForAllocatesNothing is the allocation gate: a warmed-up loop, with
// its ordered merge, allocates nothing in serial or parallel mode.
func TestPoolForAllocatesNothing(t *testing.T) {
	const n, size = 10_000, 64
	data := mergeData(n)
	for _, workers := range []int{1, 4} {
		p := realPool(t, workers)

		j := newMergeJob(data, size, workers)
		for range 20 { // warm up: grow the buffers and the workers' scratch
			j.do(p)
		}
		if allocs := testing.AllocsPerRun(200, func() { j.do(p) }); allocs != 0 {
			t.Errorf("workers=%d: loop with a bound method value allocated %v times per run, want 0", workers, allocs)
		}

		// A closure allocates when it is created. Created once, outside the
		// loop that runs every frame, it costs nothing per call.
		var total atomic.Int64
		closure := func(_, lo, hi int) { total.Add(int64(hi - lo)) }
		if allocs := testing.AllocsPerRun(200, func() { p.For(n, size, closure) }); allocs != 0 {
			t.Errorf("workers=%d: loop with a reused closure allocated %v times per run, want 0", workers, allocs)
		}
		if total.Load()%n != 0 {
			t.Errorf("workers=%d: the closure loop covered %d items, not a multiple of %d", workers, total.Load(), n)
		}
	}
}

// TestPoolRunsInline covers the cases that run on the caller, chunk by
// chunk in index order with worker index 0.
func TestPoolRunsInline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, g := startPool(t, 4)

		// inOrder runs a loop and fails unless it ran inline.
		inOrder := func(name string, pool *core.Pool, n, size int, nested bool) {
			t.Helper()
			next := 0
			pool.For(n, size, func(worker, lo, hi int) {
				if worker != 0 || lo != next {
					t.Errorf("%s: chunk [%d,%d) on worker %d; want the chunk at %d on worker 0", name, lo, hi, worker, next)
				}
				if pool.BusyForTest() != nested {
					t.Errorf("%s: pool busy = %v inside the chunk, want %v", name, !nested, nested)
				}
				next = hi
			})
			if next != max(n, 0) {
				t.Errorf("%s: the loop covered [0,%d), want [0,%d)", name, next, n)
			}
		}

		one, err := core.NewPool(nil, 1)
		if err != nil {
			t.Fatalf("NewPool(nil, 1): %v", err)
		}
		inOrder("pool of 1", one, 100, 7, false)
		inOrder("zero Pool", new(core.Pool), 100, 7, false)
		inOrder("single chunk", p, 64, 64, false)
		inOrder("range below the chunk size", p, 3, 64, false)
		inOrder("empty range", p, 0, 8, false)
		inOrder("negative range", p, -5, 8, false)

		// A loop started from inside a chunk runs inline on that chunk's
		// goroutine, whichever lane it is.
		var inner atomic.Int32
		p.For(8, 1, func(_, lo, _ int) {
			next := 0
			p.For(10, 2, func(worker, ilo, ihi int) {
				if worker != 0 || ilo != next {
					t.Errorf("nested loop of chunk %d: chunk [%d,%d) on worker %d, want the chunk at %d on worker 0", lo, ilo, ihi, worker, next)
				}
				next = ihi
				inner.Add(int32(ihi - ilo))
			})
		})
		if inner.Load() != 80 {
			t.Errorf("nested loops covered %d items, want 80", inner.Load())
		}

		if err := g.Shutdown(time.Second); err != nil {
			t.Fatal(err)
		}
	})
}

// recoverPanicError runs fn and returns the *PanicError it panicked with.
func recoverPanicError(t *testing.T, fn func()) (pe *core.PanicError) {
	t.Helper()
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("no panic")
		}
		var ok bool
		if pe, ok = r.(*core.PanicError); !ok {
			t.Fatalf("panicked with %T (%v), want *core.PanicError", r, r)
		}
	}()
	fn()
	return nil
}

// TestPoolChunkPanic checks the panic policy: the loop finishes the chunks
// it started, then panics on the caller with the lowest panicking chunk,
// the same one a serial run reports, and the pool stays usable.
func TestPoolChunkPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parallel, g := startPool(t, 4)
		serial, _ := core.NewPool(nil, 1)

		for _, p := range []*core.Pool{serial, parallel} {
			var finished atomic.Int32
			var reached9 atomic.Bool
			pe := recoverPanicError(t, func() {
				p.For(16, 1, func(_, lo, _ int) {
					switch lo {
					case 5:
						// The lower chunk panics a second after the higher
						// one. For must wait for it and report it.
						time.Sleep(time.Second)
						panic(fmt.Sprintf("chunk %d", lo))
					case 9:
						reached9.Store(true)
						panic(fmt.Sprintf("chunk %d", lo))
					}
					finished.Add(1)
				})
			})
			if pe.Value != "chunk 5" {
				t.Errorf("workers=%d: panic value %v, want the lowest panicking chunk (chunk 5)", p.Workers(), pe.Value)
			}
			if !strings.Contains(string(pe.Stack), "pool_test.go") {
				t.Errorf("workers=%d: the stack does not point at the chunk function:\n%s", p.Workers(), pe.Stack)
			}
			// Serially the loop stops at chunk 5. In parallel the other
			// lanes run on while chunk 5 sleeps and reach chunk 9; every
			// chunk claimed before it (0-4 and 6-8) completes, and chunks
			// after it may or may not have been claimed by then.
			if p.Workers() == 1 && (finished.Load() != 5 || reached9.Load()) {
				t.Errorf("serial: %d chunks finished, chunk 9 reached = %v; want 5 and false", finished.Load(), reached9.Load())
			}
			if p.Workers() > 1 && (finished.Load() < 8 || !reached9.Load()) {
				t.Errorf("parallel: %d chunks finished, chunk 9 reached = %v; want at least 8 and true", finished.Load(), reached9.Load())
			}

			// The pool works again, on every lane.
			var sum atomic.Int64
			p.For(1000, 10, func(_, lo, hi int) { sum.Add(int64(hi - lo)) })
			if sum.Load() != 1000 {
				t.Errorf("workers=%d: after a panic the loop covered %d of 1000 items", p.Workers(), sum.Load())
			}
		}

		// A panic in a nested loop arrives once, not wrapped twice.
		pe := recoverPanicError(t, func() {
			parallel.For(4, 1, func(_, lo, _ int) {
				parallel.For(4, 1, func(_, ilo, _ int) {
					if lo == 2 && ilo == 3 {
						panic(errors.New("inner"))
					}
				})
			})
		})
		if err, ok := pe.Value.(error); !ok || err.Error() != "inner" {
			t.Errorf("nested panic value = %v, want the inner error itself", pe.Value)
		}

		if err := g.Shutdown(time.Second); err != nil {
			t.Fatalf("a chunk panic was reported as a task failure: %v", err)
		}
	})
}

// TestPoolConcurrentCallers runs loops from several goroutines at once.
// One of them gets the workers, the others run inline; all must be correct.
func TestPoolConcurrentCallers(t *testing.T) {
	p := realPool(t, 4)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			partial := make([]int64, core.ChunkCount(5000, 50))
			for run := range 300 {
				clear(partial)
				p.For(5000, 50, func(_, lo, hi int) {
					var s int64
					for i := lo; i < hi; i++ {
						s += int64(i)
					}
					partial[core.ChunkIndex(lo, 50)] += s
				})
				var sum int64
				for _, s := range partial {
					sum += s
				}
				if sum != 4999*5000/2 {
					t.Errorf("run %d: sum = %d", run, sum)
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestDefaultWorkers(t *testing.T) {
	for _, tc := range []struct{ procs, want int }{{1, 1}, {2, 2}, {3, 2}, {4, 2}, {8, 6}, {20, 18}} {
		if got := core.DefaultWorkersFor(tc.procs); got != tc.want {
			t.Errorf("%d processors: %d workers, want %d", tc.procs, got, tc.want)
		}
	}
}

func TestNewPoolArguments(t *testing.T) {
	if n := core.DefaultWorkers(); n < 1 {
		t.Fatalf("DefaultWorkers = %d, want at least 1", n)
	}
	if _, err := core.NewPool(nil, 4); !errors.Is(err, core.ErrPoolNoGroup) {
		t.Fatalf("NewPool(nil, 4) = %v, want ErrPoolNoGroup", err)
	}
	if _, err := core.NewPool(nil, 0); !errors.Is(err, core.ErrPoolNoGroup) {
		t.Fatalf("NewPool(nil, 0) = %v, want ErrPoolNoGroup whatever the default size is", err)
	}

	g := core.NewTaskGroup(context.Background(), "pool", nil)
	p, err := core.NewPool(g, 0)
	if err != nil || p.Workers() != core.DefaultWorkers() {
		t.Fatalf("NewPool(g, 0) = %d workers, %v; want DefaultWorkers", p.Workers(), err)
	}
	if runtime.GOARCH == "wasm" {
		// One thread: whatever is asked for, the pool is serial and starts
		// no goroutine.
		p8, err := core.NewPool(g, 8)
		if err != nil || p8.Workers() != 1 || core.DefaultWorkers() != 1 || len(g.Running()) != 0 {
			t.Fatalf("on wasm NewPool(g, 8) = %d workers, %v, with %v running; want a pool of 1 and no goroutines", p8.Workers(), err, g.Running())
		}
	}
	if err := g.Shutdown(10 * time.Second); err != nil {
		t.Fatal(err)
	}
	// A pool that starts goroutines cannot be built on a closed group. (On
	// wasm it starts none, so the group does not matter.)
	if _, err := core.NewPool(g, 4); runtime.GOARCH != "wasm" && !errors.Is(err, core.ErrTaskGroupClosed) {
		t.Fatalf("NewPool on a closed group = %v, want ErrTaskGroupClosed", err)
	}

	defer func() {
		if recover() == nil {
			t.Fatal("For with chunk size 0 did not panic")
		}
	}()
	p.For(10, 0, func(int, int, int) {})
}

func TestChunkBuffersReuse(t *testing.T) {
	var b core.ChunkBuffers[int]
	fill := func(n, size int) []int {
		b.Reset(n, size)
		if b.Chunks() != core.ChunkCount(n, size) || b.Len() != 0 {
			t.Fatalf("Reset(%d, %d): %d chunks holding %d items", n, size, b.Chunks(), b.Len())
		}
		// Fill the chunks back to front; the merge must still be in order.
		for lo := (b.Chunks() - 1) * size; lo >= 0; lo -= size {
			buf := b.Chunk(lo)
			for i := lo; i < min(n, lo+size); i++ {
				*buf = append(*buf, i)
			}
		}
		if b.Len() != n {
			t.Fatalf("Len = %d, want %d", b.Len(), n)
		}
		return b.AppendTo(nil)
	}
	for _, tc := range []struct{ n, size int }{{100, 8}, {10, 8}, {1000, 8}, {0, 8}, {64, 64}, {300, 7}} {
		got := fill(tc.n, tc.size)
		for i, v := range got {
			if v != i {
				t.Fatalf("n=%d size=%d: merged[%d] = %d; a stale or misplaced buffer", tc.n, tc.size, i, v)
			}
		}
		if len(got) != tc.n {
			t.Fatalf("n=%d size=%d: merged %d items", tc.n, tc.size, len(got))
		}
	}

	if got := b.AppendTo([]int{-1}); len(got) != 301 || got[0] != -1 || got[1] != 0 {
		t.Fatalf("AppendTo did not append after the existing items: %v...", got[:2])
	}
}

// cullJob is the benchmark's loop: a sphere-against-frustum test per item,
// with the visible indices collected per chunk and merged in order. It is
// the shape of the presentation work the pool exists for.
type cullJob struct {
	x, y, z, r []float32
	planes     [6][4]float32
	size       int
	visible    core.ChunkBuffers[uint32]
	merged     []uint32
	run        func(worker, lo, hi int)
}

func newCullJob(n, size int) *cullJob {
	rng := rand.New(rand.NewPCG(3, 4))
	j := &cullJob{size: size}
	for range n {
		j.x = append(j.x, rng.Float32()*200-100)
		j.y = append(j.y, rng.Float32()*200-100)
		j.z = append(j.z, rng.Float32()*200-100)
		j.r = append(j.r, rng.Float32()*2)
	}
	j.planes = [6][4]float32{
		{1, 0, 0, 60}, {-1, 0, 0, 60}, {0, 1, 0, 60}, {0, -1, 0, 60}, {0, 0, 1, 60}, {0, 0, -1, 60},
	}
	j.run = j.chunk
	return j
}

func (j *cullJob) chunk(_, lo, hi int) {
	out := j.visible.Chunk(lo)
	buf := *out
	x, y, z, r := j.x[lo:hi], j.y[lo:hi], j.z[lo:hi], j.r[lo:hi]
	for i := range x {
		inside := true
		for p := range j.planes {
			pl := &j.planes[p]
			if pl[0]*x[i]+pl[1]*y[i]+pl[2]*z[i]+pl[3] < -r[i] {
				inside = false
				break
			}
		}
		if inside {
			buf = append(buf, uint32(lo+i))
		}
	}
	*out = buf
}

func (j *cullJob) do(p *core.Pool) int {
	j.visible.Reset(len(j.x), j.size)
	p.For(len(j.x), j.size, j.run)
	j.merged = j.visible.AppendTo(j.merged[:0])
	return len(j.merged)
}

// benchSink keeps the benchmarks' results alive.
var benchSink int

// BenchmarkPoolFor measures a loop over 10,000 and 100,000 items at several
// pool sizes, and the fixed cost of a loop: a range that runs inline, and
// the smallest ranges that wake one worker and all of them.
func BenchmarkPoolFor(b *testing.B) {
	const size = 256
	for _, n := range []int{10_000, 100_000} {
		for _, workers := range []int{1, 2, 4, 8} {
			b.Run(fmt.Sprintf("items=%d/workers=%d", n, workers), func(b *testing.B) {
				p := realPool(b, workers)
				j := newCullJob(n, size)
				j.do(p)
				b.ReportAllocs()
				for b.Loop() {
					benchSink = j.do(p)
				}
			})
		}
	}

	var count atomic.Int64
	empty := func(_, lo, hi int) { count.Add(int64(hi - lo)) }
	for _, tc := range []struct {
		name    string
		n, size int
	}{
		{"overhead/inline/chunks=1", 1, size},
		{"overhead/wake-one/chunks=2", 2, 1},
		{"overhead/wake-all/chunks=4", 4, 1},
	} {
		b.Run(tc.name, func(b *testing.B) {
			p := realPool(b, 4)
			b.ReportAllocs()
			for b.Loop() {
				p.For(tc.n, tc.size, empty)
			}
		})
	}
}

// A worker finishing a chunk can leave the rest to the caller. Shutdown
// need not wait for a long loop to complete or abandon any of its work.
func TestPoolShutdownDuringLoop(t *testing.T) {
	needThreads(t)
	synctest.Test(t, func(t *testing.T) {
		p, g := startPool(t, 2)
		var calls [2]int
		done := make(chan struct{})
		go func() {
			p.For(100, 1, func(worker, lo, hi int) {
				calls[worker]++
				time.Sleep(10 * time.Millisecond)
			})
			close(done)
		}()
		synctest.Wait() // both lanes are in their first chunk
		if err := g.Shutdown(100 * time.Millisecond); err != nil {
			t.Errorf("worker did not stop between chunks: %v", err)
		}
		<-done
		if calls != [2]int{99, 1} {
			t.Errorf("chunks by lane = %v, want [99 1]", calls)
		}
	})
}
