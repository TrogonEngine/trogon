// Package filehistory records the changes to the files of a folder. With a
// store it also keeps the contents, so an older version can be read and put
// back, also after a restart.
//
// A watcher says where to look and the log compares each file with what it
// knew. It sees a file as it is when it looks: of two saves within
// milliseconds it may keep only the second.
package filehistory

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

// The kinds of a [Record].
const (
	Added   = "added"
	Edited  = "edited"
	Deleted = "deleted"
)

var (
	// ErrNotFound means that the version never existed or has no contents
	// in the store.
	ErrNotFound = errors.New("not in the history")
	// ErrConflict means that the files are in a state a restore must not
	// overwrite.
	ErrConflict = errors.New("restore refused")
	// ErrNoStore means that the log keeps no contents.
	ErrNoStore = errors.New("the history keeps no file contents")
)

// Config configures a [Log]. Zero limits take the defaults.
type Config struct {
	// Dir is the store, on the same computer. Empty keeps the changes in
	// memory, without contents. Inside the watched folder its path needs a
	// hidden element, which watchers skip.
	Dir        string
	MaxRecords int   // changes kept: 10,000
	MaxFiles   int   // files watched: 100,000
	MaxFile    int64 // the largest file whose contents are kept: 256 MiB
	MaxBytes   int64 // of all contents: 4 GiB. Old changes go first.
	Now        func() time.Time
	Logger     *slog.Logger
}

// Record is one change to a file.
type Record struct {
	Seq    uint64
	Path   string
	Change string
	Time   time.Time
	Size   int64
	// Kept says that the contents after the change can be read and restored.
	Kept bool
	file file
}

// file is one state of a file. The zero file does not exist.
type file struct {
	exists bool
	size   int64
	mod    time.Time
	perm   fs.FileMode
	hash   string // of the contents in the store, or empty
}

// Log is the history of one folder. Its methods may be called from any
// goroutine once [Log.Scan] has returned.
type Log struct {
	root string
	cfg  Config

	mu      sync.Mutex
	store   *store
	id      string
	err     error
	known   map[string]file // the files now
	base    map[string]file // the files before the oldest record
	records []Record        // oldest first, their numbers without gaps
	newest  uint64
	start   uint64 // the newest record when Scan returned
	since   time.Time
	changed chan struct{}
}

// Open returns the history of root. Call [Log.Scan] before anything else.
func Open(root string, cfg Config) (*Log, error) {
	cfg.MaxRecords = cmp.Or(cfg.MaxRecords, 10_000)
	cfg.MaxFiles = cmp.Or(cfg.MaxFiles, 100_000)
	cfg.MaxFile = cmp.Or(cfg.MaxFile, 256<<20)
	cfg.MaxBytes = cmp.Or(cfg.MaxBytes, 4<<30)
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	l := &Log{root: root, cfg: cfg, id: strings.ToLower(rand.Text()[:12]), since: cfg.Now(),
		known: map[string]file{}, base: map[string]file{}, changed: make(chan struct{})}
	if cfg.Dir == "" {
		return l, nil
	}
	if err := l.open(); err != nil {
		return nil, fmt.Errorf("file history %s: %w", cfg.Dir, err)
	}
	return l, nil
}

// Close releases the store.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.store == nil {
		return nil
	}
	err := l.store.close()
	l.store = nil
	l.err = cmp.Or(l.err, error(fs.ErrClosed))
	return err
}

// ID names the history: a number of another history means nothing here.
func (l *Log) ID() string { return l.id }

// Keeps reports whether the log keeps contents.
func (l *Log) Keeps() bool { return l.cfg.Dir != "" }

// Fail ends the recording: every later call returns err.
func (l *Log) Fail(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.err = cmp.Or(l.err, err)
	l.wake()
}

func (l *Log) wake() {
	close(l.changed)
	l.changed = make(chan struct{})
}

// ignored reports whether p is left out: hidden files and folders, and what
// editors write beside a file. Watchers skip the same.
func ignored(p string) bool {
	for el := range strings.SplitSeq(p, "/") {
		if strings.HasPrefix(el, ".") {
			return true
		}
	}
	base := path.Base(p)
	return strings.HasSuffix(base, "~") || strings.HasSuffix(base, ".swp") || strings.HasSuffix(base, ".tmp") || base == "4913"
}

// Scan lists the files. The first scan of a store keeps their contents, and
// later ones record what changed while nothing was watching. Call it once the
// watcher sees changes, so that none falls between the two.
func (l *Log) Scan(ctx context.Context) error {
	root, err := os.OpenRoot(l.root)
	if err != nil {
		return err
	}
	defer root.Close()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return l.err
	}
	var paths []string
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case p == ".":
			return err
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		case ignored(p):
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case !d.Type().IsRegular():
			return nil
		case len(paths) == l.cfg.MaxFiles:
			return fmt.Errorf("over %d files, too many to watch", l.cfg.MaxFiles)
		}
		paths = append(paths, p)
		return nil
	})
	if err != nil {
		return err
	}
	first := l.store == nil || l.store.fresh
	if !first {
		here := map[string]bool{}
		for _, p := range paths {
			here[p] = true
		}
		for p := range l.known {
			if !here[p] {
				paths = append(paths, p)
			}
		}
		slices.Sort(paths)
	}
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := l.look(root, p, first, false); err != nil {
			return err
		}
	}
	if first {
		l.since = l.cfg.Now()
	}
	if l.store != nil && l.store.fresh {
		l.store.fresh = false
		if err := l.write(entry{Kind: kindReady}, file{}); err != nil {
			return err
		}
	}
	if err := l.trim(); err != nil {
		return err
	}
	l.start = l.newest
	return nil
}

// Update records what changed at paths. Paths that did not change, folders
// and files the log leaves out are fine.
func (l *Log) Update(paths []string) error {
	root, err := os.OpenRoot(l.root)
	if err != nil {
		return nil // the folder itself is gone or being replaced
	}
	defer root.Close()
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.update(root, paths, false)
}

func (l *Log) update(root *os.Root, paths []string, restoring bool) error {
	if l.err != nil {
		return l.err
	}
	before := l.newest
	var needed int64
	if l.store != nil {
		needed = l.store.current
	}
	for _, p := range paths {
		if err := l.look(root, p, false, restoring); err != nil {
			return err
		}
	}
	if l.store != nil && l.store.current < needed {
		// There is more room now for files that did not fit.
		var left []string
		for p, f := range l.known {
			if f.hash == "" {
				left = append(left, p)
			}
		}
		slices.Sort(left)
		for _, p := range left {
			if err := l.look(root, p, false, restoring); err != nil {
				return err
			}
		}
	}
	if l.newest != before {
		defer l.wake()
	}
	return l.trim()
}

// look compares the file at p with what is known of it. A base file is part
// of the state the history starts from, and gives no record.
func (l *Log) look(root *os.Root, p string, base, restoring bool) error {
	if !fs.ValidPath(p) || p == "." || ignored(p) {
		return nil
	}
	for range 3 {
		info, err := root.Lstat(p)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			// Unreadable: nothing to record. But it is gone if a parent is.
			if dir, derr := root.Stat(path.Dir(p)); derr == nil && dir.IsDir() {
				return nil
			}
			info = nil
		}
		if err := l.observe(root, p, base, info); !errors.Is(err, errFileChanging) {
			return err
		}
	}
	// Watchers will report another change. A restore must never overwrite a
	// file whose current contents could not be captured for undo.
	if restoring {
		return fmt.Errorf("%w: %q is still changing", ErrConflict, p)
	}
	return nil
}

func (l *Log) observe(root *os.Root, p string, base bool, info fs.FileInfo) error {
	old := l.known[p]
	var now file
	if info != nil && info.Mode().IsRegular() {
		now = file{exists: true, size: info.Size(), mod: info.ModTime().UTC(), perm: info.Mode().Perm()}
	}
	switch {
	case now.exists && old.exists && now.size == old.size && now.mod.Equal(old.mod) && (now.perm == old.perm || l.store == nil):
		return l.keep(root, p, now)
	case !now.exists && !old.exists:
		return nil
	}
	if now.exists && l.store != nil {
		hash, err := l.put(root, p, now, !base)
		switch {
		case errors.Is(err, errFileChanging), errors.Is(err, fs.ErrNotExist):
			return errFileChanging
		case err != nil:
			l.cfg.Logger.Warn("file history: contents not kept", "path", p, "err", err)
		}
		now.hash = hash
	}
	if old.hash != now.hash {
		l.store.ref(old.hash, -1)
		l.store.ref(now.hash, 1)
	}
	if base {
		l.known[p], l.base[p] = now, now
		return l.write(entry{Kind: kindBase, Path: p}, now)
	}
	if now.exists && old.exists && now.hash != "" && now.hash == old.hash {
		// Written again with the same contents, as a Git checkout does.
		l.known[p] = now
		restamp(l.records, l.base, p, now)
		return l.write(entry{Kind: kindSame, Path: p}, now)
	}
	r := Record{Seq: l.newest + 1, Path: p, Change: Edited, Time: l.cfg.Now().UTC(), Size: now.size, Kept: now.hash != "", file: now}
	switch {
	case !old.exists:
		r.Change = Added
	case !now.exists:
		r.Change = Deleted
	}
	if err := l.write(entry{Kind: r.Change, Seq: r.Seq, Time: r.Time, Path: p}, now); err != nil {
		return err
	}
	l.apply(r)
	return nil
}

// keep tries again to keep the contents of a file that did not change since
// they did not fit the store or the disk.
func (l *Log) keep(root *os.Root, p string, now file) error {
	if l.store == nil || l.known[p].hash != "" || now.size > l.cfg.MaxFile || now.size > l.cfg.MaxBytes-l.store.current {
		return nil
	}
	hash, err := l.put(root, p, now, true)
	if err != nil {
		if errors.Is(err, errFileChanging) {
			return err
		}
		if !errors.Is(err, fs.ErrNotExist) {
			l.cfg.Logger.Warn("file history: contents not kept", "path", p, "err", err)
		}
		return nil
	}
	now.hash = hash
	l.store.ref(hash, 1)
	l.known[p] = now
	restamp(l.records, l.base, p, now)
	return l.write(entry{Kind: kindSame, Path: p}, now)
}

// restamp gives the newest version of p the time, mode and hash of f, which has
// the same contents.
func restamp(records []Record, base map[string]file, p string, f file) {
	for i := len(records) - 1; i >= 0; i-- {
		if records[i].Path == p {
			records[i].file, records[i].Kept = f, f.hash != ""
			return
		}
	}
	base[p] = f
}

func (l *Log) apply(r Record) {
	l.newest = r.Seq
	l.records = append(l.records, r)
	if r.file.exists {
		l.known[r.Path] = r.file
	} else {
		delete(l.known, r.Path)
	}
}

func (l *Log) write(e entry, f file) error {
	if l.store == nil {
		return nil
	}
	if err := l.store.append(e, f); err != nil {
		l.err = fmt.Errorf("the file history cannot be written: %w", err)
		return l.err
	}
	return nil
}

// trim drops the oldest changes over the limits.
func (l *Log) trim() error {
	// Rewriting the store takes time, so each limit makes room for a while.
	drop := max(0, len(l.records)-l.cfg.MaxRecords)
	if l.store != nil {
		if drop > 0 {
			drop = min(len(l.records), max(drop, l.cfg.MaxRecords/10))
		}
		drop = max(drop, l.over())
	}
	if drop > 0 {
		for i := range l.records[:drop] {
			if r := &l.records[i]; r.file.exists {
				l.base[r.Path] = r.file
			} else {
				delete(l.base, r.Path)
			}
		}
		l.records = slices.Delete(l.records, 0, drop)
		l.since = l.cfg.Now()
		if len(l.records) > 0 {
			l.since = l.records[0].Time
		}
	}
	// Identical saves grow the journal without adding records. For large
	// folders, allow a full checkout before rewriting the base files.
	if l.store == nil || drop == 0 && l.store.same < max(l.cfg.MaxRecords, len(l.base)) {
		return nil
	}
	if err := l.compact(l.store); err != nil {
		l.err = fmt.Errorf("the file history cannot be written: %w", err)
		return l.err
	}
	return nil
}

// over returns how many of the oldest records have to go when the contents
// are over their limit: until they fit with a tenth of the room for old
// versions free. The files as they are now always stay.
func (l *Log) over() int {
	excess := l.store.bytes - l.cfg.MaxBytes
	if excess <= 0 {
		return 0
	}
	excess += (l.cfg.MaxBytes - l.store.current) / 10
	// Contents are needed until the next change of their file is dropped.
	last := map[string]int{}
	size := map[string]int64{}
	next := map[string]string{}
	for p, f := range l.base {
		next[p], size[f.hash] = f.hash, f.size
	}
	for i := range l.records {
		r := &l.records[i]
		if h := next[r.Path]; h != "" {
			last[h] = max(last[h], i+1)
		}
		next[r.Path], size[r.file.hash] = r.file.hash, r.file.size
	}
	for _, f := range l.known {
		delete(last, f.hash)
	}
	freed := make([]int64, len(l.records)+1)
	for h, i := range last {
		freed[i] += size[h]
	}
	for i, n := range freed {
		if excess -= n; excess <= 0 {
			return max(i, 1)
		}
	}
	return len(l.records)
}

// under reports whether p is dir or below it. An empty dir holds everything.
func under(p, dir string) bool {
	return dir == "" || p == dir || strings.HasPrefix(p, dir) && p[len(dir)] == '/'
}

// Newest returns the number of the newest change, the number changes since
// the start of this run count from, and a channel closed at the next change.
func (l *Log) Newest() (newest, start uint64, changed <-chan struct{}, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.newest, l.start, l.changed, l.err
}

func (l *Log) oldest() uint64 { return l.newest - uint64(len(l.records)) }

// After returns the difference between the state after change seq and now,
// one record per file in path order, for at most limit files, and the number
// to go on from. more says that other files changed too, missed that changes
// after seq were dropped.
func (l *Log) After(seq uint64, dir string, limit int) (rows []Record, next uint64, more, missed bool, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return nil, 0, false, false, l.err
	}
	oldest := l.oldest()
	if seq < oldest {
		seq, missed = oldest, true
	}
	type span struct{ first, last *Record }
	files := map[string]span{}
	next = l.newest
	for i := int(seq - oldest); i < len(l.records); i++ {
		r := &l.records[i]
		if !under(r.Path, dir) {
			continue
		}
		s, ok := files[r.Path]
		if !ok {
			if len(files) == limit {
				next, more = r.Seq-1, true
				break
			}
			s.first = r
		}
		s.last = r
		files[r.Path] = s
	}
	for _, s := range files {
		row := *s.last
		switch added, gone := s.first.Change == Added, s.last.Change == Deleted; {
		case added && gone:
			continue
		case added:
			row.Change = Added
		case !gone:
			row.Change = Edited // also when it was deleted and written again
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b Record) int { return strings.Compare(a.Path, b.Path) })
	return rows, next, more, missed, nil
}

// Before returns at most limit changes up to number seq, newest first, and
// the number to go on from, or 0 at the end. since is when the history
// starts.
func (l *Log) Before(seq uint64, dir string, limit int) (rows []Record, next uint64, since time.Time, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return nil, 0, time.Time{}, l.err
	}
	for _, r := range slices.Backward(l.records) {
		if r.Seq > seq || !under(r.Path, dir) {
			continue
		}
		if len(rows) == limit {
			return rows, r.Seq, l.since, nil
		}
		rows = append(rows, r)
	}
	return rows, 0, l.since, nil
}

// at returns the files below dir as they were after change seq.
func (l *Log) at(seq uint64, dir string) (map[string]file, error) {
	if seq < l.oldest() {
		return nil, fmt.Errorf("%w: changes that old were dropped", ErrNotFound)
	}
	files := map[string]file{}
	for p, f := range l.base {
		if under(p, dir) {
			files[p] = f
		}
	}
	for i := range l.records {
		r := &l.records[i]
		if r.Seq > seq {
			break
		}
		if !under(r.Path, dir) {
			continue
		}
		if r.file.exists {
			files[r.Path] = r.file
		} else {
			delete(files, r.Path)
		}
	}
	return files, nil
}

// Versions returns every version of the file p, newest first. The last one is
// how the history found it, without a Change, if the file existed then.
func (l *Log) Versions(p string) ([]Record, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return nil, l.err
	}
	var rows []Record
	for _, r := range slices.Backward(l.records) {
		if r.Path == p {
			rows = append(rows, r)
		}
	}
	if f := l.base[p]; f.exists {
		rows = append(rows, Record{Seq: l.oldest(), Path: p, Time: l.since.UTC(), Size: f.size, Kept: f.hash != "", file: f})
	}
	return rows, nil
}

// Read returns the contents of a file as it was after change seq, at most
// limit bytes, and its whole size.
func (l *Log) Read(seq uint64, p string, limit int64) ([]byte, int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.err != nil:
		return nil, 0, l.err
	case l.store == nil:
		return nil, 0, ErrNoStore
	}
	files, err := l.at(seq, p)
	if err != nil {
		return nil, 0, err
	}
	f := files[p]
	if !f.exists {
		return nil, 0, fmt.Errorf("%w: there was no file %q then", ErrNotFound, p)
	}
	if f.hash == "" {
		return nil, 0, fmt.Errorf("%w: the contents of %q were not kept", ErrNotFound, p)
	}
	data, err := l.store.read(f.hash, min(limit, f.size))
	return data, f.size, err
}

// Restore gives the files below dir the state they had after change seq:
// it writes older contents back, brings back deleted files and deletes files
// added since. A file keeps the .meta file that holds its ID. The restore is recorded as changes of its own, so it can be
// undone the same way. It returns those changes. With dry it writes nothing.
//
// It changes nothing unless every old version is available and every current
// one is kept.
func (l *Log) Restore(seq uint64, dir string, limit int, dry bool) ([]Record, error) {
	root, err := os.OpenRoot(l.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.store == nil && l.err == nil {
		return nil, ErrNoStore
	}
	// The path of one file brings its ID along.
	in := func(p string) bool { return under(p, dir) || dir != "" && p == dir+metaSuffix }
	state := func() (map[string]file, error) {
		want, err := l.at(seq, dir)
		if err != nil {
			return nil, err
		}
		if metas, _ := l.at(seq, dir+metaSuffix); dir != "" {
			maps.Copy(want, metas)
		}
		l.keepIDs(seq, want)
		return want, nil
	}
	want, err := state()
	if err != nil {
		return nil, err
	}
	// The watcher may not have told of the last saves yet. Keep them.
	touched := map[string]bool{}
	for p := range want {
		touched[p] = true
	}
	for p := range l.known {
		if in(p) {
			touched[p] = true
		}
	}
	paths := slices.Sorted(maps.Keys(touched))
	if err := l.update(root, paths, true); err != nil {
		return nil, err
	}
	// The update may have dropped old changes or kept more contents.
	if want, err = state(); err != nil {
		return nil, err
	}
	var plan []Record
	for _, p := range paths {
		now, then := l.known[p], want[p]
		if now == then || now.exists == then.exists && now.hash == then.hash && now.hash != "" {
			continue
		}
		if now.exists && now.hash == "" {
			return nil, fmt.Errorf("%w: the current contents of %q are not kept, so this could not be undone", ErrConflict, p)
		}
		if then.exists {
			if then.hash == "" {
				return nil, fmt.Errorf("%w: the older contents of %q were not kept", ErrNotFound, p)
			}
			if err := l.store.verify(then.hash); err != nil {
				return nil, fmt.Errorf("%w: the older contents of %q are damaged: %w", ErrNotFound, p, err)
			}
		}
		if info, err := root.Lstat(p); err == nil && !now.exists {
			return nil, fmt.Errorf("%w: %q is now %s, not a file", ErrConflict, p, kindOf(info))
		}
		r := Record{Path: p, Change: Edited, Size: then.size, Kept: then.exists, file: then}
		switch {
		case !now.exists:
			r.Change = Added
		case !then.exists:
			r.Change = Deleted
		}
		plan = append(plan, r)
	}
	if len(plan) > limit {
		return nil, fmt.Errorf("%w: it would change %d files, over %d; name a smaller folder", ErrConflict, len(plan), limit)
	}
	if dry || len(plan) == 0 {
		return plan, nil
	}
	first := l.newest + 1
	changed := make([]string, len(plan))
	for i, r := range plan {
		changed[i] = r.Path
	}
	// Delete first: a file added since may stand where a folder was.
	slices.SortStableFunc(plan, func(a, b Record) int {
		return cmp.Compare(rank(a.Change), rank(b.Change))
	})
	var failed error
	for i, r := range plan {
		if r.file.exists {
			failed = l.store.copyTo(root, r.Path, r.file, l.known[r.Path])
		} else if failed = root.Remove(r.Path); errors.Is(failed, fs.ErrNotExist) {
			failed = nil
		}
		if failed != nil {
			failed = fmt.Errorf("restored %d of %d files, then %s: %w", i, len(plan), r.Path, failed)
			break
		}
	}
	if err := l.update(root, changed, true); err != nil {
		return nil, errors.Join(failed, err)
	}
	var done []Record
	for _, r := range l.records {
		if r.Seq >= first {
			done = append(done, r)
		}
	}
	return done, failed
}

// metaSuffix names the file beside an asset that holds its ID.
const metaSuffix = ".meta"

// keepIDs lets every file of want keep its ID. The .meta file is written
// after the file itself, so a version may lie between the two. Without it the
// file would get a new ID, and nothing that uses it would find it.
func (l *Log) keepIDs(seq uint64, want map[string]file) {
	later := map[string]file{} // the first version of each .meta file after seq
	for _, r := range slices.Backward(l.records) {
		if r.Seq <= seq {
			break
		}
		if r.file.exists && strings.HasSuffix(r.Path, metaSuffix) {
			later[r.Path] = r.file
		}
	}
	for _, p := range slices.Collect(maps.Keys(want)) {
		meta := p + metaSuffix
		if strings.HasSuffix(p, metaSuffix) || want[meta].exists {
			continue
		}
		if now := l.known[meta]; now.exists {
			want[meta] = now
		} else if f := later[meta]; f.exists {
			want[meta] = f
		}
	}
}

func rank(change string) int {
	if change == Deleted {
		return 0
	}
	return 1
}

func kindOf(info fs.FileInfo) string {
	if info.IsDir() {
		return "a folder"
	}
	return "a link or special file"
}
