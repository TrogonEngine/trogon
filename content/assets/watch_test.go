package assets

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/trogonengine/trogon/foundation/core"
)

func TestWatcherDirectoryWrite(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "boosts")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	w := NewWatcher(root, WatchConfig{}, nil)
	w.dir = root
	known := w.scan()
	var d debouncer
	collect := func(name string, op fsnotify.Op) {
		t.Helper()
		if err := w.collect(nil, known, &d, fsnotify.Event{Name: name, Op: op}); err != nil {
			t.Fatal(err)
		}
	}
	// Windows can report both the new file and the parent timestamp.
	file := filepath.Join(dir, "ignored.txt")
	if err := os.WriteFile(file, []byte("unrelated"), 0600); err != nil {
		t.Fatal(err)
	}
	collect(file, fsnotify.Create)
	collect(dir, fsnotify.Write)
	d.reconcile(known, w.scan(), true)
	if got := d.take(); !slices.Equal(got, []string{"boosts/ignored.txt"}) {
		t.Errorf("new file batch = %q", got)
	}
	collect(file, fsnotify.Write)
	collect(dir, fsnotify.Write|fsnotify.Chmod)
	if got := d.take(); !slices.Equal(got, []string{"boosts/ignored.txt"}) {
		t.Errorf("file write batch = %q", got)
	}
	collect(dir, fsnotify.Remove)
	if got := d.take(); !slices.Equal(got, []string{"boosts"}) {
		t.Errorf("directory removal batch = %q", got)
	}
}

func TestDebouncer(t *testing.T) {
	var d debouncer
	t0 := time.Unix(0, 0)
	quiet, maxDelay := 25*time.Millisecond, 150*time.Millisecond
	if _, ok := d.due(t0, quiet, maxDelay); ok {
		t.Fatal("empty debouncer is due")
	}
	d.add("b", t0)
	d.add("a", t0.Add(10*time.Millisecond))
	d.add("b", t0.Add(20*time.Millisecond))
	if w, _ := d.due(t0.Add(20*time.Millisecond), quiet, maxDelay); w != quiet {
		t.Errorf("wait %v after the last change, want the quiet time", w)
	}
	// Changes that never stop are still delivered after maxDelay.
	for i := range 20 {
		d.add("c", t0.Add(time.Duration(i)*10*time.Millisecond))
	}
	if w, _ := d.due(t0.Add(150*time.Millisecond), quiet, maxDelay); w != 0 {
		t.Errorf("wait %v at maxDelay", w)
	}
	if got := d.take(); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("batch %q", got)
	}
	if _, ok := d.due(t0, quiet, maxDelay); ok {
		t.Error("due after take")
	}
}

func TestIgnored(t *testing.T) {
	for p, want := range map[string]bool{
		"a.wgsl": false, "dir/a.wgsl.meta": false, ".git/HEAD": true, "dir/.hidden": true,
		"a.wgsl~": true, "dir/.a.wgsl.swp": true, "a.wgsl.swp": true, "a.tmp": true, "dir/4913": true,
		".engine/bake/x": true,
	} {
		if Ignored(p) != want {
			t.Errorf("Ignored(%q) = %v", p, !want)
		}
	}
}

// TestWatcherCoalescesBatches saves a burst of files, editor temporaries
// and a new directory, and checks they arrive as few batches holding
// exactly the real paths, in both modes.
func TestWatcherCoalescesBatches(t *testing.T) {
	for _, mode := range []WatchMode{WatchAuto, WatchPoll} {
		t.Run([]string{"events", "", "poll"}[mode], func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "old.txt"), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			var (
				mu      sync.Mutex
				batches [][]string
			)
			w := NewWatcher(root, WatchConfig{Mode: mode, Quiet: 50 * time.Millisecond, MaxDelay: time.Second, PollInterval: 20 * time.Millisecond, Log: slog.New(slog.DiscardHandler)},
				func(_ context.Context, paths []string) {
					mu.Lock()
					batches = append(batches, paths)
					mu.Unlock()
				})
			g := core.NewTaskGroup(context.Background(), "watch-test", nil)
			if err := g.Go("watcher", w.Run); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = g.Shutdown(5 * time.Second) }()
			<-w.Ready()

			write := func(p string) {
				full := filepath.Join(root, filepath.FromSlash(p))
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(p), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var want []string
			for i := range 10 {
				p := "f" + string(rune('0'+i)) + ".wgsl"
				write(p)
				want = append(want, p)
			}
			write(".hidden/x.wgsl")
			write("f0.wgsl.swp")
			write("f1.wgsl~")
			write("new/dir/g.wgsl")
			want = append(want, "new/dir/g.wgsl")
			if err := os.Remove(filepath.Join(root, "old.txt")); err != nil {
				t.Fatal(err)
			}
			want = append(want, "old.txt")
			slices.Sort(want)

			deadline := time.Now().Add(5 * time.Second)
			var got []string
			for time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
				mu.Lock()
				got = got[:0]
				for _, b := range batches {
					got = append(got, b...)
				}
				mu.Unlock()
				slices.Sort(got)
				got = slices.Compact(got)
				if slices.Equal(got, want) {
					break
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("paths %q, want %q", got, want)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(batches) > 3 {
				t.Errorf("%d batches for one burst: %q", len(batches), batches)
			}
		})
	}
}

// TestWatcherDebounceVirtualTime runs a polling watcher inside a synctest
// bubble, so the debounce timing is exact and costs no wall time (Q4).
// OS events cannot run in a bubble (the event goroutine sits in a system
// call), but both modes share the debouncer.
func TestWatcherDebounceVirtualTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const (
			poll     = 10 * time.Millisecond
			quiet    = 25 * time.Millisecond
			maxDelay = 145 * time.Millisecond
		)
		// Polls fall on multiples of 10 ms and every deadline on an odd
		// 5 ms, so no delivery is due at the instant of a poll: which of
		// two ready channels a select takes is random.
		root := t.TempDir()
		type batch struct {
			at    time.Duration
			paths []string
		}
		var (
			mu      sync.Mutex
			batches []batch
		)
		start := time.Now()
		w := NewWatcher(root, WatchConfig{Mode: WatchPoll, PollInterval: poll, Quiet: quiet, MaxDelay: maxDelay,
			Log: slog.New(slog.DiscardHandler)},
			func(_ context.Context, paths []string) {
				mu.Lock()
				batches = append(batches, batch{time.Since(start), paths})
				mu.Unlock()
			})
		g := core.NewTaskGroup(context.Background(), "watch-test", nil)
		if err := g.Go("watcher", w.Run); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := g.Shutdown(time.Second); err != nil {
				t.Error(err)
			}
		}()
		<-w.Ready()
		if !w.Polling() {
			t.Fatal("not polling")
		}
		sizes := map[string]int{}
		write := func(p string) {
			sizes[p]++ // a new size each time: the poll compares size and mtime
			if err := os.WriteFile(filepath.Join(root, p), make([]byte, sizes[p]), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		// sleepUntil advances virtual time to d after start and lets the
		// watcher do everything due by then.
		sleepUntil := func(d time.Duration) {
			time.Sleep(start.Add(d).Sub(time.Now()))
			synctest.Wait()
		}
		got := func() []batch {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(batches)
		}

		// A burst, written between polls: seen at 10 and 20 ms, delivered
		// as one batch once quiet for 25 ms after the last change.
		sleepUntil(5 * time.Millisecond)
		write("a.wgsl")
		sleepUntil(15 * time.Millisecond)
		write("b.wgsl")
		write("a.wgsl")
		sleepUntil(20*time.Millisecond + quiet - time.Nanosecond)
		if b := got(); len(b) != 0 {
			t.Fatalf("batch %v delivered before the quiet time", b)
		}
		sleepUntil(20*time.Millisecond + quiet)
		if b := got(); len(b) != 1 || b[0].at != 45*time.Millisecond || !slices.Equal(b[0].paths, []string{"a.wgsl", "b.wgsl"}) {
			t.Fatalf("batches %v, want [a.wgsl b.wgsl] at 45ms", b)
		}

		// Changes that never pause for the quiet time: each batch goes out
		// maxDelay after its first change was seen, with every path once.
		for d := 105 * time.Millisecond; d < 505*time.Millisecond; d += poll {
			sleepUntil(d)
			write("c.wgsl")
			if d%(4*poll) == 5*time.Millisecond {
				write("d.wgsl")
			}
		}
		sleepUntil(time.Second)
		b := got()[1:]
		want := []batch{
			{255 * time.Millisecond, []string{"c.wgsl", "d.wgsl"}}, // first seen at 110 ms
			{405 * time.Millisecond, []string{"c.wgsl", "d.wgsl"}}, // first seen at 260 ms
			{525 * time.Millisecond, []string{"c.wgsl", "d.wgsl"}}, // last written at 495 ms, seen at 500 ms
		}
		if len(b) != len(want) {
			t.Fatalf("batches %v, want %v", b, want)
		}
		for i := range want {
			if b[i].at != want[i].at || !slices.Equal(b[i].paths, want[i].paths) {
				t.Errorf("batch %d is %v, want %v", i, b[i], want[i])
			}
		}
		if n := w.Batches(); n != 4 {
			t.Errorf("Batches() = %d, want 4", n)
		}
	})
}

func TestWatcherRestartAndShutdown(t *testing.T) {
	for _, mode := range []WatchMode{WatchAuto, WatchPoll} {
		root := t.TempDir()
		notify := make(chan struct{}, 1)
		w := NewWatcher(root, WatchConfig{Mode: mode, Quiet: 10 * time.Millisecond, PollInterval: 5 * time.Millisecond}, func(ctx context.Context, paths []string) {
			select {
			case notify <- struct{}{}:
			case <-ctx.Done():
			}
		})
		for i := 0; i < 5; i++ {
			group := core.NewTaskGroup(context.Background(), "cycle", nil)
			if err := group.Go("watch", w.Run); err != nil {
				t.Fatal(err)
			}
			select {
			case <-w.Ready():
			case <-time.After(2 * time.Second):
				t.Fatal("no watcher")
			}
			deadline := time.Now().Add(3 * time.Second)
			for w.Batches() <= uint64(i) && time.Now().Before(deadline) {
				// On restart the original startup channel is already closed.
				if err := os.WriteFile(filepath.Join(root, "value"), []byte(time.Now().String()), 0600); err != nil {
					t.Fatal(err)
				}
				select {
				case <-notify:
				case <-time.After(50 * time.Millisecond):
				}
			}
			if err := group.Shutdown(time.Second); err != nil {
				t.Fatal(err)
			}
			if w.running.Load() || len(group.Running()) != 0 || w.Batches() <= uint64(i) {
				t.Fatal("watcher lifetime", i, w.Batches(), group.Running())
			}
		}
		t.Logf("mode %d: five cycles, no running tasks", mode)
	}
}

// An asset folder may be a symbolic link. Its paths stay relative to it.
func TestWatcherFollowsLinkedRoot(t *testing.T) {
	for _, mode := range []WatchMode{WatchEvents, WatchPoll} {
		disk, root := t.TempDir(), filepath.Join(t.TempDir(), "assets")
		if err := os.Mkdir(filepath.Join(disk, "props"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(disk, root); err != nil {
			t.Skip(err)
		}
		batches := make(chan []string, 1)
		w := NewWatcher(root, WatchConfig{Mode: mode, PollInterval: 20 * time.Millisecond, Log: slog.New(slog.DiscardHandler)},
			func(ctx context.Context, paths []string) {
				select {
				case batches <- paths:
				case <-ctx.Done():
				}
			})
		g := core.NewTaskGroup(context.Background(), "watch-test", nil)
		if err := g.Go("watcher", w.Run); err != nil {
			t.Fatal(err)
		}
		<-w.Ready()
		if err := os.WriteFile(filepath.Join(root, "props", "crate.png"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-batches:
			if !slices.Equal(got, []string{"props/crate.png"}) {
				t.Errorf("mode %d: batch %q", mode, got)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("mode %d: no batch", mode)
		}
		if err := g.Shutdown(5 * time.Second); err != nil {
			t.Error(err)
		}
	}
}
