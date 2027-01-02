package gamepreview

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
)

func TestCompileInstallsWatchesAndRechecksNewEmbeds(t *testing.T) {
	dir := fixture(t)
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", "package main\nfunc main() {}")
	var subscriptions int
	cfg := Config{Dir: dir, WatchDir: dir, watchPackages: func(context.Context, gotool.EmbedIndex, *dependencies) { subscriptions++ }}
	first := new(game)
	if _, err := first.compile(t.Context(), cfg, func() error {
		if subscriptions != 1 {
			return errors.New("first build ran before discovery")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	cfg.watched = first.dependencies
	var builds atomic.Int32
	edit := new(game)
	write("main.go", "package main\nfunc main() { println(1) }")
	if _, err := edit.compile(t.Context(), cfg, func() error { builds.Add(1); return nil }); err != nil {
		t.Fatal(err)
	}
	if subscriptions != 1 || builds.Load() != 1 || edit.dependencies != first.dependencies {
		t.Fatalf("unchanged watches: %d subscriptions and %d builds", subscriptions, builds.Load())
	}

	// A new embed is repaired during discovery, before the native watcher
	// could have delivered an event for it. The first compile saw it missing.
	write("main.go", `package main
import _ "embed"
//go:embed .level
var level string
func main() {}`)
	attempted := make(chan struct{})
	cfg.watchPackages = func(ctx context.Context, files gotool.EmbedIndex, _ *dependencies) {
		select {
		case <-attempted:
		case <-time.After(5 * time.Second):
			t.Fatal("discovery failed to overlap compilation")
		}
		if !files.Matches(filepath.Join(dir, ".level")) {
			t.Fatal("missing new embed watch")
		}
		write(".level", "restored")
	}
	builds.Store(0)
	_, err := new(game).compile(t.Context(), cfg, func() error {
		_, err := os.Stat(filepath.Join(dir, ".level"))
		if builds.Add(1) == 1 {
			close(attempted)
		}
		return err
	})
	if err != nil || builds.Load() != 2 {
		t.Fatalf("new embed: %v after %d builds", err, builds.Load())
	}
}

func TestCompileJoinsCanceledBuild(t *testing.T) {
	dir := fixture(t)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cfg := Config{Dir: dir, WatchDir: dir, watched: &dependencies{dirs: map[string]bool{"different": true}},
		watchPackages: func(context.Context, gotool.EmbedIndex, *dependencies) { cancel() }}
	var finished atomic.Int32
	_, err := new(game).compile(ctx, cfg, func() error {
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
			return errors.New("not canceled")
		}
		finished.Add(1)
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) || finished.Load() != 1 {
		t.Fatalf("cancellation: %v with %d completed builds", err, finished.Load())
	}
}

// Compare the same warm Go cache and game, with discovery either installing
// the initial watch set or running against the already installed set.
func BenchmarkPreviewBuild(b *testing.B) {
	dir, err := filepath.Abs("../../../../examples/livego")
	if err != nil {
		b.Fatal(err)
	}
	cfg := Config{Dir: dir, WatchDir: dir, Project: b.TempDir(),
		watchPackages: func(context.Context, gotool.EmbedIndex, *dependencies) {}}
	size := image.Pt(32, 24)
	initial, _, _, err := launch(b.Context(), cfg, size)
	if err != nil {
		b.Fatal(err)
	}
	initial.close()
	for _, tc := range []struct {
		name    string
		watched *dependencies
	}{
		{"initial_watches", nil}, {"installed_watches", initial.dependencies},
	} {
		b.Run(tc.name, func(b *testing.B) {
			local := cfg
			local.watched = tc.watched
			var total time.Duration
			for b.Loop() {
				g, _, s, err := launch(b.Context(), local, size)
				if err != nil {
					b.Fatal(err)
				}
				g.close()
				total += s.Build
			}
			b.ReportMetric(float64(total.Nanoseconds())/float64(b.N)/1e6, "ms/build")
		})
	}
}
