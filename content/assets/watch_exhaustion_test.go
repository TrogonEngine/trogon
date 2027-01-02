//go:build linux

package assets

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/trogonengine/trogon/foundation/core"
)

// Fail an actual recursive watch registration without changing the host's
// inotify limits. Both already pending deletes and new children must survive.
func TestWatcherExhaustion(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "old.png")
	if err := os.WriteFile(old, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	batches := make(chan []string, 8)
	w := NewWatcher(root, WatchConfig{Quiet: 40 * time.Millisecond, PollInterval: 10 * time.Millisecond}, func(ctx context.Context, paths []string) {
		select {
		case batches <- paths:
		case <-ctx.Done():
		}
	})
	w.addWatch = func(f *fsnotify.Watcher, p string) error {
		if p == root {
			return f.Add(p)
		}
		return syscall.ENOSPC
	}
	group := core.NewTaskGroup(context.Background(), "exhaustion", nil)
	if err := group.Go("watch", w.Run); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := group.Shutdown(5 * time.Second); err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-w.Ready():
	case <-time.After(3 * time.Second):
		t.Fatal("watcher did not start")
	}
	if w.Polling() {
		t.Skip("host without native events")
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "new"), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("new/child.png")
	wait := func(names ...string) {
		deadline := time.After(4 * time.Second)
		for len(names) > 0 {
			select {
			case batch := <-batches:
				names = slices.DeleteFunc(names, func(name string) bool { return slices.Contains(batch, name) })
			case <-deadline:
				t.Fatal("missed files", names)
			}
		}
	}
	wait("old.png", "new/child.png")
	if !w.Polling() {
		t.Fatal("still relying on lost events")
	}
	write("new/later.png")
	wait("new/later.png")
}
