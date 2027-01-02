package assets

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestWatchIgnoredExceptions(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode WatchMode
	}{{"events", WatchAuto}, {"poll", WatchPoll}} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			write := func(name, text string) {
				t.Helper()
				file := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			const hidden = ".private/data/version"
			write(hidden, "a")
			write(".git/objects/log", "old")
			batches := make(chan []string, 16)
			w := NewWatcher(root, WatchConfig{Mode: tc.mode, Quiet: 25 * time.Millisecond, PollInterval: 5 * time.Millisecond},
				func(ctx context.Context, paths []string) {
					select {
					case batches <- paths:
					case <-ctx.Done():
					}
				})
			group := core.NewTaskGroup(t.Context(), "ignored-exceptions", nil)
			if err := group.Go("watch", w.Run); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := group.Shutdown(time.Second); err != nil {
					t.Error(err)
				}
			}()
			wait := func(ready <-chan struct{}) {
				t.Helper()
				select {
				case <-ready:
				case <-time.After(5 * time.Second):
					t.Fatal("watcher did not apply the filter")
				}
			}
			next := func(names ...string) {
				t.Helper()
				select {
				case got := <-batches:
					if !slices.Equal(got, names) {
						t.Fatalf("got %q, want %q", got, names)
					}
				case <-time.After(5 * time.Second):
					t.Fatalf("no batch for %q", names)
				}
			}
			wait(w.Ready())
			// The graph becomes available after the source watcher starts.
			// Existing files must become visible without triggering a build.
			wait(w.SetIncludeIgnored(func(name string, dir bool) bool {
				return name == "save.tmp" || name == hidden || strings.HasPrefix(name, ".git") ||
					dir && (name == ".private" || name == ".private/data") || strings.HasPrefix(name, ".new")
			}))
			write(".git/objects/log", "new")
			write(".private/ignored", "unrelated")
			write(hidden, "edited")
			next(hidden)
			write(".new/subdir/added", "created")
			next(".new/subdir/added")
			write("save.tmp", "data")
			next("save.tmp")
			if err := os.Remove(filepath.Join(root, hidden)); err != nil {
				t.Fatal(err)
			}
			next(hidden)
			wait(w.SetIncludeIgnored(nil))
			write("save.tmp", "disabled again")
			write(hidden, "disabled again")
			write("visible", "a")
			next("visible")
		})
	}
}
