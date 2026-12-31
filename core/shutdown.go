package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// DefaultShutdownTimeout is how long [App.Shutdown] waits for each of its
// waiting steps (draining the hand-offs, then stopping the task groups)
// when no other timeout is set.
const DefaultShutdownTimeout = 5 * time.Second

// Drainer is implemented by a plugin that owns a hand-off between the
// simulation and another loop, such as the frame packets a pipelined
// renderer consumes. [App.Shutdown] calls Drain after the simulation has
// stopped and before any task group is cancelled, so that the consumer,
// which is still running, can finish or hand back what is in flight.
//
// Drain runs on the goroutine that calls Shutdown. ctx ends at the shutdown
// timeout; Drain selects on it wherever it waits, and returns ctx's error if
// the consumer did not finish in time.
type Drainer interface {
	Drain(ctx context.Context, app *App) error
}

// runState is what the App keeps for running and stopping: the run context
// that blocking simulation operations select on, and the task groups the
// plugins own.
type runState struct {
	ctx     context.Context
	cancel  context.CancelFunc
	groups  []ownedGroup
	initing string        // the plugin whose Init is running, during Start
	timeout time.Duration // zero means DefaultShutdownTimeout
}

// ownedGroup is a task group and the plugin that owns it.
type ownedGroup struct {
	plugin string
	g      *TaskGroup
}

// begin creates the run context. Start calls it once.
func (r *runState) begin() {
	r.ctx, r.cancel = context.WithCancel(context.Background())
}

// Context returns the App's run context. It is cancelled when the simulation
// stops: by [App.Stop], and by the first step of [App.Shutdown]. Every
// operation that blocks the simulation (a system waiting at a hand-off to
// another loop, or joining an async job) selects on it, so that stopping
// never leaves a frame stuck; systems reach it as [SystemCtx.Context].
//
// Until Start has built the schedule it returns [context.Background].
func (a *App) Context() context.Context {
	if a.run.ctx == nil {
		return context.Background()
	}
	return a.run.ctx
}

// Context returns the App's run context; see [App.Context]. A system that
// blocks selects on it.
func (c *SystemCtx) Context() context.Context { return c.app.Context() }

// Stop stops the simulation: it cancels [App.Context], which releases every
// system blocked at a hand-off or a join, and requests quit, so the driver
// stops calling frames (see [App.RequestQuit]). It does not shut the App
// down; the caller still calls Shutdown once the driver has returned, and
// Shutdown calls Stop itself first.
//
// Stop is for a thread that must end the run while a frame may be blocked,
// such as the main thread when the window closes. It is safe to call from
// any goroutine once Start has returned, and more than once.
func (a *App) Stop() {
	a.RequestQuit()
	if a.run.cancel != nil {
		a.run.cancel()
	}
}

// SetShutdownTimeout sets how long [App.Shutdown] waits for the hand-offs to
// drain, and then for the task groups to stop, before it gives up on them.
// Zero or less selects [DefaultShutdownTimeout]. Call it any time before
// Shutdown.
func (a *App) SetShutdownTimeout(d time.Duration) {
	a.run.timeout = max(d, 0)
}

func (a *App) shutdownTimeout() time.Duration {
	if a.run.timeout <= 0 {
		return DefaultShutdownTimeout
	}
	return a.run.timeout
}

// NewTaskGroup returns a task group owned by the plugin whose Init is
// running. A plugin creates its groups this way in Init; anywhere else
// NewTaskGroup fails with [ErrLifecycle]. onFailure is as for the package
// function [NewTaskGroup].
//
// The App shuts the group down, so the plugin does not: [App.Shutdown]
// cancels it after the simulation has stopped and the hand-offs have
// drained, and waits for its tasks before any plugin's Shutdown runs. The
// group's context is not the run context: tasks keep running while the
// hand-offs drain. Task failures are returned by App.Shutdown.
//
// A task that has not returned by the shutdown timeout makes App.Shutdown
// skip the Shutdown of the plugin that owns the group, and of every plugin
// it depends on; see [App.Shutdown].
func (a *App) NewTaskGroup(name string, onFailure func(*TaskError)) (*TaskGroup, error) {
	if a.run.initing == "" {
		return nil, fmt.Errorf("%w: NewTaskGroup(%q) called outside a plugin's Init", ErrLifecycle, name)
	}
	g := NewTaskGroup(context.Background(), name, onFailure)
	a.run.groups = append(a.run.groups, ownedGroup{plugin: a.run.initing, g: g})
	return g, nil
}

// unwind takes down a started App in the order App.Shutdown documents. It
// shuts down order[:inited] and every owned task group.
func (a *App) unwind() error {
	defer a.frame.updateScratch.release()
	defer a.frame.drawScratch.release()
	var errs []error

	// 1. Stop the simulation. Worlds go before plugins, so world hooks
	// still find their plugins.
	a.Stop()
	if a.do != nil {
		a.do.Close()
	}
	if err := a.destroyWorlds(); err != nil {
		errs = append(errs, err)
	}

	// 2. Drain the hand-offs while their consumers still run.
	timeout := a.shutdownTimeout()
	drainCtx, cancel := context.WithTimeout(context.Background(), timeout)
	for i := a.inited - 1; i >= 0; i-- {
		if d, ok := a.order[i].(Drainer); ok {
			if err := d.Drain(drainCtx, a); err != nil {
				errs = append(errs, fmt.Errorf("core: drain plugin %q: %w", a.order[i].ID(), err))
			}
		}
	}
	cancel()

	// 3. Cancel the task groups.
	stuck, err := a.stopGroups(timeout)
	if err != nil {
		errs = append(errs, err)
	}
	held := a.heldBy(stuck)

	// 4. Shut the plugins down, except those a stuck task may still use.
	for a.inited > 0 {
		a.inited--
		p := a.order[a.inited]
		id := p.ID()
		if groups, ok := stuck[id]; ok {
			errs = append(errs, fmt.Errorf("core: shutdown plugin %q skipped, nothing it holds was released: its task group %s is stuck: %w",
				id, strings.Join(groups, ", "), ErrTaskTimeout))
			continue
		}
		if by, ok := held[id]; ok {
			errs = append(errs, fmt.Errorf("core: shutdown plugin %q skipped, nothing it holds was released: plugin %q depends on it and has a stuck task group: %w",
				id, by, ErrTaskTimeout))
			continue
		}
		if err := p.Shutdown(a); err != nil {
			errs = append(errs, fmt.Errorf("core: shutdown plugin %q: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

// stopGroups cancels every owned task group at once, then waits for them
// all until timeout has passed. It returns, per plugin, the names of its
// groups that still had tasks running, and every failure the groups
// recorded.
func (a *App) stopGroups(timeout time.Duration) (map[string][]string, error) {
	groups := a.run.groups
	a.run.groups = nil
	if len(groups) == 0 {
		return nil, nil
	}
	for _, og := range groups {
		og.g.stop()
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var stuck map[string][]string
	var errs []error
	for _, og := range groups {
		timedOut, err := og.g.wait(ctx.Done())
		if err != nil {
			errs = append(errs, err)
		}
		if timedOut {
			if stuck == nil {
				stuck = make(map[string][]string)
			}
			stuck[og.plugin] = append(stuck[og.plugin], og.g.Name())
		}
	}
	return stuck, errors.Join(errs...)
}

// heldBy returns, for every plugin that a plugin in stuck depends on,
// directly or not, the ID of one such stuck plugin. Those plugins are not
// shut down either: a stuck task may be inside one of their services.
func (a *App) heldBy(stuck map[string][]string) map[string]string {
	if len(stuck) == 0 {
		return nil
	}
	ids := make([]string, 0, len(stuck))
	for id := range stuck {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	held := make(map[string]string)
	var visit func(id, by string)
	visit = func(id, by string) {
		for _, dep := range a.deps[id] {
			if _, ok := held[dep]; ok {
				continue
			}
			if _, ok := stuck[dep]; ok {
				continue
			}
			held[dep] = by
			visit(dep, by)
		}
	}
	for _, id := range ids {
		visit(id, id)
	}
	return held
}
