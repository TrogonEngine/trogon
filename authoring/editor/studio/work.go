package studio

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"reflect"
	"runtime"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// slowStep is a step the user feels.
const slowStep = 50 * time.Millisecond

// frameWork is what one frame leaves for the next safe point. It takes one
// place in the app's queue however much there is, and all of it runs there.
// Queued one by one, slow steps would exceed the queue's time budget, stay
// behind frame after frame and fill the queue.
type frameWork struct {
	steps, spare []func()
	queued       bool
	log          *slog.Logger              // nil for none
	worst        map[uintptr]time.Duration // the slowest run reported, by function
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
		start := time.Now()
		fn()
		if d := time.Since(start); d >= slowStep && w.log != nil {
			w.report(fn, d)
		}
	}
	clear(steps)
	w.spare = steps[:0]
}

// report logs where a slow step is written, and again only if it gets twice
// as slow, so that a log a user sends shows what made Studio stutter.
func (w *frameWork) report(fn func(), d time.Duration) {
	pc := reflect.ValueOf(fn).Pointer()
	if d < 2*w.worst[pc] {
		return
	}
	if w.worst == nil {
		w.worst = map[uintptr]time.Duration{}
	}
	w.worst[pc] = d
	at := "unknown"
	if f := runtime.FuncForPC(pc); f != nil {
		file, line := f.FileLine(pc)
		at = fmt.Sprintf("%s:%d", filepath.Base(file), line)
	}
	w.log.Warn("studio: slow step", "at", at, "took", d.Round(time.Millisecond))
}

// passedOver reports whether the pointer moved on at once from event i, so
// that only the later position matters.
func passedOver(events []core.InputEvent, i int) bool {
	return events[i].Kind == core.InputPointer && i+1 < len(events) && events[i+1].Kind == core.InputPointer
}
