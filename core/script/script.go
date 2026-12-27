// Package script runs owner-bound coroutines in spawn order. The caller
// advances one scheduler per world from an exclusive fixed-tick system.
// Only Active may be called concurrently, by a watchdog.
package script

import (
	"fmt"
	"iter"
	"runtime/debug"
	"slices"
	"sync/atomic"
	"time"
	"uuid"
)

type ID uint64

// Identity is copied to diagnostics without exposing a coroutine stack.
type Identity struct {
	ID    ID
	Name  string
	Owner uuid.UUID
}

// Monitor stays valid across a scheduler rebuild. A new sequence
// distinguishes two resumes of the same script, even across restores.
type Monitor struct {
	active   atomic.Pointer[Identity]
	sequence atomic.Uint64
}

func (m *Monitor) Sample() (Identity, uint64) {
	n := m.sequence.Load()
	if id := m.active.Load(); id != nil && n == m.sequence.Load() {
		return *id, n
	}
	return Identity{}, 0
}

type Scheduler struct {
	driver           *Driver // owns every coroutine switch once bound
	onDriver         bool    // nested calls from scripts must stay on the worker
	captureStack     bool
	Monitor          *Monitor
	alive            func(uuid.UUID) bool
	list             []*routine
	byID             map[ID]*routine
	seq              ID
	now              uint64
	running, closing bool
	active           atomic.Pointer[Identity]
	current          *routine // whose stack executes; Kill nests one in another
	// Budget and OnOverrun only affect diagnostics, never tick order.
	Budget    time.Duration
	OnOverrun func(Identity, time.Duration)
}
type routine struct {
	Identity
	fn   func(*Ctx)
	wake uint64
	next func() (uint64, bool)
	stop func()
	dead bool
	// entered is set while its coroutine executes or waits in Kill for
	// another one.
	entered bool
}
type cancelled struct{}

// Ctx belongs exclusively to a running script. It must not escape it.
type Ctx struct {
	s     *Scheduler
	r     *routine
	yield func(uint64) bool
}

func New(alive func(uuid.UUID) bool) *Scheduler {
	if alive == nil {
		panic("script: nil owner lookup")
	}
	return &Scheduler{alive: alive, byID: make(map[ID]*routine)}
}

func (s *Scheduler) Active() (Identity, bool) {
	if id := s.active.Load(); id != nil {
		return *id, true
	}
	return Identity{}, false
}
func (s *Scheduler) Len() int { return len(s.byID) }

// Start schedules fn for the next resume pass, including when called by
// another script. IDs are never reused in the lifetime of a scheduler.
// Once the scheduler closes it starts nothing and returns 0, the ID of no
// script: a cleanup may start a follow-up without asking why it runs.
func (s *Scheduler) Start(owner uuid.UUID, name string, fn func(*Ctx)) ID {
	if owner == (uuid.UUID{}) || name == "" || fn == nil {
		panic("script: invalid start")
	}
	if s.closing {
		return 0
	}
	s.seq++
	r := &routine{Identity: Identity{s.seq, name, owner}}
	r.fn = fn
	s.list = append(s.list, r)
	s.byID[r.ID] = r
	return r.ID
}

// Kill unwinds defers immediately, even if the target is sleeping. A script
// that is killed by the cleanup of one it kills itself unwinds as soon as that
// cleanup is done: its own Kill call does not return.
func (s *Scheduler) Kill(id ID) {
	r := s.byID[id]
	if r == nil {
		return
	}
	if s.driver != nil && !s.onDriver {
		s.driver.call(request{s: s, kill: id})
		return
	}
	delete(s.byID, id)
	r.dead = true
	caller := s.current
	if r == caller {
		panic(cancelled{})
	}
	if r.stop == nil || r.entered {
		return
	}
	unwinding := caller != nil && caller.dead
	s.enter(r)
	defer s.leave(r, caller)
	r.stop()
	if caller != nil && caller.dead && !unwinding {
		panic(cancelled{})
	}
}

func (s *Scheduler) enter(r *routine) { s.current, r.entered = r, true }

func (s *Scheduler) leave(r, caller *routine) { s.current, r.entered = caller, false }

func (s *Scheduler) Tick(tick uint64) {
	if s.driver != nil && !s.onDriver {
		s.driver.Tick(s, tick)
		return
	}
	if s.running || s.closing || tick <= s.now {
		panic("script: non-sequential resume")
	}
	s.now = tick
	s.running = true
	defer func() {
		s.running = false
		s.active.Store(nil)
		s.list = slices.DeleteFunc(s.list, func(r *routine) bool { return r.dead })
	}()
	for _, r := range s.list {
		if r.dead {
			continue
		}
		if !s.alive(r.Owner) {
			s.Kill(r.ID)
			continue
		}
		if r.wake > tick {
			continue
		}
		s.resume(r)
	}
}

func (s *Scheduler) resume(r *routine) {
	// iter.Pull binds to the thread lock depth at creation. A window host
	// can take another OS-thread lock after Start. Create on the first
	// resume and stop from the same frame loop before it releases the lock.
	if r.next == nil {
		r.next, r.stop = iter.Pull(func(yield func(uint64) bool) {
			defer func() {
				if v := recover(); v != nil {
					if _, ok := v.(cancelled); !ok {
						// A worker rethrows through iter.Pull. Preserve the coroutine stack
						// before that transfer loses the original gameplay frames.
						if s.captureStack {
							panic(fmt.Errorf("script %s on %s: %v\n%s", r.Name, r.Owner, v, debug.Stack()))
						}
						panic(v)
					}
				}
			}()
			r.fn(&Ctx{s: s, r: r, yield: yield})
		})
	}

	if s.Monitor != nil {
		s.Monitor.sequence.Add(1)
		s.Monitor.active.Store(&r.Identity)
		defer s.Monitor.active.Store(nil)
	}
	s.active.Store(&r.Identity)
	defer s.active.Store(nil)
	var start time.Time
	if s.Budget > 0 && s.OnOverrun != nil {
		start = time.Now()
	}
	s.enter(r)
	defer s.leave(r, nil)
	wake, ok := r.next()
	if !ok {
		delete(s.byID, r.ID)
		r.dead = true
	} else {
		r.wake = wake
	}
	if !start.IsZero() {
		if elapsed := time.Since(start); elapsed > s.Budget {
			s.OnOverrun(r.Identity, elapsed)
		}
	}
}

// Close stops every coroutine before the world releases its resources. If a
// cleanup panics, the others still run before Close panics with its value.
func (s *Scheduler) Close() {
	if s.driver != nil && !s.onDriver && !s.closing {
		s.driver.Stop(s)
		return
	}
	if s.running {
		panic("script: close during resume")
	}
	s.closing = true
	var failure any
	for _, r := range s.list {
		func() {
			defer func() {
				if v := recover(); v != nil && failure == nil {
					failure = v
				}
			}()
			s.Kill(r.ID)
		}()
	}
	s.list = nil
	if failure != nil {
		panic(failure)
	}
}

func (c *Ctx) Owner() uuid.UUID { return c.r.Owner }
func (c *Ctx) Tick() uint64     { return c.s.now }
func (c *Ctx) Cancel()          { c.s.Kill(c.r.ID) }

// WaitTicks always yields. Zero, like one, resumes on the next tick.
func (c *Ctx) WaitTicks(n uint64) {
	wake := c.s.now + max(n, 1)
	if wake < c.s.now {
		panic("script: tick overflow")
	}
	if c.r.dead || !c.yield(wake) {
		panic(cancelled{})
	}
}

// Write cancels the script without calling fn if the target died.
func (c *Ctx) Write(target uuid.UUID, fn func()) {
	if c.r.dead || !c.s.alive(c.r.Owner) || !c.s.alive(target) {
		panic(cancelled{})
	}
	fn()
}
