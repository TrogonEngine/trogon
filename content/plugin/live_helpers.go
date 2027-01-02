package plugin

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
	"github.com/trogonengine/trogon/content/assets"
)

type helperWatch struct {
	watcher *assets.Watcher
	files   gotool.Embeds
	stop    context.CancelFunc
	done    <-chan struct{}
}

func embeddedPaths(files gotool.Embeds) func(string, bool) bool {
	if !files.MightContain(".") {
		return nil
	}
	return func(name string, isDir bool) bool {
		if isDir {
			return files.MightContain(name)
		}
		return files.Match(name)
	}
}

// Only the builder updates this set. Install watches before attempting the
// build so an invalid helper can be fixed without touching the rule again.
func (l *Live) watchHelpers(ctx context.Context, dirs gotool.EmbedIndex) error {
	if l.helpers == nil {
		l.helpers = make(map[string]helperWatch)
	}
	// Rules and embed patterns may change while the package directory stays
	// the same. Existing watchers consult the latest immutable filters.
	l.mu.Lock()
	l.helperFiles = dirs
	l.mu.Unlock()
	for dir, files := range dirs {
		if h, exists := l.helpers[dir]; exists {
			if !h.files.Equal(files) {
				// A newer save can cancel this build halfway through the
				// directory list. Track each submitted filter separately.
				applied := h.watcher.SetIncludeIgnored(embeddedPaths(files))
				h.files = files
				l.helpers[dir] = h
				select {
				case <-applied:
				case <-h.done:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			continue
		}
		if !filepath.IsAbs(dir) {
			return fmt.Errorf("plugin: helper directory must be absolute: %q", dir)
		}
		watchCtx, stop := context.WithCancel(l.tasks.Context())
		w := assets.NewWatcher(dir, assets.WatchConfig{Quiet: 80 * time.Millisecond}, func(ctx context.Context, paths []string) {
			l.mu.Lock()
			defer l.mu.Unlock()
			files, watched := l.helperFiles[dir]
			if !watched || ctx.Err() != nil {
				return
			}
			for _, path := range paths {
				if (!strings.Contains(path, "/") && liveSource(path)) || files.Match(path) {
					l.queue(false)
					return
				}
			}
		})
		if include := embeddedPaths(files); include != nil {
			w.SetIncludeIgnored(include)
		}
		done := make(chan struct{})
		if err := l.tasks.Go("watch helper", func(context.Context) error {
			defer close(done)
			return w.Run(watchCtx)
		}); err != nil {
			stop()
			return err
		}
		select {
		case <-ctx.Done():
			stop()
			return ctx.Err()
		case <-w.Ready():
			l.helpers[dir] = helperWatch{watcher: w, files: files, stop: stop, done: done}
		case <-done:
			stop()
		}
	}
	for dir, h := range l.helpers {
		if _, ok := dirs[dir]; !ok {
			h.stop()
			delete(l.helpers, dir)
		}
	}
	return nil
}
