package core

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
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
// serial order per stage. Only the running flags change after it is built.
type schedule struct {
	stages   [stageCount][]sysNode
	hash     uint64
	running  bool // a stage is running, or a system panicked and never returned
	shutdown bool // a system requested teardown after it returns
	// active is cleared even after a panic. Shutdown uses it to tell a
	// poisoned stage from an active one. App.Do checks it across goroutines.
	active atomic.Bool
	// observer, if set, is told when each system starts and ends.
	observer SystemObserver
}

// SystemObserver is told when each system starts and ends, on the
// goroutine that runs it. Diagnostics use it for per-system trace regions
// and profiler labels. Both methods run on every system call of every
// frame, so they must be cheap and must not allocate in the steady state;
// they must not run stages or touch the world.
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
// the stage's canonical order (see [App.SystemOrder]). The frame driver calls
// it for each stage of a frame, and once per tick for FixedUpdate.
//
// It allocates nothing itself. It fails with [ErrLifecycle] unless the App is
// running, and with [ErrInvalidStage] for a stage that does not exist.
// A request for [App.Shutdown] stops the stage and returns [ErrLifecycle].
//
// A panic in a system propagates unchanged: programmer errors panic, per the
// error policy. The schedule is then poisoned, because the world may be torn:
// every later RunStage fails with [ErrLifecycle]. Calling RunStage from
// inside a system fails the same way.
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
	if s.shutdown {
		return fmt.Errorf("%w: shutdown requested", ErrLifecycle)
	}
	s.running = true
	s.run(stage)
	s.running = false
	if s.shutdown {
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
	if o := s.observer; o != nil {
		for i := range nodes {
			n := &nodes[i]
			o.SystemStart(&n.ctx)
			if !s.shutdown {
				callSystem(n.run, &n.ctx)
			}
			o.SystemEnd(&n.ctx)
			if s.shutdown {
				break
			}
		}
	} else {
		for i := range nodes {
			n := &nodes[i]
			callSystem(n.run, &n.ctx)
			if s.shutdown {
				break
			}
		}
	}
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
			stages[r.stage] = append(stages[r.stage], schedNode{name: s.Name, owner: r.owner, run: s.Run, access: newAccessSet(s)})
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
	for st := range stages {
		nodes := stages[st]
		before := ancestors(nodes, orders[st])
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
	}
	return sched, nil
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
