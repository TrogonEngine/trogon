package core

import (
	"fmt"
	"os"
	"time"
)

// doBudget is the time a frame gives its queued thunks at each safe point.
// When it is used up the thunks left over wait for the next frame; see
// [DoQueue.Drain].
const doBudget = 2 * time.Millisecond

// newAppDoQueue returns the queue behind app.Do for a: a new [DoQueue] that
// a's frame drains at its safe point, the start of every update half before
// the PreUpdate systems, on the goroutine that runs the frame.
//
// It must be called on the goroutine that drives a, before the first frame;
// Start is the place. The App keeps the queue, hands thunks to it from its
// Do and Post methods, and closes it when it shuts down or fails to start,
// before the plugins shut down, so that a task waiting in Do is not left
// waiting for a frame that will never come.
func newAppDoQueue(a *App) *DoQueue {
	q := NewDoQueue(0)
	q.adaptive = os.Getenv("TROGON_FRAME_BUDGET") == "1"
	q.budget = doBudget
	a.addSafePoint(func() { q.Drain(q.budget) })
	return q
}

// PostCritical queues a short, latency-sensitive job for the next safe
// point. See [DoQueue.PostCritical] for ordering and capacity.
func (a *App) PostCritical(fn func()) error {
	if a.do == nil {
		return fmt.Errorf("%w: PostCritical called on a %s app", ErrLifecycle, a.state)
	}
	return a.do.PostCritical(fn)
}

// OnFrameSlack reports the target frame duration and usable time left
// before the next deadline. A frame driver calls this after frame work,
// just before waiting. Pass a zero target when pacing is disabled.
//
// With TROGON_FRAME_BUDGET=1, the next safe point can spend up to half
// this spare time, capped at an eighth of a frame and 2 ms. An overrun
// still leaves a short turn for pending work. A running job always finishes.
func (a *App) OnFrameSlack(target, spare time.Duration) {
	if q := a.do; q != nil && q.adaptive {
		q.budget = doBudget
		if target > 0 {
			q.budget = min(doBudget, max(time.Nanosecond, target/8), max(50*time.Microsecond, spare/2))
		}
	}
	a.sweepFrameSlack(target, spare)
}
