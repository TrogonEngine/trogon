// Package recovery persists the Studio session for recovery on the next launch.
package recovery

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
)

// Writer writes the recovery session. Without a task group it
// writes on the caller's goroutine. With one, a request only hands the
// session over: the latest one wins, and the group's goroutine replaces
// the file (an fsync of the file and of its directory) off the UI thread.
// A session equal to the last one asked for is not written again, so an
// edit that keeps the scenes, the one in front and the selections costs
// nothing here.
type Writer struct {
	// io serializes file writes, and is held from taking the pending
	// session until it is on disk, so that an older session never
	// replaces a newer one.
	io sync.Mutex
	mu sync.Mutex // guards the fields below
	// latest is the last session asked for, and has says there is one.
	latest     project.Session
	root, key  string
	has, dirty bool // dirty: latest is not written yet
	failure    error
	wake       chan struct{} // non-nil while the goroutine runs
}

// Start moves the writes to g. On cancellation the goroutine writes the
// last session still waiting.
func (w *Writer) Start(g *core.TaskGroup) error {
	wake := make(chan struct{}, 1)
	w.mu.Lock()
	w.wake = wake
	w.mu.Unlock()
	return g.Go("studio session", func(ctx context.Context) error {
		for {
			select {
			case <-ctx.Done():
				return w.flush()
			case <-wake:
				_ = w.flush() // kept in failure for the status line
			}
		}
	})
}

func sameSession(a, b project.Session) bool {
	return a.SchemaVersion == b.SchemaVersion && a.Active == b.Active && slices.Equal(a.Open, b.Open) && maps.Equal(a.Rooms, b.Rooms)
}

// Request records s for writing. Queued, it returns the failure of an
// earlier write, if the last one failed; otherwise that of its own.
func (w *Writer) Request(root, key string, s project.Session) error {
	w.mu.Lock()
	if w.has && w.failure == nil && w.root == root && w.key == key && sameSession(w.latest, s) {
		w.mu.Unlock()
		return nil
	}
	w.latest, w.root, w.key, w.has, w.dirty = s, root, key, true, true
	wake, failure := w.wake, w.failure
	w.mu.Unlock()
	if wake == nil {
		return w.flush()
	}
	select {
	case wake <- struct{}{}:
	default: // a wake is already pending and will take s
	}
	return failure
}

// Write writes s now, on the caller's goroutine, and only returns once it
// is on disk.
func (w *Writer) Write(root, key string, s project.Session) error {
	w.mu.Lock()
	w.latest, w.root, w.key, w.has, w.dirty = s, root, key, true, true
	w.mu.Unlock()
	return w.flush()
}

// flush writes the latest session if it is not on disk yet.
func (w *Writer) flush() error {
	w.io.Lock()
	defer w.io.Unlock()
	w.mu.Lock()
	s, root, key, dirty := w.latest, w.root, w.key, w.dirty
	w.dirty = false
	w.mu.Unlock()
	if !dirty {
		return nil
	}
	err := project.WriteSession(root, key, s)
	w.mu.Lock()
	w.failure = err
	if err != nil {
		w.dirty = true // try again with the next request or at the end
	}
	w.mu.Unlock()
	return err
}
