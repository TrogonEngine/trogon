package studio

import "github.com/trogonengine/core"

// frameWork is what one frame leaves for the next safe point. It takes one
// place in the app's queue however much there is, and all of it runs there.
// Queued one by one, slow steps would exceed the queue's time budget, stay
// behind frame after frame and fill the queue.
type frameWork struct {
	steps, spare []func()
	queued       bool
}

func (w *frameWork) add(post func(func()) error, fn func()) error {
	w.steps = append(w.steps, fn)
	if w.queued {
		return nil
	}
	w.queued = true
	return post(w.run)
}

func (w *frameWork) run() {
	steps := w.steps
	w.steps, w.spare, w.queued = w.spare[:0], nil, false
	for _, fn := range steps {
		fn()
	}
	clear(steps)
	w.spare = steps[:0]
}

// passedOver reports whether the pointer moved on at once from event i, so
// that only the later position matters.
func passedOver(events []core.InputEvent, i int) bool {
	return events[i].Kind == core.InputPointer && i+1 < len(events) && events[i+1].Kind == core.InputPointer
}
