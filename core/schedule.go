package core

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

// systemReg is a system as registered, before the schedule is built.
type systemReg struct {
	stage Stage
	sys   System
	index int    // registration index; used only in messages about nameless systems
	owner string // the plugin whose Build registered it; "" outside Build
}

// sysNode is one system in a built schedule.
type sysNode struct {
	run func(*SystemCtx)
	ctx SystemCtx
}

// schedule is the built, immutable plan for running systems: one canonical
// serial order per stage, and the parallel batches that order splits into.
// Only the running flags and the state of the batch being run change after
// it is built.
type schedule struct {
	stages  [stageCount][]sysNode
	batches [stageCount]stageBatches
	hash    uint64
	running bool // a stage is running, or a system panicked and never returned
	// shutdown is set when a system requested teardown: no system starts
	// after it is set. Systems of a parallel batch may set it at once.
	shutdown atomic.Bool
	// active is cleared even after a panic. Shutdown uses it to tell a
	// poisoned stage from an active one. App.Do checks it across goroutines.
	active atomic.Bool
	// observer, if set, is told when each system starts and ends.
	observer SystemObserver

	// pool runs parallel batches; nil runs every stage serially.
	pool *Pool
	// mu guards the App's resource registry and the event bus's queue map
	// while a parallel batch runs (see SystemCtx.shared).
	mu sync.RWMutex
	// The batch being run: the stage's nodes and the indices of the
	// batch's members among them. Set by the caller of RunStage between
	// batches, read by the lanes.
	nodes []sysNode
	batch []int32
	// runChunk is s.runMembers, made once so that Pool.For gets a func
	// value without an allocation per batch.
	runChunk func(worker, lo, hi int)
	// failAt is the lowest index in the batch of a member that panicked,
	// or noFailure; failVal is what it panicked with. Written under failMu.
	failAt  atomic.Int64
	failMu  sync.Mutex
	failVal any
}

// noFailure is schedule.failAt while no member of the batch has panicked.
const noFailure = math.MaxInt64

// stageBatches is a stage's systems grouped for parallel execution: order
// lists node indices batch by batch, each batch in canonical order, and
// ends holds the end of each batch in order. No two systems of one batch
// overlap (see accessSet.overlaps) or are ordered by After or Before.
type stageBatches struct {
	order []int32
	ends  []int32
}

// SetSystemWorkers sets how many systems may run at the same time: the
// number of lanes of the scheduler's worker pool, the goroutine that calls
// [App.RunStage] included. Zero or less selects [DefaultWorkers]. On
// js/wasm it is always 1. It fails with [ErrLifecycle] once Start has been
// called.
//
// With 1, the default, every stage runs its systems one after another in
// canonical order (see [App.SystemOrder]). With more, RunStage runs the
// stage batch by batch (see [App.SystemBatches]) and the systems of a batch
// at the same time, on worker goroutines it starts in Start and stops in
// Shutdown. The results are the same for every number of workers, bit for
// bit, as long as every system declares what it touches: no two systems of
// a batch conflict or emit the same event type, and of two systems that
// conflict, the one first in canonical order ends before the other starts.
// Checked mode (see [App.SetAccessChecks]) catches undeclared access
// through the SystemCtx; a race-detector run with several workers catches
// the rest. A system that may run on a worker must not call
// [runtime.Goexit], which t.FailNow does in a test.
func (a *App) SetSystemWorkers(n int) error {
	if a.state != stateNew {
		return fmt.Errorf("%w: SetSystemWorkers called on a %s app", ErrLifecycle, a.state)
	}
	if n <= 0 {
		n = DefaultWorkers()
	}
	if poolInline {
		n = 1
	}
	a.workers = n
	return nil
}

// SystemObserver is told when each system starts and ends, on the
// goroutine that runs it. Diagnostics use it for per-system trace regions
// and profiler labels. Both methods run on every system call of every
// frame, so they must be cheap and must not allocate in the steady state;
// they must not run stages or touch the world.
//
// With more than one worker (see [App.SetSystemWorkers]) the systems of a
// batch run at the same time, so the methods are called concurrently for
// different systems; calls for one system never overlap. Keep per-system
// state indexed by [SystemCtx.ID], sized from [App.SystemCount] in Init.
type SystemObserver interface {
	SystemStart(c *SystemCtx)
	SystemEnd(c *SystemCtx)
}

// SetSystemObserver installs o (nil removes it). There is one observer per
// App. It fails with [ErrLifecycle] once Start has finished; plugins call
// it from Build or Init.
func (a *App) SetSystemObserver(o SystemObserver) error {
	if a.state != stateNew && a.state != stateStarting {
		return fmt.Errorf("%w: SetSystemObserver called on a %s app (set it in Build or Init)", ErrLifecycle, a.state)
	}
	a.observer = o
	if a.sched != nil {
		a.sched.observer = o
	}
	return nil
}

// callSystem runs one system. It is never inlined, so its frame marks a
// system on any goroutine's stack: [App.Do] looks for it to refuse a call
// from a system, which would wait for a safe point that cannot come.
//
//go:noinline
func callSystem(run func(*SystemCtx), c *SystemCtx) { run(c) }

// stackScan is the scratch App.Do reads its caller's stack into. Calls are
// serialised: they are rare (Do while a stage is running) and short.
type stackScan struct {
	mu   sync.Mutex
	buf  []byte
	mark []byte // callSystem's name in a traceback, with "("
}

// calledFromSystem reports whether the calling goroutine is running a
// system: whether callSystem is on its stack. It reads the stack, which
// costs microseconds, so callers check first that a stage is running.
func (s *stackScan) calledFromSystem() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mark == nil {
		s.mark = []byte(runtime.FuncForPC(reflect.ValueOf(callSystem).Pointer()).Name() + "(")
		s.buf = make([]byte, 16<<10)
	}
	for {
		n := runtime.Stack(s.buf, false)
		if n < len(s.buf) || len(s.buf) >= 4<<20 {
			return bytes.Contains(s.buf[:n], s.mark)
		}
		s.buf = make([]byte, 2*len(s.buf)) // truncated: the frame may be further down
	}
}

// AddSystem registers s to run in stage. Plugins call it from Build.
//
// Nothing is validated here: every system is checked together when Start
// builds the schedule, and all problems are reported at once. AddSystem fails
// with [ErrLifecycle] once the schedule has been built, which happens after
// the last plugin's Build and before the first Init.
//
// The App keeps its own copy of the declarations.
func (a *App) AddSystem(stage Stage, s System) error {
	if a.state != stateNew && (a.state != stateStarting || a.sched != nil) {
		return fmt.Errorf("%w: AddSystem called on a %s app whose schedule is final (register systems in Build)", ErrLifecycle, a.state)
	}
	a.systems = append(a.systems, systemReg{stage: stage, sys: s.clone(), index: len(a.systems), owner: a.building})
	return nil
}

// SetAccessChecks turns checked mode on or off. In checked mode, which is the
// default, a system that touches something it did not declare panics with an
// *[AccessError]; see [SystemCtx]. A release composition root turns checks
// off; tests and development builds leave them on.
//
// It fails with [ErrLifecycle] once Start has been called.
func (a *App) SetAccessChecks(on bool) error {
	if a.state != stateNew {
		return fmt.Errorf("%w: SetAccessChecks called on a %s app", ErrLifecycle, a.state)
	}
	a.unchecked = !on
	return nil
}

// RunStage runs every system registered in stage once, one after another, in
// the stage's canonical order (see [App.SystemOrder]); with more than one
// worker, batch by batch, the systems of a batch at the same time (see
// [App.SetSystemWorkers] and [App.SystemBatches]), with the same results.
// The frame driver calls it for each stage of a frame, and once per tick
// for FixedUpdate.
//
// It allocates nothing itself. It fails with [ErrLifecycle] unless the App is
// running, and with [ErrInvalidStage] for a stage that does not exist.
// A request for [App.Shutdown] stops the stage and returns [ErrLifecycle]:
// no system starts after it, though systems of the same parallel batch that
// had started still finish.
//
// A panic in a system propagates unchanged: programmer errors panic, per the
// error policy. The schedule is then poisoned, because the world may be torn:
// every later RunStage fails with [ErrLifecycle]. Calling RunStage from
// inside a system fails the same way. A system that panics in a parallel
// batch is raised again on the goroutine that called RunStage, with the same
// value, after the rest of the batch has returned; its own stack is then
// lost, so run with one worker to see it.
func (a *App) RunStage(stage Stage) error {
	if a.state != stateRunning {
		return fmt.Errorf("%w: RunStage called on a %s app", ErrLifecycle, a.state)
	}
	if stage >= stageCount {
		return fmt.Errorf("%w: RunStage(%s)", ErrInvalidStage, stage)
	}
	s := a.sched
	if s.running {
		return fmt.Errorf("%w: RunStage(%s) called from inside a system, or after a system panicked", ErrLifecycle, stage)
	}
	if s.shutdown.Load() {
		return fmt.Errorf("%w: shutdown requested", ErrLifecycle)
	}
	s.running = true
	s.run(stage)
	s.running = false
	if s.shutdown.Load() {
		err := fmt.Errorf("%w: system requested shutdown", ErrLifecycle)
		if a.frame.updating {
			return err // let the tick driver unwind before releasing resources
		}
		return errors.Join(err, a.Shutdown())
	}
	return nil
}

func (s *schedule) run(stage Stage) {
	s.active.Store(true)
	defer s.active.Store(false)
	nodes := s.stages[stage]
	if s.pool != nil {
		s.runBatches(nodes, &s.batches[stage])
		return
	}
	if o := s.observer; o != nil {
		for i := range nodes {
			n := &nodes[i]
			o.SystemStart(&n.ctx)
			if !s.shutdown.Load() {
				callSystem(n.run, &n.ctx)
			}
			o.SystemEnd(&n.ctx)
			if s.shutdown.Load() {
				break
			}
		}
	} else {
		for i := range nodes {
			n := &nodes[i]
			callSystem(n.run, &n.ctx)
			if s.shutdown.Load() {
				break
			}
		}
	}
}

// runBatches runs a stage batch by batch. A batch of one system runs on the
// calling goroutine like a serial stage, and a panic in it propagates as it
// is. A larger batch runs on the pool, each lane taking the next member in
// canonical order; it ends when every member that started has returned.
// The batches before it have all ended, which orders everything a later
// batch reads after everything an earlier one wrote.
//
// If members panicked, the panic of the one first in canonical order is
// raised again on the caller, with the value it panicked with, once the
// batch has ended; members after it that had not started then do not run,
// and neither does any later batch.
func (s *schedule) runBatches(nodes []sysNode, b *stageBatches) {
	start := int32(0)
	for _, end := range b.ends {
		if s.shutdown.Load() {
			return
		}
		if end-start == 1 {
			s.runOne(&nodes[b.order[start]])
		} else {
			s.nodes, s.batch = nodes, b.order[start:end]
			s.pool.For(int(end-start), 1, s.runChunk)
			s.nodes, s.batch = nil, nil
			if s.failAt.Load() != noFailure {
				v := s.failVal
				s.failVal = nil
				s.failAt.Store(noFailure)
				panic(v)
			}
		}
		start = end
	}
}

// runOne runs one system, telling the observer.
func (s *schedule) runOne(n *sysNode) {
	if o := s.observer; o != nil {
		o.SystemStart(&n.ctx)
		if !s.shutdown.Load() {
			callSystem(n.run, &n.ctx)
		}
		o.SystemEnd(&n.ctx)
		return
	}
	callSystem(n.run, &n.ctx)
}

// runMembers is the Pool.For body of a parallel batch: it runs members lo
// to hi-1, except those after a member that panicked, and none once a
// system requested shutdown. The pool hands members out in index order, so
// every member before one that panicked has started or will start: the
// panic raised is that of the first member, in canonical order, that
// panics, as in a serial run.
func (s *schedule) runMembers(_, lo, hi int) {
	for k := lo; k < hi; k++ {
		if int64(k) > s.failAt.Load() || s.shutdown.Load() {
			return
		}
		s.runMember(k)
	}
}

// runMember runs member k of the batch and records its panic, if any.
func (s *schedule) runMember(k int) {
	defer func() {
		if r := recover(); r != nil {
			s.fail(k, r)
		}
	}()
	s.runOne(&s.nodes[s.batch[k]])
}

// fail records that member k panicked with r, keeping the member first in
// canonical order, and stops the lanes from starting members after it.
func (s *schedule) fail(k int, r any) {
	s.failMu.Lock()
	if int64(k) < s.failAt.Load() {
		s.failVal = r
		s.failAt.Store(int64(k))
	}
	s.failMu.Unlock()
}

// SystemCount returns the number of systems in the built schedule, across
// all stages: one more than the largest [SystemCtx.ID]. It is 0 until Start
// has built the schedule.
func (a *App) SystemCount() int {
	if a.sched == nil {
		return 0
	}
	n := 0
	for st := range a.sched.stages {
		n += len(a.sched.stages[st])
	}
	return n
}

// SystemOrder returns the names of stage's systems in canonical order: the
// order RunStage runs them in. It is nil until Start has built the schedule.
//
// The canonical order is a total order: After and Before constraints first,
// then name. It depends only on the set of registered systems, never on the
// order they were registered in.
func (a *App) SystemOrder(stage Stage) []string {
	if a.sched == nil || stage >= stageCount {
		return nil
	}
	nodes := a.sched.stages[stage]
	names := make([]string, len(nodes))
	for i := range nodes {
		names[i] = nodes[i].ctx.name
	}
	return names
}

// SystemBatches returns the names of stage's systems grouped as RunStage
// runs them when more than one worker is set (see [App.SetSystemWorkers]):
// batch by batch, each batch in canonical order. The systems of a batch run
// at the same time; a batch starts when the one before it has ended. It is
// nil until Start has built the schedule.
//
// The batches depend only on the set of registered systems and their
// declarations, never on the number of workers. Each system goes into the
// first batch after every system that comes before it in canonical order
// and that it must follow: one it is ordered after by After or Before, one
// it conflicts with, one that emits an event type it emits too, and any
// system that runs alone (see [System.Alone]); a system that runs alone
// also follows every system before it.
func (a *App) SystemBatches(stage Stage) [][]string {
	if a.sched == nil || stage >= stageCount {
		return nil
	}
	nodes, b := a.sched.stages[stage], &a.sched.batches[stage]
	out := make([][]string, len(b.ends))
	start := int32(0)
	for i, end := range b.ends {
		for _, k := range b.order[start:end] {
			out[i] = append(out[i], nodes[k].ctx.name)
		}
		start = end
	}
	return out
}

// SystemSetHash returns a hash of the built schedule: every stage's system
// names in canonical order. Two Apps have equal hashes exactly when they run
// the same systems in the same order (up to hash collisions), so a replay
// header can carry it to detect a recording made with a different system
// set. It is zero until Start has built the schedule.
//
// The hash is 64-bit FNV-1a over, for each stage in order and each of its
// systems in canonical order: the stage number as one byte, the length of
// the name as four little-endian bytes, and the name. Access declarations
// are not part of it.
func (a *App) SystemSetHash() uint64 {
	if a.sched == nil {
		return 0
	}
	return a.sched.hash
}

// schedNode is a system during schedule construction. Within a stage, nodes
// are held in name order, so "smallest index" means "smallest name".
type schedNode struct {
	name   string
	owner  string
	run    func(*SystemCtx)
	access accessSet
	alone  bool  // System.Alone, or the access set runs alone
	preds  []int // stage-local indices of systems that must run first; sorted, unique
}

// buildSchedule validates regs and builds the canonical order of every
// stage. Errors are collected per phase and returned together with
// [errors.Join]: first invalid and duplicate systems and bad order names,
// then cycles, then unordered conflicts. A later phase runs only when the
// earlier ones found nothing, because its answers would not be meaningful.
func buildSchedule(app *App, regs []systemReg, checked bool) (*schedule, error) {
	var errs []error

	// Work in name order (then stage, then registration index) so that
	// nothing below, including the order of reported errors, depends on
	// registration order.
	regs = slices.Clone(regs)
	slices.SortFunc(regs, func(a, b systemReg) int {
		return cmp.Or(cmp.Compare(a.sys.Name, b.sys.Name), cmp.Compare(a.stage, b.stage), cmp.Compare(a.index, b.index))
	})

	// Phase 1: each system on its own, and name uniqueness.
	type entry struct {
		placed bool // named, in a real stage, first of its name: its order names get checked
		node   int  // index among its stage's nodes; -1 if the system is invalid
	}
	entries := make([]entry, len(regs))
	seen := make(map[string]Stage, len(regs))  // stage of the first registration of each name
	placeOf := make(map[string]int, len(regs)) // name -> index in regs, for placed systems
	var stages [stageCount][]schedNode
	for i := range regs {
		r := &regs[i]
		s := &r.sys
		entries[i].node = -1
		if s.Name == "" {
			errs = append(errs, fmt.Errorf("%w: system at registration index %d (%s) has an empty name", ErrInvalidSystem, r.index, r.stage))
			continue
		}
		if first, dup := seen[s.Name]; dup {
			errs = append(errs, fmt.Errorf("%w: %q is registered more than once (in %s and %s)", ErrDuplicateSystem, s.Name, first, r.stage))
			continue
		}
		seen[s.Name] = r.stage
		ok := true
		fail := func(err error) {
			errs = append(errs, err)
			ok = false
		}
		if r.stage >= stageCount {
			fail(fmt.Errorf("%w: system %q is registered in %s", ErrInvalidStage, s.Name, r.stage))
		} else {
			entries[i].placed = true
			placeOf[s.Name] = i
		}
		if s.Run == nil {
			fail(fmt.Errorf("%w: system %q has no Run function", ErrInvalidSystem, s.Name))
		}
		for _, l := range []struct {
			field string
			ids   []TypeID
		}{
			{"Reads", s.Reads}, {"Writes", s.Writes},
			{"ReadsRes", s.ReadsRes}, {"WritesRes", s.WritesRes},
			{"Emits", s.Emits}, {"Consumes", s.Consumes},
		} {
			if slices.Contains(l.ids, TypeID{}) {
				fail(fmt.Errorf("%w: system %q lists the zero TypeID in %s", ErrInvalidSystem, s.Name, l.field))
			}
		}
		if ok {
			entries[i].node = len(stages[r.stage])
			access := newAccessSet(s)
			stages[r.stage] = append(stages[r.stage], schedNode{name: s.Name, owner: r.owner, run: s.Run, access: access, alone: s.Alone || access.alone()})
		}
	}

	// Phase 2: order constraints. They may only name systems of the same
	// stage; a name that is missing, or lives in another stage, is an error
	// rather than a constraint silently dropped.
	for i := range regs {
		if !entries[i].placed {
			continue // already reported, and it has no place to order
		}
		r := &regs[i]
		s := &r.sys
		nodes := stages[r.stage]
		self := entries[i].node
		// resolve returns the node a name in an order list refers to, or -1
		// when there is none; it reports the name if that is news.
		resolve := func(field, other string) int {
			if other == "" {
				errs = append(errs, fmt.Errorf("%w: system %q lists an empty name in %s", ErrInvalidSystem, s.Name, field))
				return -1
			}
			k, placed := placeOf[other]
			if !placed {
				if _, reported := seen[other]; !reported {
					errs = append(errs, fmt.Errorf("%w: system %q (%s) lists %q in %s, which is not registered",
						ErrUnknownSystem, s.Name, r.stage, other, field))
				}
				return -1
			}
			if regs[k].stage != r.stage {
				errs = append(errs, fmt.Errorf("%w: system %q (%s) lists %q in %s, which runs in %s; After and Before order systems within one stage",
					ErrUnknownSystem, s.Name, r.stage, other, field, regs[k].stage))
				return -1
			}
			return entries[k].node
		}
		for _, other := range s.After {
			if j := resolve("After", other); j >= 0 && self >= 0 {
				nodes[self].preds = append(nodes[self].preds, j)
			}
		}
		for _, other := range s.Before {
			if j := resolve("Before", other); j >= 0 && self >= 0 {
				nodes[j].preds = append(nodes[j].preds, self)
			}
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	// Phase 3: the canonical order of each stage, or its cycle.
	var orders [stageCount][]int
	for st := range stages {
		nodes := stages[st]
		for i := range nodes {
			slices.Sort(nodes[i].preds)
			nodes[i].preds = slices.Compact(nodes[i].preds)
		}
		order, pending := canonicalOrder(nodes)
		if len(order) < len(nodes) {
			errs = append(errs, findSystemCycle(Stage(st), nodes, pending))
			continue
		}
		orders[st] = order
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	// Phase 4: every conflicting pair must be ordered by the constraints,
	// directly or through other systems. Being adjacent in the canonical
	// order by name alone is not enough: a different system set (the editor's
	// against the headless build's) could then order the pair the other way.
	var befores [stageCount][]bitset
	for st := range stages {
		nodes := stages[st]
		before := ancestors(nodes, orders[st])
		befores[st] = before
		for i := range nodes {
			for j := i + 1; j < len(nodes); j++ {
				if before[i].has(j) || before[j].has(i) {
					continue
				}
				if keys, conflict := nodes[i].access.conflictsWith(&nodes[j].access); conflict {
					errs = append(errs, &ConflictError{
						Stage:   Stage(st),
						Systems: [2]string{nodes[i].name, nodes[j].name},
						Keys:    keys,
					})
				}
			}
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	sched := &schedule{hash: fnvOffset64, observer: app.observer}
	sched.runChunk = sched.runMembers
	sched.failAt.Store(noFailure)
	id := 0
	for st := range stages {
		nodes := stages[st]
		out := make([]sysNode, len(nodes))
		for k, i := range orders[st] {
			n := &nodes[i]
			out[k] = sysNode{run: n.run, ctx: SystemCtx{
				app:     app,
				name:    n.name,
				key:     SystemKey(n.name),
				plugin:  n.owner,
				id:      id,
				stage:   Stage(st),
				checked: checked,
				access:  n.access,
			}}
			sched.hash = hashSystem(sched.hash, Stage(st), n.name)
			id++
		}
		sched.stages[st] = out
		sched.batches[st] = planBatches(nodes, orders[st], befores[st])
	}
	return sched, nil
}

// planBatches groups a stage's systems for parallel execution; see
// [App.SystemBatches]. order is the canonical order and before the
// ancestor sets of nodes. The result refers to systems by their position
// in canonical order, which is their index in the built stage.
//
// Each system's batch is one more than the largest batch of the systems
// before it in canonical order that it must follow, so a system never
// shares a batch with, or runs before, one it must follow: their relative
// order is canonical. Systems that need no order between them commute,
// which makes running a batch in any order, or all at once, equivalent to
// running the stage in canonical order.
func planBatches(nodes []schedNode, order []int, before []bitset) stageBatches {
	batch := make([]int32, len(order)) // by position in order
	count := int32(0)
	for k, i := range order {
		b := int32(0)
		for kk := k - 1; kk >= 0; kk-- {
			j := order[kk]
			if batch[kk] >= b && (before[i].has(j) || nodes[i].alone || nodes[j].alone || nodes[i].access.overlaps(&nodes[j].access)) {
				b = batch[kk] + 1
			}
		}
		batch[k] = b
		count = max(count, b+1)
	}
	var plan stageBatches
	plan.order = make([]int32, 0, len(order))
	plan.ends = make([]int32, 0, count)
	for b := range count {
		for k := range order {
			if batch[k] == b {
				plan.order = append(plan.order, int32(k))
			}
		}
		plan.ends = append(plan.ends, int32(len(plan.order)))
	}
	return plan
}

// startWorkers turns parallel execution on for the built schedule when
// more than one worker is set and some stage has a batch of more than one
// system: it marks the systems of those batches as shared and starts the
// pool's goroutines in a task group of the App's own, which Shutdown
// stops with the plugins' groups.
func (a *App) startWorkers() error {
	s := a.sched
	if a.workers <= 1 {
		return nil
	}
	parallel := false
	for st := range s.batches {
		b := &s.batches[st]
		start := int32(0)
		for _, end := range b.ends {
			if end-start > 1 {
				parallel = true
				for _, k := range b.order[start:end] {
					s.stages[st][k].ctx.shared = true
				}
			}
			start = end
		}
	}
	if !parallel {
		return nil
	}
	g := NewTaskGroup(context.Background(), "core.systems", nil)
	a.run.groups = append(a.run.groups, ownedGroup{plugin: "core", g: g})
	pool, err := NewPool(g, a.workers)
	if err != nil {
		return err
	}
	s.pool = pool
	return nil
}

// canonicalOrder topologically sorts nodes, always emitting the ready node
// with the smallest index (the smallest name) first. It returns the order as
// node indices, and for each node how many predecessors were never emitted;
// the order is shorter than nodes exactly when there is a cycle.
func canonicalOrder(nodes []schedNode) (order, pending []int) {
	pending = make([]int, len(nodes))
	succs := make([][]int, len(nodes))
	for i := range nodes {
		pending[i] = len(nodes[i].preds)
		for _, p := range nodes[i].preds {
			succs[p] = append(succs[p], i)
		}
	}
	var ready []int // sorted
	for i := range nodes {
		if pending[i] == 0 {
			ready = append(ready, i)
		}
	}
	order = make([]int, 0, len(nodes))
	for len(ready) > 0 {
		i := ready[0]
		ready = ready[1:]
		order = append(order, i)
		for _, k := range succs[i] {
			pending[k]--
			if pending[k] == 0 {
				at, _ := slices.BinarySearch(ready, k)
				ready = slices.Insert(ready, at, k)
			}
		}
	}
	return order, pending
}

// findSystemCycle returns the cycle reached by walking from the unordered
// system with the smallest name along its smallest unordered predecessor.
// Every unordered system has at least one unordered predecessor, so the walk
// must revisit a node.
func findSystemCycle(stage Stage, nodes []schedNode, pending []int) *SystemCycleError {
	next := func(i int) int {
		for _, p := range nodes[i].preds { // sorted, so the first hit is the smallest
			if pending[p] > 0 {
				return p
			}
		}
		panic("core: unordered system has no unordered predecessor")
	}
	start := slices.IndexFunc(pending, func(n int) bool { return n > 0 })
	pos := make(map[int]int) // node -> position in path
	var path []int
	for i := start; ; i = next(i) {
		if at, ok := pos[i]; ok {
			path = path[at:]
			break
		}
		pos[i] = len(path)
		path = append(path, i)
	}
	// Rotate so the chain starts at its smallest name, for a canonical message.
	m := slices.Index(path, slices.Min(path))
	path = slices.Concat(path[m:], path[:m])

	names := make([]string, len(path))
	for k, i := range path {
		names[k] = nodes[i].name
	}
	return &SystemCycleError{Stage: stage, Systems: names}
}

// bitset is a fixed-size set of small integers.
type bitset []uint64

func (b bitset) set(i int)      { b[i/64] |= 1 << (i % 64) }
func (b bitset) has(i int) bool { return b[i/64]&(1<<(i%64)) != 0 }

// ancestors returns, for each node, the set of nodes that the constraints
// force to run before it, directly or transitively. order must be a
// topological order of nodes.
func ancestors(nodes []schedNode, order []int) []bitset {
	words := (len(nodes) + 63) / 64
	backing := make([]uint64, words*len(nodes))
	before := make([]bitset, len(nodes))
	for i := range before {
		before[i] = backing[i*words : (i+1)*words]
	}
	for _, i := range order {
		for _, p := range nodes[i].preds {
			before[i].set(p)
			for w, bits := range before[p] { // p precedes i in order, so before[p] is complete
				before[i][w] |= bits
			}
		}
	}
	return before
}

// 64-bit FNV-1a parameters.
const (
	fnvOffset64 = 14695981039346656037
	fnvPrime64  = 1099511628211
)

// hashSystem folds one system into the system-set hash.
func hashSystem(h uint64, stage Stage, name string) uint64 {
	mix := func(b byte) { h = (h ^ uint64(b)) * fnvPrime64 }
	mix(byte(stage))
	n := uint32(len(name))
	mix(byte(n))
	mix(byte(n >> 8))
	mix(byte(n >> 16))
	mix(byte(n >> 24))
	for i := range len(name) {
		mix(name[i])
	}
	return h
}
