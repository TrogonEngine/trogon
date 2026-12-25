package assets

import (
	"context"
	"errors"
	"sync"
	"time"
)

// flight suppresses duplicate loads (§5.8): concurrent requests for the
// same key share one load, the load is cancelled only when every waiter
// has left, and a failure is remembered for a while so a missing file
// cannot cause a retry storm.
//
// The blueprint places a single-flight helper in core/; it lives here
// until a second user needs it, to keep core unchanged. It reads the clock
// with time.Now, which a testing/synctest bubble makes virtual.
type flight[K comparable, V any] struct {
	mu       sync.Mutex
	calls    map[K]*call[V]
	failures map[K]failure
	failTTL  time.Duration
	started  uint64 // loads started, for tests
}

type failure struct {
	err   error
	until time.Time
}

type call[V any] struct {
	ctx     context.Context
	cancel  context.CancelFunc
	waiters int
	done    chan struct{}
	val     V
	err     error
	hooks   []func() // run once done, outside the lock
}

// ticket is one waiter's share of a call.
type ticket[K comparable, V any] struct {
	f    *flight[K, V]
	key  K
	c    *call[V]
	left bool
}

func newFlight[K comparable, V any](failTTL time.Duration) *flight[K, V] {
	return &flight[K, V]{
		calls:    map[K]*call[V]{},
		failures: map[K]failure{},
		failTTL:  failTTL,
	}
}

// join returns a ticket for key's load. If none is running, start is
// called (without the lock held) with the load's context and a finish
// function the load must call exactly once. A failure remembered for key
// gives a ticket that is already done with that error.
func (f *flight[K, V]) join(parent context.Context, key K, start func(ctx context.Context, finish func(V, error))) *ticket[K, V] {
	f.mu.Lock()
	if c, ok := f.calls[key]; ok {
		c.waiters++
		f.mu.Unlock()
		return &ticket[K, V]{f: f, key: key, c: c}
	}
	if fl, ok := f.failures[key]; ok {
		if time.Now().Before(fl.until) {
			f.mu.Unlock()
			c := &call[V]{done: make(chan struct{}), err: fl.err}
			close(c.done)
			return &ticket[K, V]{f: f, key: key, c: c, left: true}
		}
		delete(f.failures, key)
	}
	ctx, cancel := context.WithCancel(parent)
	c := &call[V]{ctx: ctx, cancel: cancel, waiters: 1, done: make(chan struct{})}
	f.calls[key] = c
	f.started++
	f.mu.Unlock()

	var once sync.Once
	start(ctx, func(v V, err error) {
		once.Do(func() { f.finish(key, c, v, err) })
	})
	return &ticket[K, V]{f: f, key: key, c: c}
}

func (f *flight[K, V]) finish(key K, c *call[V], v V, err error) {
	f.mu.Lock()
	if f.calls[key] == c {
		delete(f.calls, key)
	}
	// A cancelled load is not a failure to remember: the next request
	// starts afresh.
	if err != nil && f.failTTL > 0 && c.ctx.Err() == nil &&
		!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		f.failures[key] = failure{err: err, until: time.Now().Add(f.failTTL)}
	}
	c.val, c.err = v, err
	hooks := c.hooks
	c.hooks = nil
	// Publish completion under the same lock as notify. Otherwise a
	// late subscriber can miss both the hook list and the done signal.
	close(c.done)
	f.mu.Unlock()
	c.cancel()
	for _, h := range hooks {
		h()
	}
}

// notify calls fn once t's load has ended: at once if it has, otherwise on
// the goroutine that finishes the load.
func (t *ticket[K, V]) notify(fn func()) {
	f := t.f
	f.mu.Lock()
	select {
	case <-t.c.done:
		f.mu.Unlock()
		fn()
		return
	default:
	}
	t.c.hooks = append(t.c.hooks, fn)
	f.mu.Unlock()
}

// forget drops a remembered failure for key, so the next join loads again.
func (f *flight[K, V]) forget(key K) {
	f.mu.Lock()
	delete(f.failures, key)
	f.mu.Unlock()
}

// inFlight returns the number of running loads.
func (f *flight[K, V]) inFlight() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// do joins key's load and waits for it or for ctx. A caller whose ctx ends
// first leaves; the load goes on while anyone else waits.
func (f *flight[K, V]) do(ctx context.Context, parent context.Context, key K, start func(ctx context.Context, finish func(V, error))) (V, error) {
	t := f.join(parent, key, start)
	select {
	case <-t.done():
		return t.result()
	case <-ctx.Done():
		t.leave()
		var zero V
		return zero, ctx.Err()
	}
}

func (t *ticket[K, V]) done() <-chan struct{} { return t.c.done }

// result returns the load's value and error; valid once done is closed.
func (t *ticket[K, V]) result() (V, error) { return t.c.val, t.c.err }

// leave drops this waiter. The last waiter to leave a running load
// cancels it. Leaving twice is a no-op.
func (t *ticket[K, V]) leave() {
	if t.left {
		return
	}
	t.left = true
	f := t.f
	f.mu.Lock()
	t.c.waiters--
	last := t.c.waiters == 0
	if last && f.calls[t.key] == t.c {
		// Nobody wants it any more: a later join starts a new load.
		delete(f.calls, t.key)
	}
	f.mu.Unlock()
	if last && t.c.cancel != nil {
		t.c.cancel()
	}
}
