package codewatch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/goscene"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
)

// Update is either a build in progress, a complete program or a diagnostic.
type Update struct {
	Building bool
	Program  *code.Program
	Err      error
}

type Watch struct {
	tasks   *core.TaskGroup
	changes chan struct{}
	updates chan Update
}

// Start watches before compiling, including while the first build runs.
// The caller explicitly chooses the trusted directory. No project file
// can enable execution.
func Start(ctx context.Context, dir string) (*Watch, error) {
	if dir == "" {
		return nil, fmt.Errorf("choose a Go scene directory")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	w := &Watch{tasks: core.NewTaskGroup(ctx, "studio.code", nil), changes: make(chan struct{}, 1), updates: make(chan Update, 1)}
	watcher := assets.NewWatcher(dir, assets.WatchConfig{Quiet: 100 * time.Millisecond}, func(_ context.Context, paths []string) {
		for _, path := range paths {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			switch filepath.Ext(path) {
			case ".go", ".mod", ".sum", ".s", ".c", ".h", ".cpp", ".syso":
				w.Rebuild()
				return
			}
		}
	})
	watchErr := make(chan error, 1)
	if err := w.tasks.Go("watch", func(ctx context.Context) error {
		if err := watcher.Run(ctx); err != nil {
			watchErr <- err
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := w.tasks.Go("compile", func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return nil
		case err := <-watchErr:
			w.publish(Update{Err: err})
			return nil
		case <-watcher.Ready():
		}
		w.loop(ctx, watchErr, func(ctx context.Context) (*code.Program, error) { return goscene.Build(ctx, dir) })
		return nil
	}); err != nil {
		w.Close()
		return nil, err
	}
	return w, nil
}

func (w *Watch) Updates() <-chan Update { return w.updates }
func (w *Watch) Close() error           { return w.tasks.Shutdown(5 * time.Second) }

func (w *Watch) Rebuild() {
	select {
	case w.changes <- struct{}{}:
	default:
	}
}

// The compiler is the only producer. Never block on a busy or paused UI.
func (w *Watch) publish(u Update) {
	select {
	case <-w.updates:
	default:
	}
	w.updates <- u
}

func (w *Watch) loop(ctx context.Context, watchErr <-chan error, build func(context.Context) (*code.Program, error)) {
	for ctx.Err() == nil {
		w.publish(Update{Building: true})
		p, err := build(ctx)
		select {
		case <-ctx.Done():
			return
		case <-w.changes:
			continue // A newer save arrived during this build.
		default:
		}
		w.publish(Update{Program: p, Err: err})
		select {
		case <-ctx.Done():
			return
		case err := <-watchErr:
			w.publish(Update{Err: err})
			return
		case <-w.changes:
		}
	}
}
