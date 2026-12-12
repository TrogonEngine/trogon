package core

import "time"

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
	a.addSafePoint(func() { q.Drain(doBudget) })
	return q
}
