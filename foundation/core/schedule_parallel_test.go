package core_test

import (
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// startWorkers returns a started App with regs registered and the given
// number of system workers, shut down when the test ends.
func startWorkers(t *testing.T, workers int, regs []reg) *core.App {
	t.Helper()
	app := newApp(t, regs)
	if err := app.SetSystemWorkers(workers); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	return app
}

// alone marks a system that runs by itself.
func alone(s *core.System) { s.Alone = true }

func TestSystemBatches(t *testing.T) {
	pos, vel := core.T[position](), core.T[velocity]()
	grid, clock := core.T[*navGrid](), core.T[*tickClock]()
	hit, sfx := core.T[hitEvent](), core.T[sfxEvent]()
	tests := []struct {
		name string
		regs []reg
		want [][]string
	}{{
		name: "independent systems share a batch",
		regs: []reg{
			fixed("a", writes(pos)), fixed("b", writes(vel)), fixed("c", writesRes(grid)), fixed("d", readsRes(clock)),
		},
		want: [][]string{{"a", "b", "c", "d"}},
	}, {
		name: "readers share, a writer follows",
		regs: []reg{
			fixed("r1", reads(pos)), fixed("r2", reads(pos)), fixed("w", writes(pos), after("r1", "r2")),
		},
		want: [][]string{{"r1", "r2"}, {"w"}},
	}, {
		name: "an unrelated system joins the earliest batch",
		regs: []reg{
			fixed("a", writes(pos)), fixed("b", reads(pos), after("a")), fixed("c", writes(vel)),
		},
		want: [][]string{{"a", "c"}, {"b"}},
	}, {
		name: "After orders systems that do not conflict",
		regs: []reg{
			fixed("a", writes(pos)), fixed("b", writes(vel), after("a")), fixed("c", writes(vel), after("b")),
		},
		want: [][]string{{"a"}, {"b"}, {"c"}},
	}, {
		name: "order goes through systems in other batches",
		regs: []reg{
			fixed("a", writes(pos)), fixed("b", reads(pos), after("a")), fixed("c", writes(pos), after("b")), fixed("d", writes(vel)),
		},
		want: [][]string{{"a", "d"}, {"b"}, {"c"}},
	}, {
		name: "two emitters of one event do not share a batch",
		regs: []reg{
			fixed("e1", emits(hit)), fixed("e2", emits(hit)), fixed("e3", emits(sfx)), fixed("c", consumes(hit)),
		},
		want: [][]string{{"c", "e1", "e3"}, {"e2"}},
	}, {
		name: "exclusive, alone and undeclared systems run by themselves",
		regs: []reg{
			fixed("a", writes(pos)),
			fixed("b", emits(hit), exclusive, after("a"), before("c", "d", "e", "g")),
			fixed("c", writes(vel)),
			fixed("d", writesRes(grid), alone),
			fixed("e", readsRes(clock)),
			fixed("f"),
			fixed("g", readsRes(clock)),
		},
		want: [][]string{{"a"}, {"b"}, {"c"}, {"d"}, {"e"}, {"f"}, {"g"}},
	}, {
		name: "a system after an alone one cannot move before it",
		regs: []reg{
			fixed("a", reads(pos)), fixed("b", writesRes(grid), alone), fixed("e", reads(pos)), fixed("d", reads(vel), before("b")),
		},
		want: [][]string{{"a", "d"}, {"b"}, {"e"}},
	}}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := rand.New(rand.NewPCG(1, 2))
			for range 5 {
				app := start(t, shuffled(r, tc.regs))
				if got := app.SystemBatches(core.FixedUpdate); !slices.EqualFunc(got, tc.want, slices.Equal) {
					t.Fatalf("batches %v, want %v", got, tc.want)
				}
			}
		})
	}
}

// randDecl is a random system declaration for TestSystemBatchesValid:
// indices into its types list.
type randDecl struct {
	reads, writes, emits map[int]bool
	alone                bool
	after                []string
}

// conflicts reports a conflict the scheduler requires After or Before for.
func (a randDecl) conflicts(b randDecl) bool {
	for k := range 4 {
		if a.writes[k] && (b.writes[k] || b.reads[k]) || b.writes[k] && a.reads[k] {
			return true
		}
	}
	return false
}

// empty reports a system that declares nothing, which runs alone.
func (a randDecl) empty() bool {
	return len(a.reads)+len(a.writes)+len(a.emits) == 0
}

// overlaps reports two systems that may not share a batch.
func (a randDecl) overlaps(b randDecl) bool {
	if a.alone || b.alone || a.empty() || b.empty() || a.conflicts(b) {
		return true
	}
	for k := range a.emits {
		if b.emits[k] {
			return true
		}
	}
	return false
}

// TestSystemBatchesValid checks the batch rules on random system sets:
// every system appears once; no two systems of a batch conflict, emit one
// event type, are ordered by After or Before, or include one that runs
// alone; and of two systems that may not share a batch, the one first in
// canonical order runs in an earlier batch.
func TestSystemBatchesValid(t *testing.T) {
	types := []core.TypeID{core.T[position](), core.T[velocity](), core.T[*navGrid](), core.T[*tickClock](), core.T[hitEvent](), core.T[sfxEvent]()}
	name := func(i int) string { return fmt.Sprintf("s%02d", i) }
	r := rand.New(rand.NewPCG(3, 4))
	for round := range 300 {
		n := 2 + r.IntN(14)
		decls := make([]randDecl, n)
		regs := make([]reg, n)
		for i := range decls {
			d := randDecl{reads: map[int]bool{}, writes: map[int]bool{}, emits: map[int]bool{}}
			for range r.IntN(3) {
				k := r.IntN(4)
				if r.IntN(2) == 0 {
					d.reads[k] = true
				} else {
					d.writes[k] = true
				}
			}
			if r.IntN(3) == 0 {
				d.emits[4+r.IntN(2)] = true
			}
			d.alone = r.IntN(12) == 0
			// Order every conflict, and add a few plain constraints.
			for j := range i {
				if d.conflicts(decls[j]) || r.IntN(10) == 0 {
					d.after = append(d.after, name(j))
				}
			}
			decls[i] = d
			opts := []func(*core.System){after(d.after...)}
			for k := range d.reads {
				opts = append(opts, readsOf(types[k]))
			}
			for k := range d.writes {
				opts = append(opts, writesOf(types[k]))
			}
			for k := range d.emits {
				opts = append(opts, emits(types[k]))
			}
			if d.alone {
				opts = append(opts, alone)
			}
			regs[i] = fixed(name(i), opts...)
		}
		app := start(t, shuffled(r, regs))
		pos := map[string]int{}
		for i, s := range app.SystemOrder(core.FixedUpdate) {
			pos[s] = i
		}
		batchOf := map[string]int{}
		for b, batch := range app.SystemBatches(core.FixedUpdate) {
			for _, s := range batch {
				if _, dup := batchOf[s]; dup {
					t.Fatalf("round %d: %s is in two batches", round, s)
				}
				batchOf[s] = b
			}
		}
		if len(batchOf) != n {
			t.Fatalf("round %d: %d systems in batches, want %d", round, len(batchOf), n)
		}
		// follows[i][j]: i must run after j, directly or through others.
		follows := make([][]bool, n)
		for i := range n {
			follows[i] = make([]bool, n)
			for _, a := range decls[i].after {
				var j int
				fmt.Sscanf(a, "s%d", &j)
				follows[i][j] = true
			}
		}
		for k := range n {
			for i := range n {
				for j := range n {
					if follows[i][k] && follows[k][j] {
						follows[i][j] = true
					}
				}
			}
		}
		for i := range n {
			for j := range n {
				a, b := name(i), name(j)
				if i == j || !(follows[i][j] || follows[j][i] || decls[i].overlaps(decls[j])) {
					continue
				}
				if batchOf[a] == batchOf[b] {
					t.Fatalf("round %d: %s and %s share batch %d but must be ordered", round, a, b, batchOf[a])
				}
				if pos[a] < pos[b] && batchOf[a] > batchOf[b] {
					t.Fatalf("round %d: %s comes before %s in canonical order but runs in batch %d, after %d", round, a, b, batchOf[a], batchOf[b])
				}
			}
		}
	}
}

func readsOf(id core.TypeID) func(*core.System) {
	return func(s *core.System) {
		if isRes(id) {
			s.ReadsRes = append(s.ReadsRes, id)
		} else {
			s.Reads = append(s.Reads, id)
		}
	}
}

func writesOf(id core.TypeID) func(*core.System) {
	return func(s *core.System) {
		if isRes(id) {
			s.WritesRes = append(s.WritesRes, id)
		} else {
			s.Writes = append(s.Writes, id)
		}
	}
}

func isRes(id core.TypeID) bool { return strings.HasPrefix(id.String(), "*") }

// parallelScene is a stage of systems that each own a resource, plus
// readers and event emitters, whose results depend on the order of the
// systems they must follow. state hashes all of it.
type parallelScene struct {
	cells [6][]float64
	log   []hitEvent // what the consumer saw, tick by tick
}

type cellRes[T any] struct{ v []float64 }

func (sc *parallelScene) regs() []reg {
	step := func(v []float64, salt float64) {
		for i := range v {
			v[i] = math.Sin(v[i]+salt) + 0.5*math.Sqrt(math.Abs(v[i]))
		}
	}
	type (
		c0 struct{}
		c1 struct{}
		c2 struct{}
		c3 struct{}
		c4 struct{}
		c5 struct{}
	)
	res := []core.TypeID{core.T[*cellRes[c0]](), core.T[*cellRes[c1]](), core.T[*cellRes[c2]](), core.T[*cellRes[c3]](), core.T[*cellRes[c4]](), core.T[*cellRes[c5]]()}
	hit := core.T[hitEvent]()
	var out []reg
	for k := range sc.cells {
		out = append(out, fixed(fmt.Sprintf("cell.%d", k), writesRes(res[k]), emits(hit), run(func(c *core.SystemCtx) {
			step(sc.cells[k], float64(k)+float64(c.Time().Tick))
			c.Emit(hitEvent{a: uint32(k), b: uint32(c.Time().Tick)})
		})))
	}
	// mix.k reads cell k and cell k+1 and writes cell k+2's neighbour
	// sum into its own cell after both: an order the batches must keep.
	for k := range 3 {
		order := after(fmt.Sprintf("cell.%d", k), fmt.Sprintf("cell.%d", k+1), fmt.Sprintf("cell.%d", k+3))
		if k >= 2 {
			order = after(fmt.Sprintf("cell.%d", k), fmt.Sprintf("cell.%d", k+1), fmt.Sprintf("cell.%d", k+3), fmt.Sprintf("mix.%d", k-2))
		}
		out = append(out, fixed(fmt.Sprintf("mix.%d", k), readsRes(res[k], res[k+1]), writesRes(res[k+3]), order,
			run(func(c *core.SystemCtx) {
				for i := range sc.cells[k+3] {
					sc.cells[k+3][i] += sc.cells[k][i] * sc.cells[k+1][i]
				}
			})))
	}
	out = append(out, fixed("watch", consumes(hit), run(func(c *core.SystemCtx) {
		sc.log = append(sc.log, c.Events[hitEvent]()...)
	})))
	return out
}

func (sc *parallelScene) state() uint64 {
	h := fnv.New64a()
	var b [8]byte
	for _, v := range sc.cells {
		for _, f := range v {
			bits := math.Float64bits(f)
			for i := range b {
				b[i] = byte(bits >> (8 * i))
			}
			h.Write(b[:])
		}
	}
	for _, e := range sc.log {
		fmt.Fprint(h, e.a, e.b, ";")
	}
	return h.Sum64()
}

// TestParallelDeterminism runs the same scene for many ticks with 1, 2 and
// 8 workers and compares the state after every tick, bit for bit.
func TestParallelDeterminism(t *testing.T) {
	const ticks = 200
	var want []uint64
	for _, workers := range []int{1, 2, 8} {
		t.Run(fmt.Sprint("workers=", workers), func(t *testing.T) {
			sc := &parallelScene{}
			for k := range sc.cells {
				sc.cells[k] = make([]float64, 512)
				for i := range sc.cells[k] {
					sc.cells[k][i] = float64(i*(k+1)) * 1e-3
				}
			}
			app := startWorkers(t, workers, sc.regs())
			if workers > 1 && len(app.SystemBatches(core.FixedUpdate)) >= app.SystemCount() {
				t.Fatalf("no batch runs systems in parallel: %v", app.SystemBatches(core.FixedUpdate))
			}
			var got []uint64
			for range ticks {
				app.Clock().RequestTicks(1)
				if err := app.Frame(0); err != nil {
					t.Fatal(err)
				}
				got = append(got, sc.state())
			}
			if want == nil {
				want = got
				return
			}
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("tick %d: state %016x, want %016x as with one worker", i+1, got[i], want[i])
				}
			}
		})
	}
}

// TestParallelEventOrder: events of one type emitted by systems that would
// otherwise share a batch reach the consumer in canonical order, whatever
// the number of workers and however long each emitter takes.
func TestParallelEventOrder(t *testing.T) {
	hit := core.T[hitEvent]()
	for _, workers := range []int{1, 2, 8} {
		t.Run(fmt.Sprint("workers=", workers), func(t *testing.T) {
			var regs []reg
			for k := range 8 {
				regs = append(regs, fixed(fmt.Sprintf("emit.%d", k), emits(hit), run(func(c *core.SystemCtx) {
					time.Sleep(time.Duration(7-k) * 100 * time.Microsecond) // the last emitter finishes first
					c.Emit(hitEvent{a: uint32(k)})
					c.Emit(hitEvent{a: uint32(k), b: 1})
				})))
			}
			var seen []hitEvent
			regs = append(regs, fixed("read", consumes(hit), run(func(c *core.SystemCtx) { seen = append(seen, c.Events[hitEvent]()...) })))
			app := startWorkers(t, workers, regs)
			for range 2 {
				app.Clock().RequestTicks(1)
				if err := app.Frame(0); err != nil {
					t.Fatal(err)
				}
			}
			if len(seen) != 16 {
				t.Fatalf("consumer saw %d events, want 16", len(seen))
			}
			for i, e := range seen {
				if e.a != uint32(i/2) || e.b != uint32(i%2) {
					t.Fatalf("event %d is %+v: events not in canonical order: %v", i, e, seen)
				}
			}
		})
	}
}

// TestParallelPanic: a panic in a parallel batch is raised on the caller
// with its own value once the batch has ended; the first panicking system
// in canonical order wins, as in a serial run; the schedule is poisoned.
func TestParallelPanic(t *testing.T) {
	var ran atomic.Int32
	var regs []reg
	for k := range 6 {
		regs = append(regs, fixed(fmt.Sprintf("s.%d", k), writesRes(resN(k)), run(func(*core.SystemCtx) {
			ran.Add(1)
			if k == 2 || k == 4 {
				time.Sleep(time.Duration(5-k) * time.Millisecond)
				panic(fmt.Sprint("boom ", k))
			}
		})))
	}
	app := startWorkers(t, 4, regs)
	if b := app.SystemBatches(core.FixedUpdate); len(b) != 1 {
		t.Fatalf("batches %v, want one", b)
	}
	got := func() (r any) {
		defer func() { r = recover() }()
		_ = app.RunStage(core.FixedUpdate)
		return nil
	}()
	if got != "boom 2" {
		t.Fatalf("RunStage panicked with %v, want boom 2", got)
	}
	if n := ran.Load(); n < 3 {
		t.Fatalf("%d systems ran, want at least the three up to the panic", n)
	}
	if err := app.RunStage(core.FixedUpdate); !errors.Is(err, core.ErrLifecycle) {
		t.Fatalf("RunStage after a panic: %v, want ErrLifecycle", err)
	}
}

// resN returns the TypeID of a resource type of its own for each n < 8.
func resN(n int) core.TypeID {
	type (
		r0 struct{}
		r1 struct{}
		r2 struct{}
		r3 struct{}
		r4 struct{}
		r5 struct{}
		r6 struct{}
		r7 struct{}
	)
	return []core.TypeID{core.T[*r0](), core.T[*r1](), core.T[*r2](), core.T[*r3](), core.T[*r4](), core.T[*r5](), core.T[*r6](), core.T[*r7]()}[n]
}

// TestParallelShutdown: a system in a parallel batch that requests
// shutdown stops the stage: no later batch runs, RunStage returns
// ErrLifecycle, and the scheduler's worker goroutines are gone.
func TestParallelShutdown(t *testing.T) {
	var app *core.App
	var later atomic.Bool
	regs := []reg{
		fixed("a", writesRes(resN(0)), run(func(*core.SystemCtx) { _ = app.Shutdown() })),
		fixed("b", writesRes(resN(1))),
		fixed("c", writesRes(resN(0)), after("a"), run(func(*core.SystemCtx) { later.Store(true) })),
	}
	others := groupCount(t, "core.systems") // of Apps other tests left running
	app = startWorkers(t, 4, regs)
	if len(app.SystemBatches(core.FixedUpdate)) != 2 {
		t.Fatalf("batches %v, want two", app.SystemBatches(core.FixedUpdate))
	}
	waitGroup(t, "core.systems", func(n int) bool { return n == others+3 })
	if err := app.RunStage(core.FixedUpdate); !errors.Is(err, core.ErrLifecycle) {
		t.Fatalf("RunStage: %v, want ErrLifecycle", err)
	}
	if later.Load() {
		t.Fatal("a system of a later batch ran after shutdown was requested")
	}
	waitGroup(t, "core.systems", func(n int) bool { return n == others })
}

// groupCount returns how many goroutines labelled with task group name run.
func groupCount(t *testing.T, name string) int {
	t.Helper()
	n := 0
	for _, rec := range profileRecords(t, "goroutine") {
		if labelled(rec, name, false) {
			var c int
			if _, err := fmt.Sscanf(rec, "%d @", &c); err != nil {
				t.Fatalf("goroutine profile record without a count: %q", rec)
			}
			n += c
		}
	}
	return n
}

// waitGroup waits until ok holds for the number of goroutines of task group
// name.
func waitGroup(t *testing.T, name string, ok func(n int) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		n := groupCount(t, name)
		if ok(n) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines of task group %s", n, name)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestParallelDoFromSystem: app.Do from a system on a worker goroutine is
// recognised and panics with ErrDoDeadlock, as on the caller.
func TestParallelDoFromSystem(t *testing.T) {
	var app *core.App
	do := func(*core.SystemCtx) {
		time.Sleep(time.Millisecond)
		_ = app.Do(t.Context(), func() error { return nil })
	}
	var regs []reg
	for k := range 4 {
		regs = append(regs, fixed(fmt.Sprintf("s.%d", k), writesRes(resN(k)), run(do)))
	}
	app = startWorkers(t, 4, regs)
	r := func() (r any) {
		defer func() { r = recover() }()
		_ = app.RunStage(core.FixedUpdate)
		return nil
	}()
	if err, ok := r.(error); !ok || !errors.Is(err, core.ErrDoDeadlock) {
		t.Fatalf("Do from a parallel system panicked with %v, want ErrDoDeadlock", r)
	}
}

// TestParallelObserver: the observer sees every system start and end once
// per run, from the goroutine that runs it.
func TestParallelObserver(t *testing.T) {
	var regs []reg
	for k := range 6 {
		regs = append(regs, fixed(fmt.Sprintf("s.%d", k), writesRes(resN(k))))
	}
	app := newApp(t, regs)
	o := &countObserver{}
	if err := app.SetSystemObserver(o); err != nil {
		t.Fatal(err)
	}
	if err := app.SetSystemWorkers(4); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	for range 50 {
		if err := app.RunStage(core.FixedUpdate); err != nil {
			t.Fatal(err)
		}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	for k := range 6 {
		if o.starts[k] != 50 || o.ends[k] != 50 {
			t.Fatalf("system %d: %d starts and %d ends, want 50", k, o.starts[k], o.ends[k])
		}
	}
}

type countObserver struct {
	mu           sync.Mutex
	starts, ends [8]int
}

func (o *countObserver) SystemStart(c *core.SystemCtx) {
	o.mu.Lock()
	o.starts[c.ID()]++
	o.mu.Unlock()
}

func (o *countObserver) SystemEnd(c *core.SystemCtx) {
	o.mu.Lock()
	o.ends[c.ID()]++
	o.mu.Unlock()
}

func TestSetSystemWorkersAfterStart(t *testing.T) {
	app := start(t, nil)
	if err := app.SetSystemWorkers(4); !errors.Is(err, core.ErrLifecycle) {
		t.Fatalf("SetSystemWorkers after Start: %v, want ErrLifecycle", err)
	}
}

// TestParallelUndeclaredAccess: checked mode catches an undeclared access
// in a parallel batch too, and it propagates as the AccessError.
func TestParallelUndeclaredAccess(t *testing.T) {
	regs := []reg{
		fixed("a", writesRes(resN(0))),
		fixed("b", writesRes(resN(1)), run(func(c *core.SystemCtx) { c.MustResource[*navGrid]() })),
	}
	app := startWorkers(t, 2, regs)
	r := func() (r any) {
		defer func() { r = recover() }()
		_ = app.RunStage(core.FixedUpdate)
		return nil
	}()
	if _, ok := r.(*core.AccessError); !ok {
		t.Fatalf("undeclared read in a parallel batch panicked with %v, want an *AccessError", r)
	}
}
