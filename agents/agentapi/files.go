//go:build agentapi

package agentapi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
)

// FileWatcher reports changed paths of a folder until its context ends. The
// watcher of the assets package is one.
type FileWatcher interface {
	Run(ctx context.Context) error
	// Ready is closed once a change will be seen, or Run failed.
	Ready() <-chan struct{}
}

const (
	maxFileRecords = 10_000 // changes kept
	maxFileRows    = 500    // of one answer
	maxFileWait    = 30 * time.Second
)

type fileStamp struct {
	size int64
	mod  time.Time
}

type fileRecord struct {
	seq    uint64
	path   string
	change string
	time   time.Time
	size   int64
}

func (r *fileRecord) row() agent.FileChange {
	return agent.FileChange{Path: r.path, Change: r.change, Time: r.time.UTC().Format(time.RFC3339Nano), Size: r.size}
}

// fileLog records the changes to the files below a folder. The watcher says
// where to look; the log compares each file with what it knew, so a path
// reported twice gives one record.
type fileLog struct {
	root    string
	now     func() time.Time
	watcher FileWatcher
	ready   chan struct{} // closed once known holds the files, or err is set
	stop    chan struct{} // closed when the engine shuts down
	once    sync.Once

	mu      sync.Mutex
	err     error
	known   map[string]fileStamp
	records []fileRecord // oldest first, their seq without gaps
	newest  uint64
	since   time.Time
	changed chan struct{} // closed and replaced with each batch of records
}

// startFiles starts to record changes, if the host can watch the asset root.
func (p *Plugin) startFiles() error {
	if p.cfg.WatchFiles == nil || p.cfg.AssetRoot == "" {
		return nil
	}
	f := &fileLog{root: p.cfg.AssetRoot, now: p.now, ready: make(chan struct{}), stop: make(chan struct{}), changed: make(chan struct{})}
	f.watcher = p.cfg.WatchFiles(f.root, f.batch)
	p.files = f
	if err := p.group.Go("files", func(ctx context.Context) error {
		if err := f.watcher.Run(ctx); err != nil && ctx.Err() == nil {
			p.log.Warn("agentapi: watching the asset root failed", "err", err)
			f.fail(errorf(core.CodeInternal, "watching the asset root failed; its changes are no longer recorded"))
		}
		return nil
	}); err != nil {
		return err
	}
	return p.group.Go("files-baseline", f.baseline)
}

func (f *fileLog) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = cmp.Or(f.err, err)
	close(f.changed)
	f.changed = make(chan struct{})
}

// baseline lists the files once the watcher sees changes, so none falls
// between the two.
func (f *fileLog) baseline(ctx context.Context) error {
	defer close(f.ready)
	select {
	case <-ctx.Done():
		return nil
	case <-f.watcher.Ready():
	}
	known := map[string]fileStamp{}
	root, err := os.OpenRoot(f.root)
	if err == nil {
		defer root.Close()
		err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case errors.Is(err, fs.ErrNotExist):
				return nil
			case err != nil:
				return err
			case d.IsDir() && p != "." && strings.HasPrefix(d.Name(), "."):
				return fs.SkipDir
			case !d.Type().IsRegular():
				return nil
			case len(known) == maxAssetFiles:
				return errorf(core.CodeQuota, "the asset root has over %d files, too many to watch", maxAssetFiles)
			}
			if info, err := d.Info(); err == nil {
				known[p] = fileStamp{info.Size(), info.ModTime()}
			}
			return nil
		})
	}
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		if _, ok := errors.AsType[*apiError](err); !ok {
			err = errorf(core.CodeInternal, "listing the asset root failed")
		}
		f.fail(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.known, f.since = known, f.now()
	return nil
}

// batch records what changed at paths. The watcher calls it.
func (f *fileLog) batch(ctx context.Context, paths []string) {
	select {
	case <-ctx.Done():
		return
	case <-f.ready:
		if ctx.Err() != nil {
			return
		}
	}
	root, err := os.OpenRoot(f.root)
	if err != nil {
		return // the root itself is gone or being replaced
	}
	defer root.Close()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return
	}
	before := f.newest
	for _, p := range paths {
		info, err := root.Lstat(p)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			continue // unreadable: a later change reports it
		}
		old, had := f.known[p]
		r := fileRecord{path: p, time: f.now()}
		switch has := err == nil && info.Mode().IsRegular(); {
		case has:
			st := fileStamp{info.Size(), info.ModTime()}
			if had && old == st {
				continue
			}
			f.known[p], r.size = st, st.size
			if r.change = agent.FileAdded; had {
				r.change = agent.FileEdited
			}
		case had:
			delete(f.known, p)
			r.change = agent.FileDeleted
		default:
			continue
		}
		f.newest++
		r.seq = f.newest
		f.records = append(f.records, r)
	}
	if f.newest == before {
		return
	}
	if over := len(f.records) - maxFileRecords; over > 0 {
		f.records = slices.Delete(f.records, 0, over)
		f.since = f.records[0].time
	}
	close(f.changed)
	f.changed = make(chan struct{})
}

// release ends the calls that wait for a change.
func (f *fileLog) release() {
	if f != nil {
		f.once.Do(func() { close(f.stop) })
	}
}

// under reports whether p is dir or below it. An empty dir holds everything.
func under(p, dir string) bool {
	return dir == "" || p == dir || strings.HasPrefix(p, dir) && p[len(dir)] == '/'
}

// after returns the difference between the change numbered seq and now, for
// at most limit files, and the number to go on from.
func (f *fileLog) after(seq uint64, dir string, limit int) (rows []agent.FileChange, next uint64, truncated, missed bool) {
	oldest := f.newest - uint64(len(f.records))
	if seq < oldest {
		seq, missed = oldest, true
	}
	type span struct{ first, last *fileRecord }
	files := map[string]span{}
	next = f.newest
	for i := int(seq - oldest); i < len(f.records); i++ {
		r := &f.records[i]
		if !under(r.path, dir) {
			continue
		}
		s, ok := files[r.path]
		if !ok {
			if len(files) == limit {
				next, truncated = r.seq-1, true
				break
			}
			s.first = r
		}
		s.last = r
		files[r.path] = s
	}
	rows = []agent.FileChange{}
	for _, s := range files {
		row := s.last.row()
		switch added, gone := s.first.change == agent.FileAdded, s.last.change == agent.FileDeleted; {
		case added && gone:
			continue
		case added:
			row.Change = agent.FileAdded
		case !gone:
			row.Change = agent.FileEdited // also when it was deleted and written again
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b agent.FileChange) int { return strings.Compare(a.Path, b.Path) })
	return rows, next, truncated, missed
}

// fileCursor names a change of this server run, so that a cursor from
// another run is refused instead of giving wrong changes.
func (p *Plugin) fileCursor(seq uint64) string {
	return p.epoch[len(p.epoch)-12:] + "." + strconv.FormatUint(seq, 10)
}

// fileQuery checks what the two methods share, waits until the files are
// listed and returns the change the cursor names, or 0.
func (p *Plugin) fileQuery(ctx context.Context, cursor, dir string, limit int) (*fileLog, uint64, int, error) {
	f := p.files
	switch {
	case p.cfg.AssetRoot == "":
		return nil, 0, 0, errorf(core.CodeInvalid, "this engine instance has no asset root (headless -agent-asset-root)")
	case f == nil:
		return nil, 0, 0, errorf(core.CodeNotFound, "this host does not watch its files")
	case dir != "" && (dir == "." || !fs.ValidPath(dir)):
		return nil, 0, 0, errorf(core.CodeInvalid, "under %q: name a file or folder by its clean, relative path in the asset root", dir)
	case limit < 0:
		return nil, 0, 0, errorf(core.CodeInvalid, "limit must not be negative")
	case limit == 0 || limit > maxFileRows:
		limit = maxFileRows
	}
	select {
	case <-f.ready:
	case <-f.stop:
		return nil, 0, 0, errRestarting()
	case <-ctx.Done():
		return nil, 0, 0, &apiError{code: core.CodeBusy, msg: "the asset root is still being listed", retry: time.Second}
	}
	var seq uint64
	if cursor != "" {
		run, n, _ := strings.Cut(cursor, ".")
		var err error
		seq, err = strconv.ParseUint(n, 10, 64)
		f.mu.Lock()
		newest := f.newest
		f.mu.Unlock()
		if err != nil || seq > newest || p.fileCursor(seq) != run+"."+n {
			return nil, 0, 0, errorf(core.CodeInvalid, "the cursor is malformed or from another server run; call again without it")
		}
	}
	return f, seq, limit, nil
}

func errRestarting() error {
	return &apiError{code: core.CodeRestarting, msg: "the engine is shutting down; reconnect"}
}

// filesChanges serves files.changes.
func (p *Plugin) filesChanges(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	in, err := decode[agent.FilesChangesParams](params)
	if err != nil {
		return nil, err
	}
	if in.WaitMS < 0 || in.WaitMS > int(maxFileWait/time.Millisecond) {
		return nil, errorf(core.CodeInvalid, "wait_ms must be 0 to %d", maxFileWait/time.Millisecond)
	}
	f, seq, limit, err := p.fileQuery(ctx, in.Cursor, in.Under, in.Limit)
	if err != nil {
		return nil, err
	}
	// Answer before the deadline every request has.
	wait := min(time.Duration(in.WaitMS)*time.Millisecond, time.Duration(p.limits.RequestTimeoutMS)*time.Millisecond/2)
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	for {
		f.mu.Lock()
		rows, next, truncated, missed := f.after(seq, in.Under, limit)
		failed, changed := f.err, f.changed
		f.mu.Unlock()
		if failed != nil {
			return nil, failed
		}
		res := &agent.FilesChangesResult{Changes: rows, NextCursor: p.fileCursor(next), Truncated: truncated, Missed: missed}
		if len(rows) > 0 || truncated || missed || wait == 0 {
			return res, nil
		}
		select {
		case <-changed:
		case <-timeout.C:
			return res, nil
		case <-f.stop:
			return nil, errRestarting()
		case <-ctx.Done():
			return nil, errRestarting()
		}
	}
}

// filesHistory serves files.history.
func (p *Plugin) filesHistory(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	in, err := decode[agent.FilesHistoryParams](params)
	if err != nil {
		return nil, err
	}
	f, seq, limit, err := p.fileQuery(ctx, in.Cursor, in.Under, in.Limit)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	res := &agent.FilesHistoryResult{Changes: []agent.FileChange{}, Since: f.since.UTC().Format(time.RFC3339Nano)}
	for i := len(f.records) - 1; i >= 0; i-- {
		r := &f.records[i]
		if in.Cursor != "" && r.seq > seq || !under(r.path, in.Under) {
			continue
		}
		if len(res.Changes) == limit {
			res.NextCursor = p.fileCursor(r.seq)
			break
		}
		res.Changes = append(res.Changes, r.row())
	}
	return res, nil
}
