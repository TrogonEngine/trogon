package saves

import (
	"context"
	"errors"
	"runtime/debug"
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// Queue runs slow work, one piece after the other, beside the frame loop and
// hands each result back to it.
type Queue struct {
	app   *core.App
	group *core.TaskGroup

	mu   sync.Mutex
	jobs []job
	idle chan struct{} // closed when the running work is done, nil if none
}

type job struct {
	work func(context.Context) error
	done func(error)
}

// NewQueue returns a queue of the plugin whose Init is running.
func NewQueue(app *core.App, name string) (*Queue, error) {
	group, err := app.NewTaskGroup(name, nil)
	if err != nil {
		return nil, err
	}
	return &Queue{app: app, group: group}, nil
}

// Do queues work and returns at once. done, if not nil, gets work's error at
// the start of a later frame, on the goroutine that runs the app. It is not
// called any more once the app shuts down. The context ends then too, after
// the app has waited for the queue if the queue's plugin drains it.
func (q *Queue) Do(work func(context.Context) error, done func(error)) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.idle == nil {
		if err := q.group.Go("run", q.run); err != nil {
			return err
		}
		q.idle = make(chan struct{})
	}
	q.jobs = append(q.jobs, job{work, done})
	return nil
}

func (q *Queue) run(ctx context.Context) error {
	// The calls that the app's queue had no room for, in order. They wait for
	// the next frames, and the work goes on meanwhile. While the app shuts
	// down that queue is closed, which ends the wait.
	var late []func()
	for {
		for len(late) > 0 && !errors.Is(q.app.Post(late[0]), core.ErrDoQueueFull) {
			late = late[1:]
		}
		q.mu.Lock()
		if len(q.jobs) == 0 && len(late) > 0 {
			q.mu.Unlock()
			select {
			case <-time.After(10 * time.Millisecond):
			case <-ctx.Done():
				late = nil
			}
			continue
		}
		if len(q.jobs) == 0 {
			close(q.idle)
			q.idle = nil
			q.mu.Unlock()
			return nil
		}
		j := q.jobs[0]
		q.jobs = q.jobs[1:]
		q.mu.Unlock()
		err := attempt(ctx, j.work)
		if j.done != nil {
			late = append(late, func() { j.done(err) })
		}
	}
}

// attempt turns a panic into an error, so that the queue goes on.
func attempt(ctx context.Context, work func(context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = &core.PanicError{Value: r, Stack: debug.Stack()}
		}
	}()
	return work(ctx)
}

// Drain waits until the queue is empty.
func (q *Queue) Drain(ctx context.Context) error {
	q.mu.Lock()
	idle := q.idle
	q.mu.Unlock()
	if idle == nil {
		return nil
	}
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Capability is what [Plugin] provides.
const Capability core.Capability = "saves"

// Plugin keeps a store open while the app runs. It is a resource of the app:
// app.MustResource[*saves.Plugin]().
type Plugin struct {
	core.BasePlugin
	cfg   Config
	store *Store
	queue *Queue
}

// NewPlugin returns the plugin. It opens the store when the app starts.
func NewPlugin(cfg Config) *Plugin { return &Plugin{cfg: cfg} }

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "saves" }

// Provides implements [core.Plugin].
func (*Plugin) Provides() []core.Capability { return []core.Capability{Capability} }

// Build implements [core.Plugin].
func (p *Plugin) Build(app *core.App) error {
	app.SetResource(p)
	return nil
}

// Init implements [core.Plugin].
func (p *Plugin) Init(app *core.App) error {
	var err error
	if p.queue, err = NewQueue(app, "saves"); err != nil {
		return err
	}
	p.store, err = Open(p.cfg)
	return err
}

// Drain implements [core.Drainer]: saves already asked for are written
// before the app ends.
func (p *Plugin) Drain(ctx context.Context, _ *core.App) error { return p.queue.Drain(ctx) }

// Shutdown implements [core.Plugin].
func (p *Plugin) Shutdown(*core.App) error { return p.store.Close() }

// Store returns the store. Its methods wait for the disk: call them directly
// only while the game starts or shuts down, and otherwise in [Plugin.Do].
func (p *Plugin) Store() *Store { return p.store }

// Do runs work on the store beside the frame loop, in the order asked for,
// and then done in a later frame; see [Queue.Do]. work must not touch the
// world: take what it needs first, and do not change it afterwards.
func (p *Plugin) Do(work func(*Store) error, done func(error)) error {
	return p.queue.Do(func(context.Context) error { return work(p.store) }, done)
}
