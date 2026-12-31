package gamepreview

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"
)

// A failing candidate must not drop a watch for a missing input. Keep the
// accepted graph as well as the attempted graph until a new game takes over.
type subscription struct {
	accepted, candidate *dependencies
	ready               chan struct{}
}

func (s subscription) matches(name string) bool {
	return s.accepted.matches(name) || s.candidate.matches(name)
}

func (h *Host) subscribe(ctx context.Context, accepted, candidate *dependencies) {
	s := subscription{accepted, candidate, make(chan struct{})}
	select {
	case <-ctx.Done():
		return
	case h.subscriptions <- s:
	}
	select {
	case <-ctx.Done():
	case <-s.ready:
	}
}

func (s subscription) directory(name string) bool {
	return s.accepted != nil && s.accepted.dirs[name] || s.candidate != nil && s.candidate.dirs[name]
}

func (s subscription) changed(event fsnotify.Event) bool {
	// Match the polling snapshot: directory timestamps can change on an
	// unrelated child write. Only the child's own filter should see it.
	if event.Op == fsnotify.Chmod || event.Op&^fsnotify.Chmod == fsnotify.Write && s.directory(event.Name) {
		return false
	}
	return s.matches(event.Name)
}

type stamp struct {
	time time.Time
	size int64
}

// Poll only individual directories unavailable to the native watcher,
// including a temporarily removed package. No graph queries run on a timer.
func (s subscription) snapshot(dir string) map[string]stamp {
	files := map[string]stamp{}
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		name := filepath.Join(dir, entry.Name())
		if !s.matches(name) {
			continue
		}
		if entry.IsDir() {
			// Only the directory's presence matters. Its own filter handles
			// changes to files inside it, including unrelated editor writes.
			files[name] = stamp{}
		} else if info, err := entry.Info(); err == nil {
			files[name] = stamp{info.ModTime(), info.Size()}
		}
	}
	return files
}

func (h *Host) observe(ctx context.Context) error {
	// One notification stream for all workspaces, modules and packages.
	w, err := fsnotify.NewBufferedWatcher(256)
	var events <-chan fsnotify.Event
	var problems <-chan error
	if err == nil {
		defer w.Close()
		events, problems = w.Events, w.Errors
	}
	var current subscription
	poll := map[string]map[string]stamp{}
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	var due <-chan time.Time
	schedule := func() {
		if due == nil {
			due = time.After(80 * time.Millisecond)
		}
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case s := <-h.subscriptions:
			current = s
			dirs := map[string]bool{}
			for _, p := range []*dependencies{s.accepted, s.candidate} {
				if p != nil {
					maps.Copy(dirs, p.dirs)
				}
			}
			if events != nil {
				for _, dir := range w.WatchList() {
					if !dirs[dir] {
						_ = w.Remove(dir)
					}
					delete(dirs, dir)
				}
			}
			clear(poll)
			for dir := range dirs {
				if ctx.Err() != nil {
					return nil
				}
				if events == nil || w.Add(dir) != nil {
					poll[dir] = s.snapshot(dir)
				}
			}
			close(s.ready)
		case event, ok := <-events:
			if !ok {
				events = nil
				schedule()
				continue
			}
			if current.changed(event) {
				if event.Has(fsnotify.Remove|fsnotify.Rename) && current.directory(event.Name) {
					// A moved subtree may keep native watches attached to its
					// old names. Drop them and detect restoration even if Go
					// cannot list packages while their module is missing.
					for _, dir := range w.WatchList() {
						if within(event.Name, dir) {
							_ = w.Remove(dir)
							poll[dir] = nil
						}
					}
					poll[event.Name] = nil
				}
				schedule()
			}
		case _, ok := <-problems:
			if !ok {
				problems = nil
				continue
			}
			// The event queue may have overflowed. Reconcile with Go.
			schedule()
		case <-ticker.C:
			for dir, old := range poll {
				now := current.snapshot(dir)
				if !maps.Equal(old, now) {
					poll[dir] = now
					schedule()
				}
			}
		case <-due:
			due = nil
			h.Rebuild()
		}
	}
}
