package assets

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// A folder that was renamed takes its nested folders along. What happens in
// them must arrive under the new name.
func TestWatcherFollowsRenamedFolder(t *testing.T) {
	root := t.TempDir()
	at := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
	if err := os.MkdirAll(at("models/crates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at("models/crates/a.wgsl"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	batches := make(chan []string, 16)
	w := NewWatcher(root, WatchConfig{Mode: WatchEvents, Log: slog.New(slog.DiscardHandler)}, func(ctx context.Context, paths []string) {
		select {
		case batches <- paths:
		case <-ctx.Done():
		}
	})
	g := core.NewTaskGroup(context.Background(), "watch-test", nil)
	if err := g.Go("watcher", w.Run); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := g.Shutdown(5 * time.Second); err != nil {
			t.Error(err)
		}
	}()
	<-w.Ready()
	step := func(what, want string, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(what, err)
		}
		late := time.After(3 * time.Second)
		for {
			select {
			case got := <-batches:
				if old := strings.Replace(want, "props", "models", 1); what != "rename" && slices.Contains(got, old) {
					t.Errorf("%s: reported %s, the old name", what, old)
				}
				if slices.Contains(got, want) {
					return
				}
			case <-late:
				t.Fatalf("%s: %s was not reported", what, want)
			}
		}
	}
	step("rename", "props/crates/a.wgsl", os.Rename(at("models"), at("props")))
	step("new file in the nested folder", "props/crates/b.wgsl", os.WriteFile(at("props/crates/b.wgsl"), []byte("b"), 0o644))
	if err := os.Mkdir(at("props/crates/new"), 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // no file in it yet when it is found
	step("new file in a new folder", "props/crates/new/n.wgsl", os.WriteFile(at("props/crates/new/n.wgsl"), []byte("n"), 0o644))
	step("edit", "props/crates/new/n.wgsl", os.WriteFile(at("props/crates/new/n.wgsl"), []byte("changed"), 0o644))
	// Out of the tree: nothing of it is watched any more.
	step("move out", "props/crates/new/n.wgsl", os.Rename(at("props"), filepath.Join(t.TempDir(), "props")))
}
