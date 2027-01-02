package assets

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"
)

// WatchMode selects how a [Watcher] learns about changes.
type WatchMode uint8

// Watch modes.
const (
	// WatchAuto uses OS events (fsnotify) and falls back to polling where
	// the OS gives none (js/wasm, or an fsnotify error at start).
	WatchAuto WatchMode = iota
	// WatchEvents uses OS events only.
	WatchEvents
	// WatchPoll scans the tree on an interval. Network and WSL mounts send
	// no events and need it (§1, §15.15).
	WatchPoll
)

// WatchConfig configures a [Watcher].
type WatchConfig struct {
	Mode WatchMode
	// Quiet is the debounce: a batch is delivered once no change has
	// arrived for this long, so an editor's write-temp-then-rename lands
	// as one change (§15.15). Zero means 25 ms.
	Quiet time.Duration
	// MaxDelay bounds how long a batch waits while changes keep coming.
	// Zero means 150 ms.
	MaxDelay time.Duration
	// PollInterval is the polling period; zero means 100 ms, which keeps
	// polled hot reload inside the 200 ms M2 gate.
	PollInterval time.Duration
	// Log receives watcher errors; nil means slog.Default().
	Log *slog.Logger
}

// Watcher watches a directory tree and delivers debounced batches of
// changed paths: relative to the root, with forward slashes, sorted and
// without repeats. Hidden files and directories (a name starting with
// '.'), editor backups ("~", ".swp", ".tmp") and vim's "4913" probe are
// ignored by default. [Watcher.SetIncludeIgnored] can opt individual
// paths into the watch. Ordinary .meta files are always visible.
//
// It is the one file-watcher goroutine of §5.5: [Watcher.Run] is a task
// for a [core.TaskGroup] and calls the batch function on that task, so a
// slow consumer delays the next batch instead of queueing without bound.
type Watcher struct {
	addWatch func(*fsnotify.Watcher, string) error
	root     string
	dir      string // root without symbolic links, which a walk would not follow
	cfg      WatchConfig
	onBatch  func(ctx context.Context, paths []string)
	log      *slog.Logger

	batches   atomic.Uint64
	polling   atomic.Bool
	ready     chan struct{}
	readyOnce sync.Once
	running   atomic.Bool

	// Only Run touches include. Publish new filters through a single
	// coalescing slot so a busy builder never blocks event delivery.
	include  func(string, bool) bool
	updateMu sync.Mutex
	updates  chan watchUpdate
}

type watchUpdate struct {
	include func(string, bool) bool
	applied chan struct{}
}

// NewWatcher returns a watcher of root that calls onBatch with each batch.
func NewWatcher(root string, cfg WatchConfig, onBatch func(ctx context.Context, paths []string)) *Watcher {
	if cfg.Quiet <= 0 {
		cfg.Quiet = 25 * time.Millisecond
	}
	if cfg.MaxDelay <= 0 {
		cfg.MaxDelay = 150 * time.Millisecond
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 100 * time.Millisecond
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	return &Watcher{
		addWatch: (*fsnotify.Watcher).Add, root: root, dir: root, cfg: cfg,
		onBatch: onBatch, log: log, ready: make(chan struct{}), updates: make(chan watchUpdate, 1),
	}
}

// SetIncludeIgnored allows selected exceptions to [Ignored]. Include
// receives slash-separated paths relative to the root. For directories,
// return true when they may contain a wanted file. Version-control
// directories stay excluded. A nil function restores default filtering.
//
// The callback runs on the watcher task. The returned channel closes once
// Run applies the filter or a newer filter replaces it. When waiting for
// an update, also select on cancellation of the watcher task.
func (w *Watcher) SetIncludeIgnored(include func(path string, isDir bool) bool) <-chan struct{} {
	w.updateMu.Lock()
	defer w.updateMu.Unlock()
	select {
	case old := <-w.updates:
		close(old.applied)
	default:
	}
	u := watchUpdate{include, make(chan struct{})}
	w.updates <- u
	return u.applied
}

// Batches returns the number of batches delivered.
func (w *Watcher) Batches() uint64 { return w.batches.Load() }

// Polling reports whether the watcher fell back to, or was set to, polling.
func (w *Watcher) Polling() bool { return w.polling.Load() }

// Ready is closed once the watcher has started watching, so a change made
// after it is seen.
func (w *Watcher) Ready() <-chan struct{} { return w.ready }

// Ignored reports whether the watcher skips the relative path p by default.
func Ignored(p string) bool {
	for el := range strings.SplitSeq(p, "/") {
		if strings.HasPrefix(el, ".") && el != "." || strings.HasSuffix(el, "~") ||
			strings.HasSuffix(el, ".swp") || strings.HasSuffix(el, ".tmp") || el == "4913" {
			return true
		}
	}
	return false
}

// Run watches until ctx ends. It returns nil then, or an error if the tree
// cannot be watched at all.
func (w *Watcher) Run(ctx context.Context) error {
	if !w.running.CompareAndSwap(false, true) {
		return errors.New("watcher already running")
	}
	defer w.running.Store(false)
	select {
	case u := <-w.updates:
		w.include = u.include
		close(u.applied)
	default:
	}
	w.polling.Store(false)
	w.dir = w.root
	if dir, err := filepath.EvalSymlinks(w.root); err == nil {
		w.dir = dir
	}
	if w.cfg.Mode != WatchPoll {
		// Buffer bursts so a delayed consumer can see companion renames
		// already received by the OS reader at a debounce boundary.
		fw, err := fsnotify.NewBufferedWatcher(256)
		if err == nil {
			err = w.addTree(fw, ".")
			if err == nil {
				known := w.scan()
				err = w.runEvents(ctx, fw, known)
				_ = fw.Close()
				if err == nil || w.cfg.Mode == WatchEvents {
					return err
				}
				w.log.Warn("assets: lost file events, switching to polling", "err", err)
				w.polling.Store(true)
				return w.runPoll(ctx, known)
			}
			_ = fw.Close()
		}
		if w.cfg.Mode == WatchEvents {
			w.readyOnce.Do(func() { close(w.ready) })
			return err
		}
		w.log.Info("assets: file events unavailable; polling", "root", w.root, "err", err)
	}
	w.polling.Store(true)
	return w.runPoll(ctx, nil)
}

func (w *Watcher) accepts(r string, dir bool) bool {
	if !Ignored(r) {
		return true
	}
	if w.include == nil {
		return false
	}
	for part := range strings.SplitSeq(r, "/") {
		switch part {
		case ".git", ".hg", ".svn", ".bzr":
			return false
		}
	}
	return w.include(r, dir)
}

func (w *Watcher) rel(abs string, dir bool) (string, bool) {
	r, err := filepath.Rel(w.dir, abs)
	if err != nil || r == "." || !filepath.IsLocal(r) {
		return "", false
	}
	r = filepath.ToSlash(r)
	return r, w.accepts(r, dir)
}

// addTree adds dir (relative) and its subdirectories to fw.
func (w *Watcher) addTree(fw *fsnotify.Watcher, dir string) error {
	return filepath.WalkDir(filepath.Join(w.dir, dir), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if r, ok := w.rel(p, true); !ok && r != "" {
			return filepath.SkipDir
		}
		return w.addWatch(fw, p)
	})
}

// refresh changes the baseline only for newly included or excluded
// files. Installing a filter must not generate a synthetic rebuild, or
// erase an actual save already pending on the ordinary source tree.
func (w *Watcher) refresh(u watchUpdate, fw *fsnotify.Watcher, known map[string]fileStamp, d *debouncer) error {
	defer close(u.applied)
	old := w.include
	w.include = u.include
	for name := range known {
		if !w.accepts(name, false) {
			delete(known, name)
		}
	}
	for name := range d.pending {
		if !w.accepts(name, false) {
			delete(d.pending, name)
		}
	}
	if fw != nil {
		for _, p := range fw.WatchList() {
			if r, ok := w.rel(p, true); !ok && r != "" {
				_ = fw.Remove(p)
			}
		}
	}
	if u.include == nil {
		return nil
	}
	return filepath.WalkDir(w.dir, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		r, ok := w.rel(p, entry.IsDir())
		if !ok {
			if r != "" && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !Ignored(r) || old != nil && old(r, entry.IsDir()) {
			return nil
		}
		if entry.IsDir() {
			if fw != nil {
				return w.addWatch(fw, p)
			}
		} else if info, err := entry.Info(); err == nil {
			known[r] = fileStamp{info.Size(), info.ModTime()}
		}
		return nil
	})
}

// debouncer collects paths and says when a batch is due.
type debouncer struct {
	pending map[string]struct{}
	first   time.Time
	last    time.Time
}

func (d *debouncer) add(p string, now time.Time) {
	if d.pending == nil {
		d.pending = map[string]struct{}{}
	}
	if len(d.pending) == 0 {
		d.first = now
	}
	d.pending[p] = struct{}{}
	d.last = now
}

// due returns how long until the batch is due, and whether one is pending.
func (d *debouncer) due(now time.Time, quiet, maxDelay time.Duration) (time.Duration, bool) {
	if len(d.pending) == 0 {
		return 0, false
	}
	wait := min(d.last.Add(quiet).Sub(now), d.first.Add(maxDelay).Sub(now))
	return max(wait, 0), true
}

func (d *debouncer) take() []string {
	out := make([]string, 0, len(d.pending))
	for p := range d.pending {
		out = append(out, p)
	}
	clear(d.pending)
	slices.Sort(out)
	return out
}

func (w *Watcher) deliver(ctx context.Context, paths []string) {
	if ctx.Err() != nil {
		return
	}
	w.batches.Add(1)
	w.onBatch(ctx, paths)
}

func (w *Watcher) runEvents(ctx context.Context, fw *fsnotify.Watcher, known map[string]fileStamp) error {
	w.readyOnce.Do(func() { close(w.ready) })
	var d debouncer
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		if wait, ok := d.due(time.Now(), w.cfg.Quiet, w.cfg.MaxDelay); ok {
			if wait == 0 {
				// Bound the drain by a snapshot. Continuous writes must not
				// postpone delivery past MaxDelay indefinitely.
				for range len(fw.Events) {
					if ctx.Err() != nil {
						return nil
					}
					if err := w.collect(fw, known, &d, <-fw.Events); err != nil {
						return err
					}
				}
				if more, _ := d.due(time.Now(), w.cfg.Quiet, w.cfg.MaxDelay); more > 0 {
					continue
				}
				// The OS reader may not have forwarded a companion rename
				// yet. Reconcile once per batch, never on idle ticks. Retain
				// known until publication so overflow recovery sees deletes.
				cur := w.scan()
				d.reconcile(known, cur, true)
				if more, _ := d.due(time.Now(), w.cfg.Quiet, w.cfg.MaxDelay); more > 0 {
					continue
				}
				clear(known)
				maps.Copy(known, cur)
				w.deliver(ctx, d.take())
				continue
			}
			timer.Reset(wait)
		} else {
			timer.Reset(time.Hour)
		}
		select {
		case <-ctx.Done():
			return nil
		case u := <-w.updates:
			if err := w.refresh(u, fw, known, &d); err != nil {
				return err
			}
		case ev, ok := <-fw.Events:
			if !ok {
				if ctx.Err() != nil {
					return nil
				}
				return fs.ErrClosed
			}
			if err := w.collect(fw, known, &d, ev); err != nil {
				return err
			}
		case err, ok := <-fw.Errors:
			if !ok {
				if ctx.Err() != nil {
					return nil
				}
				return fs.ErrClosed
			}
			return err
		case <-timer.C:
		}
	}
}

func (w *Watcher) collect(fw *fsnotify.Watcher, known map[string]fileStamp, d *debouncer, ev fsnotify.Event) error {
	r, keep := w.rel(ev.Name, false)
	if !keep && (r == "" || w.include == nil) {
		return nil
	}
	isDir := false
	if ev.Has(fsnotify.Create) {
		if st, err := os.Lstat(ev.Name); err == nil {
			isDir = st.IsDir()
		}
	} else if ev.Op&^fsnotify.Chmod == fsnotify.Write {
		// Windows can report a parent timestamp change alongside a child
		// event. Reporting the parent would invalidate unrelated embeds.
		// The snapshot contains only files, so ordinary saves need no stat.
		if _, file := known[r]; !file {
			if st, err := os.Lstat(ev.Name); err == nil && st.IsDir() {
				return nil
			}
		}
	}
	if isDir || !keep && (ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename)) {
		keep = w.accepts(r, true)
	}
	if !keep {
		return nil
	}
	now := time.Now()
	if ev.Has(fsnotify.Rename) {
		// The folders inside a renamed one keep their watches, and inotify
		// would hand them back under the old names when they are added again.
		inside := filepath.Clean(ev.Name) + string(filepath.Separator)
		for _, p := range fw.WatchList() {
			if strings.HasPrefix(p+string(filepath.Separator), inside) {
				_ = fw.Remove(p) // it may be gone already
			}
		}
	}
	if isDir {
		// A new directory: watch it, and report what it
		// already holds (a directory moved in, or files made
		// before the watch was added).
		if err := w.addTree(fw, r); err != nil {
			return err
		}
		_ = filepath.WalkDir(ev.Name, func(p string, de fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			rr, ok := w.rel(p, de.IsDir())
			if !ok && de.IsDir() {
				return filepath.SkipDir
			}
			if ok && !de.IsDir() {
				known[rr] = fileStamp{}
				d.add(rr, now)
			}
			return nil
		})
		return nil
	}
	if ev.Op == fsnotify.Chmod {
		return nil
	}
	if ev.Has(fsnotify.Create) {
		known[r] = fileStamp{}
	}
	d.add(r, now)
	return nil
}

type fileStamp struct {
	size int64
	mod  time.Time
}

func (w *Watcher) scan() map[string]fileStamp {
	out := map[string]fileStamp{}
	_ = filepath.WalkDir(w.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		r, ok := w.rel(p, d.IsDir())
		if !ok {
			if d.IsDir() && r != "" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			out[r] = fileStamp{info.Size(), info.ModTime()}
		}
		return nil
	})
	return out
}

// Native events already advanced the deadline for pending paths. Polling
// uses each new file stamp as its only signal of continued activity.
func (d *debouncer) reconcile(prev, cur map[string]fileStamp, events bool) {
	now := time.Now()
	add := func(p string) {
		if _, pending := d.pending[p]; !events || !pending {
			d.add(p, now)
		}
	}
	for p, st := range cur {
		if old, ok := prev[p]; !ok || old != st {
			add(p)
		}
	}
	for p := range prev {
		if _, ok := cur[p]; !ok {
			add(p)
		}
	}
}

func (w *Watcher) runPoll(ctx context.Context, known map[string]fileStamp) error {
	prev := w.scan()
	var d debouncer
	if known == nil {
		w.readyOnce.Do(func() { close(w.ready) })
	} else {
		// A lost batch can include deletions and same-size rewrites. Recheck
		// the union once, then resume ordinary change-based polling.
		now := time.Now()
		for p := range known {
			d.add(p, now)
		}
		for p := range prev {
			d.add(p, now)
		}
	}
	poll := func() {
		cur := w.scan()
		d.reconcile(prev, cur, false)
		prev = cur
	}
	tick := time.NewTicker(w.cfg.PollInterval)
	defer tick.Stop()
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		if wait, ok := d.due(time.Now(), w.cfg.Quiet, w.cfg.MaxDelay); ok {
			if wait == 0 {
				// A file can change between the last poll and the quiet
				// deadline, even when both timers fire together.
				poll()
				if more, _ := d.due(time.Now(), w.cfg.Quiet, w.cfg.MaxDelay); more > 0 {
					continue
				}
				w.deliver(ctx, d.take())
				continue
			}
			timer.Reset(wait)
		}
		select {
		case <-ctx.Done():
			return nil
		case u := <-w.updates:
			if err := w.refresh(u, nil, prev, &d); err != nil {
				w.log.Warn("assets: refreshing file filters", "err", err)
			}
		case <-tick.C:
			poll()
		case <-timer.C:
		}
	}
}
