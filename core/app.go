package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// lifecycleState tracks where an App is in its one-way lifecycle.
type lifecycleState uint8

const (
	stateNew      lifecycleState = iota // plugins may still be added
	stateStarting                       // inside Start: resolving, building, initializing
	stateRunning                        // every plugin initialized
	stateStopping                       // inside Shutdown or init-failure unwinding
	stateStopped                        // shut down after running
	stateFailed                         // Start failed; anything initialized was unwound
)

func (s lifecycleState) String() string {
	switch s {
	case stateNew:
		return "new"
	case stateStarting:
		return "starting"
	case stateRunning:
		return "running"
	case stateStopping:
		return "stopping"
	case stateStopped:
		return "stopped"
	case stateFailed:
		return "failed"
	}
	return fmt.Sprintf("lifecycleState(%d)", uint8(s))
}

// App is the microkernel: it owns the plugin list, resolves it into a
// lifecycle order, drives Build, Init and Shutdown, holds the typed resource
// registry plugins use to share services, and schedules the systems plugins
// register.
//
// An App is single-use: New, Start once, Shutdown once. Its methods are not
// synchronized; call them from the goroutine that drives the App. Plugins'
// lifecycle methods are called on that goroutine.
//
// The zero App is an empty, valid App.
//
//god3:scope
type App struct {
	plugins   []Plugin              // as registered
	order     []Plugin              // resolved lifecycle order, set by Start
	providers map[Capability]string // capability -> provider ID, set by Start
	deps      map[string][]string   // plugin ID -> the plugins it comes after, set by Start
	inited    int                   // order[:inited] are initialized and not yet shut down
	state     lifecycleState
	resources map[any]any // resourceKey[T] -> T
	systems   []systemReg // as registered
	sched     *schedule   // built by Start after the last Build
	unchecked bool        // access checks are off
	workers   int         // SetSystemWorkers; 0 and 1 run stages serially
	building  string      // the plugin whose Build is running, during Start
	observer  SystemObserver
	scan      stackScan  // App.Do's check for a call from a system
	frame     frameState // the frame loop: clock, simulation event bus, app state
	do        *DoQueue   // behind Do and Post; created by Start, closed by unwind
	sim       simState   // schemas, worlds and their command buses (world.go)
	run       runState   // run context, owned task groups, shutdown timeout (shutdown.go)
}

// NewApp returns an App holding plugins. Composition roots list every plugin
// explicitly here; nothing registers itself.
func NewApp(plugins ...Plugin) *App {
	return &App{plugins: slices.Clone(plugins)}
}

// AddPlugins appends plugins to the App. It fails with [ErrLifecycle] once
// Start has been called.
func (a *App) AddPlugins(plugins ...Plugin) error {
	if a.state != stateNew {
		return fmt.Errorf("%w: AddPlugins called on a %s app", ErrLifecycle, a.state)
	}
	a.plugins = append(a.plugins, plugins...)
	return nil
}

// Start resolves the plugins (see [Resolve]), calls Build on each in order,
// builds the schedule from the systems registered so far, then calls Init on
// each plugin in order.
//
// If resolution fails, no lifecycle method is called. If Build fails, Start
// stops there; no plugin has been initialized, so none is shut down. If Init
// fails on plugin k, the App is taken down as by [App.Shutdown], with
// plugins 0..k-1 shut down in reverse order and every task group created so
// far (plugin k's included) cancelled; the returned error joins the Init
// error with every error of the shutdown.
//
// Building the schedule gives every stage one canonical serial order of its
// systems (see [App.SystemOrder]). It fails, before any Init, if a system is
// invalid, if two share a name, if After or Before names a system that is
// not in the same stage or forms a cycle, or if two systems of one stage
// conflict (one writes what the other reads or writes) with nothing ordering
// them. Every such problem is reported, joined with [errors.Join].
//
// After a failed Start the App is finished: Shutdown is a no-op and Start
// cannot be retried. A panic in a lifecycle method propagates unchanged and
// nothing is unwound (programmer errors panic, per the error policy).
func (a *App) Start() error {
	if a.state != stateNew {
		return fmt.Errorf("%w: Start called on a %s app", ErrLifecycle, a.state)
	}
	a.state = stateStarting

	r, err := resolve(a.plugins)
	if err != nil {
		a.state = stateFailed
		return err
	}
	a.order, a.providers, a.deps = r.order, r.providers, r.deps

	// The per-tick input snapshot is a resource, so that the scheduler's
	// access checks see the systems that read it.
	a.SetResource[*InputSnapshot](a.frame.input.Snapshot())
	for _, p := range a.order {
		a.building = p.ID()
		err := p.Build(a)
		a.building = ""
		if err != nil {
			a.state = stateFailed
			return fmt.Errorf("core: build plugin %q: %w", p.ID(), err)
		}
	}
	sched, err := buildSchedule(a, a.systems, !a.unchecked)
	if err != nil {
		a.state = stateFailed
		return err
	}
	a.sched = sched
	// Before Init, so that goroutines a plugin starts in Init can use Do.
	a.do = newAppDoQueue(a)
	a.run.begin()
	if err := a.startWorkers(); err != nil {
		a.state = stateStopping
		shutdownErr := a.unwind()
		a.state = stateFailed
		return errors.Join(err, shutdownErr)
	}
	for _, p := range a.order {
		a.run.initing = p.ID()
		err := p.Init(a)
		a.run.initing = ""
		if err != nil {
			initErr := fmt.Errorf("core: init plugin %q: %w", p.ID(), err)
			a.state = stateStopping
			shutdownErr := a.unwind()
			a.state = stateFailed
			return errors.Join(initErr, shutdownErr)
		}
		a.inited++
	}
	a.state = stateRunning
	return nil
}

// Shutdown takes the App down in this order (blueprint §15.3):
//
//  1. It stops the simulation: [App.Stop] cancels [App.Context], so a
//     system blocked at a hand-off or a join returns; the Do queue is
//     closed, so a task waiting in Do is released; and the worlds are
//     destroyed. No frame runs again.
//  2. It drains the hand-offs: [Drainer.Drain] on every initialized plugin
//     that implements it, in reverse order.
//  3. It cancels every task group the plugins own ([App.NewTaskGroup]) and
//     waits for them, up to the shutdown timeout ([App.SetShutdownTimeout]).
//  4. It calls Shutdown on every initialized plugin in reverse order, on the
//     calling goroutine, which for a desktop program is the main thread.
//
// Every step runs even if an earlier one fails; all failures are returned
// together with [errors.Join].
//
// If a group still has running tasks at the timeout, a task is stuck (in a
// system call, say, or a driver), and anything its plugin holds may still be
// in use. That plugin's Shutdown is then skipped, and so is the Shutdown of
// every plugin it depends on, so that nothing the stuck task may touch is
// released. The error matches [ErrTaskTimeout] and names the group, its
// stuck tasks and the plugins skipped. The process cannot be cleaned up
// after that: the composition root reports the error and exits with a
// non-zero status, releasing nothing more.
//
// Shutdown on an App that never started, failed to start, or is already shut
// down does nothing and returns nil. A system may request shutdown: after
// the current system returns no further systems run. The enclosing stage
// or update completes shutdown and returns [ErrLifecycle] joined with any
// shutdown error. Other frame, world and lifecycle callbacks cannot shut
// down the app. Use [App.RequestQuit] to exit between frames.
func (a *App) Shutdown() error {
	switch a.state {
	case stateNew, stateStopped, stateFailed:
		return nil
	case stateRunning:
		if a.sched.active.Load() && a.sim.callbacks == 0 {
			a.sched.shutdown.Store(true)
			return nil
		}
		if a.frame.updating || a.sim.callbacks != 0 {
			return fmt.Errorf("%w: Shutdown during dispatch", ErrLifecycle)
		}
	default:
		return fmt.Errorf("%w: Shutdown called on a %s app", ErrLifecycle, a.state)
	}
	a.state = stateStopping
	err := a.unwind()
	a.state = stateStopped
	return err
}

// Do runs fn on the goroutine that drives the App, at the next frame's safe
// point (the start of the update half, before the PreUpdate systems), and
// waits for it, like [DoQueue.Do]. It is for code on other goroutines, such
// as a TaskGroup task or an editor connection, that must touch the world or
// resources. It returns fn's error, ctx's error if ctx ends first, or an
// error if the queue is full, the App has shut down, or Start has not run.
// Calling Do from inside a thunk or from a system would wait for a safe
// point that cannot come, so it panics with an error wrapping
// [ErrDoDeadlock]. Code on a worker goroutine that a system waits for
// (Pool.For) is not recognised and must not call Do either.
func (a *App) Do(ctx context.Context, fn func() error) error {
	if a.do == nil {
		return fmt.Errorf("%w: Do called on a %s app", ErrLifecycle, a.state)
	}
	if s := a.sched; s != nil && s.active.Load() && a.scan.calledFromSystem() {
		panic(fmt.Errorf("%w: app.Do called from a system (or a script it runs); a system reaches the world through its SystemCtx", ErrDoDeadlock))
	}
	return a.do.Do(ctx, fn)
}

// Post queues fn to run like [App.Do] but does not wait for it, like
// [DoQueue.Post]. It returns an error if the queue is full, the App has shut
// down, or Start has not run.
func (a *App) Post(fn func()) error {
	if a.do == nil {
		return fmt.Errorf("%w: Post called on a %s app", ErrLifecycle, a.state)
	}
	return a.do.Post(fn)
}

// Order returns the IDs of the plugins in resolved lifecycle order. It is
// empty until Start has resolved the plugins.
func (a *App) Order() []string {
	ids := make([]string, len(a.order))
	for i, p := range a.order {
		ids[i] = p.ID()
	}
	return ids
}

// HasCapability reports whether some plugin provides c. It is meaningful from
// Build onwards; a plugin uses it to learn whether an OptionalAfter
// dependency is present.
func (a *App) HasCapability(c Capability) bool {
	_, ok := a.providers[c]
	return ok
}
