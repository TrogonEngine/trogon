//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/filehistory"
)

// FileWatcher reports changed paths of a folder until its context ends. The
// watcher of the assets package is one.
type FileWatcher interface {
	Run(ctx context.Context) error
	// Ready is closed once a change will be seen, or Run failed.
	Ready() <-chan struct{}
}

const (
	maxFileRows     = 500  // of one answer
	maxFilesRestore = 1000 // of one restore, which has to fit in the history
	maxFileText     = 256 << 10
	maxFileWait     = 30 * time.Second
)

// fileLog feeds the history of the asset root from its watcher.
type fileLog struct {
	*filehistory.Log
	ready chan struct{} // closed once the files are listed, or that failed
	stop  chan struct{} // closed when the engine shuts down
	once  sync.Once
}

// startFiles starts to record changes, if the host can watch the asset root.
func (p *Plugin) startFiles() error {
	if p.cfg.WatchFiles == nil || p.cfg.AssetRoot == "" {
		return nil
	}
	log, err := filehistory.Open(p.cfg.AssetRoot, filehistory.Config{Dir: p.cfg.FileHistory, MaxFiles: maxAssetFiles, Now: p.now, Logger: p.log})
	if err != nil {
		return err
	}
	f := &fileLog{Log: log, ready: make(chan struct{}), stop: make(chan struct{})}
	p.files = f
	failed := func(what string, err error) {
		p.log.Warn("agentapi: "+what, "err", err)
		f.Fail(errorf(core.CodeInternal, "%s; changes are not recorded (see logs.tail)", what))
	}
	watcher := p.cfg.WatchFiles(p.cfg.AssetRoot, func(ctx context.Context, paths []string) {
		select {
		case <-ctx.Done():
			return
		case <-f.ready:
		}
		if ctx.Err() == nil {
			if err := f.Update(paths); err != nil {
				failed("recording file changes failed", err)
			}
		}
	})
	if err := p.group.Go("files", func(ctx context.Context) error {
		if err := watcher.Run(ctx); err != nil && ctx.Err() == nil {
			failed("watching the asset root failed", err)
		}
		return nil
	}); err != nil {
		return err
	}
	return p.group.Go("files-scan", func(ctx context.Context) error {
		defer close(f.ready)
		select {
		case <-ctx.Done():
			return nil
		case <-watcher.Ready():
		}
		if err := f.Scan(ctx); err != nil && ctx.Err() == nil {
			failed("listing the asset root failed", err)
		}
		return nil
	})
}

// release ends the calls that wait for a change.
func (f *fileLog) release() {
	if f != nil {
		f.once.Do(func() { close(f.stop) })
	}
}

func (f *fileLog) close() error {
	if f == nil {
		return nil
	}
	return f.Close()
}

func (f *fileLog) version(seq uint64) string { return f.ID() + "." + strconv.FormatUint(seq, 10) }

func (f *fileLog) rows(records []filehistory.Record) []agent.FileChange {
	rows := make([]agent.FileChange, len(records))
	for i, r := range records {
		rows[i] = agent.FileChange{Path: r.Path, Change: r.Change, Size: r.Size, Kept: r.Kept}
		if r.Seq > 0 {
			rows[i].Version, rows[i].Time = f.version(r.Seq), r.Time.UTC().Format(time.RFC3339Nano)
		}
	}
	return rows
}

// fileHistory returns the history once the files are listed.
func (p *Plugin) fileHistory(ctx context.Context) (*fileLog, error) {
	f := p.files
	switch {
	case p.cfg.AssetRoot == "":
		return nil, errorf(core.CodeInvalid, "this engine instance has no asset root (headless -agent-asset-root)")
	case f == nil:
		return nil, errorf(core.CodeNotFound, "this host does not watch its files")
	}
	select {
	case <-f.ready:
		return f, nil
	case <-f.stop:
		return nil, errRestarting()
	case <-ctx.Done():
		return nil, &apiError{code: core.CodeBusy, msg: "the asset root is still being listed", retry: time.Second}
	}
}

// parse returns the number of a version or cursor.
func (f *fileLog) parse(version string) (uint64, error) {
	newest, _, _, err := f.Newest()
	if err != nil {
		return 0, fileError(err)
	}
	id, n, _ := strings.Cut(version, ".")
	seq, err := strconv.ParseUint(n, 10, 64)
	if err != nil || id != f.ID() || seq > newest {
		return 0, errorf(core.CodeInvalid, "%q is malformed or from another history; call files.history for one", version)
	}
	return seq, nil
}

// state returns the number that version, or the state before it, stands for.
func (f *fileLog) state(version string, before bool) (uint64, error) {
	seq, err := f.parse(version)
	if err != nil || !before {
		return seq, err
	}
	if seq == 0 {
		return 0, errorf(core.CodeNotFound, "nothing is recorded before %q", version)
	}
	return seq - 1, nil
}

func checkUnder(dir string) error {
	if dir != "" && (dir == "." || !fs.ValidPath(dir)) {
		return errorf(core.CodeInvalid, "path %q: name a file or folder by its clean, relative path in the asset root", dir)
	}
	return nil
}

func fileLimit(n int) (int, error) {
	if n < 0 {
		return 0, errorf(core.CodeInvalid, "limit must not be negative")
	}
	if n == 0 {
		n = maxFileRows
	}
	return min(n, maxFileRows), nil
}

func errRestarting() error {
	return &apiError{code: core.CodeRestarting, msg: "the engine is shutting down; reconnect"}
}

// fileError gives an error of the history its code.
func fileError(err error) error {
	if _, ok := errors.AsType[*apiError](err); ok || err == nil {
		return err
	}
	switch {
	case errors.Is(err, filehistory.ErrNoStore):
		return errorf(core.CodeNotFound, "this host keeps no older versions of files (headless -agent-file-history)")
	case errors.Is(err, filehistory.ErrNotFound):
		return errorf(core.CodeNotFound, "%v", err)
	case errors.Is(err, filehistory.ErrConflict):
		return errorf(core.CodeConflict, "%v", err)
	}
	return errorf(core.CodeInternal, "%v", err)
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
	limit, err := fileLimit(in.Limit)
	if err := errors.Join(err, checkUnder(in.Under)); err != nil {
		return nil, err
	}
	f, err := p.fileHistory(ctx)
	if err != nil {
		return nil, err
	}
	_, seq, _, _ := f.Newest() // where this run started
	if in.Cursor != "" {
		if seq, err = f.parse(in.Cursor); err != nil {
			return nil, err
		}
	}
	// Answer before the deadline every request has.
	wait := min(time.Duration(in.WaitMS)*time.Millisecond, time.Duration(p.limits.RequestTimeoutMS)*time.Millisecond/2)
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	for {
		_, _, changed, _ := f.Newest() // before After, so no change falls between
		rows, next, more, missed, err := f.After(seq, in.Under, limit)
		if err != nil {
			return nil, fileError(err)
		}
		res := &agent.FilesChangesResult{Changes: f.rows(rows), NextCursor: f.version(next), Truncated: more, Missed: missed}
		if len(rows) > 0 || more || missed || wait == 0 {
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
	limit, err := fileLimit(in.Limit)
	if err := errors.Join(err, checkUnder(in.Under)); err != nil {
		return nil, err
	}
	f, err := p.fileHistory(ctx)
	if err != nil {
		return nil, err
	}
	seq := uint64(math.MaxUint64)
	if in.Cursor != "" {
		if seq, err = f.parse(in.Cursor); err != nil {
			return nil, err
		}
	}
	rows, next, since, err := f.Before(seq, in.Under, limit)
	if err != nil {
		return nil, fileError(err)
	}
	res := &agent.FilesHistoryResult{Changes: f.rows(rows), Since: since.UTC().Format(time.RFC3339Nano)}
	if next > 0 {
		res.NextCursor = f.version(next)
	}
	return res, nil
}

// filesRead serves files.read.
func (p *Plugin) filesRead(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	in, err := decode[agent.FilesReadParams](params)
	if err != nil {
		return nil, err
	}
	if in.Path == "" {
		return nil, errorf(core.CodeInvalid, "path: name the file")
	}
	if err := checkUnder(in.Path); err != nil {
		return nil, err
	}
	f, err := p.fileHistory(ctx)
	if err != nil {
		return nil, err
	}
	seq, err := f.state(in.Version, in.Before)
	if err != nil {
		return nil, err
	}
	data, size, err := f.Read(seq, in.Path, maxFileText)
	if err != nil {
		return nil, fileError(err)
	}
	res := &agent.FilesReadResult{Path: in.Path, Size: size}
	cut := int64(len(data)) < size
	for i := 0; cut && i < utf8.UTFMax-1 && !utf8.Valid(data); i++ {
		data = data[:len(data)-1] // the cut may have split a character
	}
	if res.Binary = !utf8.Valid(data); !res.Binary {
		res.Text = &agent.Text{Text: string(data), Source: "file", Truncated: cut}
	}
	return res, nil
}

// filesRestore serves files.restore.
func (p *Plugin) filesRestore(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	in, err := decode[agent.FilesRestoreParams](params)
	if err != nil {
		return nil, err
	}
	if in.All == (in.Under != "") {
		return nil, errorf(core.CodeInvalid, "name the file or folder to roll back in under, or set all for every file")
	}
	if err := checkUnder(in.Under); err != nil {
		return nil, err
	}
	f, err := p.fileHistory(ctx)
	if err != nil {
		return nil, err
	}
	seq, err := f.state(in.Version, in.Before)
	if err != nil {
		return nil, err
	}
	p.assetFiles.Lock()
	defer p.assetFiles.Unlock()
	p.assetPages = assetPages{}
	rows, err := f.Restore(seq, in.Under, maxFilesRestore, in.DryRun)
	if err != nil {
		return nil, fileError(err)
	}
	res := &agent.FilesRestoreResult{Changes: f.rows(rows[:min(len(rows), maxFileRows)]), Total: len(rows), DryRun: in.DryRun}
	if len(rows) > 0 && !in.DryRun {
		res.Undo = f.version(rows[0].Seq - 1)
	}
	return res, nil
}
