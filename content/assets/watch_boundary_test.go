package assets

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Simulate a stalled consumer with a full save already waiting in its
// event channel when the deadline expires. No OS scheduling is required.
func TestWatcherQueuedPair(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var got []string
	w := NewWatcher(root, WatchConfig{Quiet: time.Nanosecond, MaxDelay: time.Nanosecond}, func(_ context.Context, paths []string) {
		got = paths
		cancel()
	})
	fw := &fsnotify.Watcher{Events: make(chan fsnotify.Event, 4)}
	for _, file := range []string{"wood.material", "oak.png.tmp", "oak.png", "wood.material"} {
		fw.Events <- fsnotify.Event{Name: filepath.Join(root, file), Op: fsnotify.Write}
	}
	if err := w.runEvents(ctx, fw, map[string]fileStamp{}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"oak.png", "wood.material"}) || w.Batches() != 1 {
		t.Fatalf("split queued save: %v", got)
	}
}

// The final rename is on disk before the quiet deadline but the next
// periodic poll is later. It belongs in the same batch.
func TestWatcherBetweenPolls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root := t.TempDir()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var got []string
		w := NewWatcher(root, WatchConfig{Mode: WatchPoll, PollInterval: 10 * time.Millisecond, Quiet: 5 * time.Millisecond}, func(_ context.Context, paths []string) {
			got = paths
			cancel()
		})
		done := make(chan error, 1)
		go func() { done <- w.Run(ctx) }()
		<-w.Ready()
		for _, file := range []string{"wood.material", "oak.png"} {
			if err := os.WriteFile(filepath.Join(root, file), []byte("changed"), 0600); err != nil {
				t.Fatal(err)
			}
			time.Sleep(12 * time.Millisecond)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, []string{"oak.png", "wood.material"}) || w.Batches() != 1 {
			t.Fatalf("split polled save: %v", got)
		}
	})
}

// Native events can still be in the kernel when the Go channel drains.
// Only the first rename has a notification. Both files are already on disk.
func TestWatcherLateNotification(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var got []string
	w := NewWatcher(root, WatchConfig{Quiet: time.Millisecond}, func(_ context.Context, paths []string) {
		got = paths
		cancel()
	})
	write := func(file, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "images"), 0700); err != nil {
		t.Fatal(err)
	}
	write("images/oak.png", "old")
	write("unchanged", "old")
	known := w.scan()
	write("wood.material", "new")
	write("images/oak.png", "replacement")
	fw := &fsnotify.Watcher{Events: make(chan fsnotify.Event, 1)}
	fw.Events <- fsnotify.Event{Name: filepath.Join(root, "wood.material"), Op: fsnotify.Create}
	if err := w.runEvents(ctx, fw, known); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"images/oak.png", "wood.material"}) || w.Batches() != 1 {
		t.Fatalf("split save before notification: %v", got)
	}
}
