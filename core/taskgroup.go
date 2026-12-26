package core

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime/debug"
	"runtime/pprof"
	"slices"
	"strings"
	"sync"
	"time"
)

// Sentinel errors returned (wrapped) by [TaskGroup].
const (
	// ErrTaskGroupClosed reports a task started on a group that has been shut
	// down.
	ErrTaskGroupClosed Error = "core: task group is closed"
	// ErrTaskTimeout reports tasks still running when a shutdown timed out.
	// The concrete error is a *[TaskTimeoutError] naming them.
	ErrTaskTimeout Error = "core: tasks did not stop in time"
)

// maxTaskFailures bounds how many failures a group keeps for Shutdown to
// return. A service that fails in a loop cannot grow the list without limit.
const maxTaskFailures = 32

// maxLabeledTasks bounds how many task names a group keeps a labelled
// context for. A group that runs the same few names often (worker jobs)
// makes each one once; names past the bound are labelled per task.
const maxLabeledTasks = 64

// TaskError is a task that returned an error or panicked. For a panic, Err is
// a *[PanicError].
type TaskError struct {
	Group string
	Task  string
	Err   error
}

// Error implements the error interface.
func (e *TaskError) Error() string {
	return fmt.Sprintf("core: task %s/%s: %v", e.Group, e.Task, e.Err)
}

// Unwrap returns the task's error.
func (e *TaskError) Unwrap() error { return e.Err }

// PanicError is a panic recovered from a task, with the stack of the
// goroutine that panicked.
type PanicError struct {
	Value any
	Stack []byte
}

// Error implements the error interface. It does not include the stack.
func (e *PanicError) Error() string { return fmt.Sprintf("panic: %v", e.Value) }

// TaskTimeoutError names the tasks that were still running when a shutdown
// timed out. It matches [ErrTaskTimeout] under [errors.Is].
type TaskTimeoutError struct {
	Group string
	Tasks []string // sorted
}

// Error implements the error interface.
func (e *TaskTimeoutError) Error() string {
	return fmt.Sprintf("%s: group %s: %s", ErrTaskTimeout, e.Group, strings.Join(e.Tasks, ", "))
}

// Is reports whether target is [ErrTaskTimeout].
func (e *TaskTimeoutError) Is(target error) bool { return target == ErrTaskTimeout }

// TaskGroup starts and owns goroutines. It is the only way code outside this
// package starts one.
//
// Every task has a name, runs with pprof labels "taskgroup" and "task", and
// receives the group's context. A panic in a task is recovered and recorded,
// so one failing task cannot take the process down. [TaskGroup.Shutdown]
// cancels the context and waits for every task to return.
//
// A plugin creates its groups in Init with [App.NewTaskGroup], and the App
// shuts them down in the right place of its own Shutdown. A group made with
// the package function [NewTaskGroup] is shut down by whoever made it.
// Methods are safe to call from any goroutine.
type TaskGroup struct {
	name      string
	ctx       context.Context
	cancel    context.CancelFunc
	onFailure func(*TaskError)

	mu       sync.Mutex
	closed   bool
	nextID   uint64
	running  map[uint64]string          // task ID -> task name
	labeled  map[string]context.Context // task name -> ctx with its pprof labels
	failures []error
	dropped  int
	idle     chan struct{} // closed once the group is closed and nothing runs
}

// NewTaskGroup returns a group whose tasks run under a context derived from
// parent. Cancelling parent stops the tasks but does not close the group.
//
// onFailure, if not nil, is called once for every task that returns an error
// or panics, on that task's goroutine. Plugins use it to report to the app.
// It must not block for long.
func NewTaskGroup(parent context.Context, name string, onFailure func(*TaskError)) *TaskGroup {
	ctx, cancel := context.WithCancel(parent)
	return &TaskGroup{
		name:      name,
		ctx:       ctx,
		cancel:    cancel,
		onFailure: onFailure,
		running:   make(map[uint64]string),
		labeled:   make(map[string]context.Context),
		idle:      make(chan struct{}),
	}
}

// Name returns the group's name.
func (g *TaskGroup) Name() string { return g.name }

// Context returns the context tasks run under. It is cancelled by Shutdown
// and when the parent context is cancelled.
func (g *TaskGroup) Context() context.Context { return g.ctx }

// Go runs fn in a new goroutine. fn must return soon after its context is
// cancelled. It fails with [ErrTaskGroupClosed] once Shutdown has been
// called.
//
// A non-nil error from fn is recorded as a failure unless it contains only
// cancellation errors and the group's context was cancelled. A cleanup
// failure joined with a cancellation is still reported.
func (g *TaskGroup) Go(task string, fn func(ctx context.Context) error) error {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return fmt.Errorf("%w: cannot start %s/%s", ErrTaskGroupClosed, g.name, task)
	}
	id := g.nextID
	g.nextID++
	g.running[id] = task
	ctx, ok := g.labeled[task]
	if !ok {
		ctx = pprof.WithLabels(g.ctx, pprof.Labels("taskgroup", g.name, "task", task))
		if len(g.labeled) < maxLabeledTasks {
			g.labeled[task] = ctx
		}
	}
	g.mu.Unlock()

	go g.run(ctx, id, task, fn)
	return nil
}

// run runs fn under ctx, the group's context with the task's pprof labels.
// The goroutine ends with fn, so the labels need no restoring.
func (g *TaskGroup) run(ctx context.Context, id uint64, task string, fn func(ctx context.Context) error) {
	defer g.finish(id)
	defer func() {
		if r := recover(); r != nil {
			g.fail(task, &PanicError{Value: r, Stack: debug.Stack()})
		}
	}()
	pprof.SetGoroutineLabels(ctx)
	err := fn(ctx)
	if err == nil {
		return
	}
	if ctx.Err() != nil && onlyCancellation(err) {
		return
	}
	g.fail(task, err)
}

// errors.Is matches any branch of a joined error. A normal stop requires
// every branch to be a cancellation, even when the join is wrapped.
func onlyCancellation(err error) bool {
	return cancellationTree(err, make(map[error]bool))
}

func cancellationTree(err error, seen map[error]bool) bool {
	for {
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			// Several tasks may wrap the same joined error. Rewalking each
			// shared branch can make shutdown exponential in the depth.
			if reflect.ValueOf(err).Comparable() {
				if seen[err] {
					return true
				}
				seen[err] = true
			}
			children := joined.Unwrap()
			for _, child := range children {
				if !cancellationTree(child, seen) {
					return false
				}
			}
			return len(children) != 0
		}
		cause := errors.Unwrap(err)
		if cause == nil {
			return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
		}
		err = cause
	}
}

func (g *TaskGroup) fail(task string, err error) {
	te := &TaskError{Group: g.name, Task: task, Err: err}
	g.mu.Lock()
	if len(g.failures) < maxTaskFailures {
		g.failures = append(g.failures, te)
	} else {
		g.dropped++
	}
	g.mu.Unlock()

	if g.onFailure != nil {
		// A panicking callback must not escape either: this runs on a task
		// goroutine, where an unrecovered panic ends the process.
		defer func() { _ = recover() }()
		g.onFailure(te)
	}
}

func (g *TaskGroup) finish(id uint64) {
	g.mu.Lock()
	delete(g.running, id)
	g.closeIdleLocked()
	g.mu.Unlock()
}

// closeIdleLocked closes g.idle once the group is closed and no task runs.
// g.mu must be held.
func (g *TaskGroup) closeIdleLocked() {
	if !g.closed || len(g.running) != 0 {
		return
	}
	select {
	case <-g.idle:
	default:
		close(g.idle)
	}
}

// Running returns the names of the tasks that have not returned yet, sorted.
func (g *TaskGroup) Running() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.runningLocked()
}

func (g *TaskGroup) runningLocked() []string {
	names := make([]string, 0, len(g.running))
	for _, name := range g.running {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Shutdown closes the group, cancels its context and waits up to timeout for
// every task to return. A timeout of zero or less waits without limit.
//
// It returns every recorded task failure joined together. If tasks are still
// running at the timeout, the result also holds a *[TaskTimeoutError]; the
// caller must then not release anything those tasks may still touch.
//
// Shutdown may be called more than once; later calls wait again and return
// the same failures.
func (g *TaskGroup) Shutdown(timeout time.Duration) error {
	g.stop()
	var expired <-chan struct{}
	if timeout > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		expired = ctx.Done()
	}
	_, err := g.wait(expired)
	return err
}

// stop closes the group and cancels its context without waiting.
func (g *TaskGroup) stop() {
	g.mu.Lock()
	g.closed = true
	g.closeIdleLocked()
	g.mu.Unlock()
	g.cancel()
}

// wait waits for every task to return or for expired to close, whichever
// comes first, and returns what Shutdown returns. stuck reports whether
// tasks were still running when it gave up. A nil expired waits without
// limit. The group must be stopped.
func (g *TaskGroup) wait(expired <-chan struct{}) (stuck bool, err error) {
	var timedOut bool
	select {
	case <-g.idle:
	case <-expired:
		timedOut = true
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	errs := slices.Clone(g.failures)
	if g.dropped > 0 {
		errs = append(errs, fmt.Errorf("core: group %s: %d more task failures not recorded", g.name, g.dropped))
	}
	if timedOut {
		if tasks := g.runningLocked(); len(tasks) > 0 {
			stuck = true
			errs = append(errs, &TaskTimeoutError{Group: g.name, Tasks: tasks})
		}
	}
	return stuck, errors.Join(errs...)
}
