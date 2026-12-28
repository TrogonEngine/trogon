package diagnostics

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// Release log defaults (blueprint §15.19: a rotating log file in the state
// directory, 3 files of 5 MiB).
const (
	DefaultLogBytes = 5 << 20
	DefaultLogFiles = 3
)

// LogFile is a rotating log: name.log is written until the next write
// would pass the size cap, then name.log becomes name.1.log, name.1.log
// becomes name.2.log and so on, and the oldest past the file count is
// removed. Files × size bounds the disk it uses, except while the files
// cannot be moved, as in a folder that became read-only: then name.log grows
// past the cap, so that no line is lost, and it tries again now and then. It
// is safe for concurrent use; wrap it in a slog handler.
type LogFile struct {
	mu       sync.Mutex
	dir      string
	name     string
	maxBytes int64
	files    int
	f        *os.File
	size     int64
	retry    int64 // after a failed rotation: the size to try the next at
	closed   bool
}

// OpenLogFile opens or creates dir/name.log for appending. maxBytes and
// files of zero mean [DefaultLogBytes] and [DefaultLogFiles].
func OpenLogFile(dir, name string, maxBytes int64, files int) (*LogFile, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultLogBytes
	}
	if files <= 0 {
		files = DefaultLogFiles
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	l := &LogFile{dir: dir, name: name, maxBytes: maxBytes, files: files}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

// Path returns the file being written, the newest.
func (l *LogFile) Path() string { return l.path(0) }

func (l *LogFile) path(i int) string {
	if i == 0 {
		return filepath.Join(l.dir, l.name+".log")
	}
	return filepath.Join(l.dir, fmt.Sprintf("%s.%d.log", l.name, i))
}

func (l *LogFile) open() error {
	f, err := os.OpenFile(l.path(0), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size = f, st.Size()
	return nil
}

// rotate shifts the files down by one and opens a new name.log.
func (l *LogFile) rotate() error {
	if l.f != nil {
		l.f.Close()
		l.f = nil
	}
	// Files move up only as far as the first free place, so that a shift
	// that failed halfway costs no more files when it is tried again.
	last := 0
	for last < l.files-1 {
		if _, err := os.Lstat(l.path(last)); errors.Is(err, os.ErrNotExist) {
			break
		}
		last++
	}
	if err := os.Remove(l.path(last)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for i := last - 1; i >= 0; i-- {
		if err := os.Rename(l.path(i), l.path(i+1)); err != nil {
			return err
		}
	}
	return l.open()
}

// Write appends b, rotating first when it would pass the cap. A single
// write larger than the cap is cut to the cap. After [LogFile.Close] it
// fails with [os.ErrClosed].
func (l *LogFile) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, os.ErrClosed
	}
	if l.f == nil { // the last rotation could not open the new file
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	n := len(b)
	if int64(len(b)) > l.maxBytes {
		b = b[:l.maxBytes]
	}
	if after := l.size + int64(len(b)); l.size > 0 && after > max(l.maxBytes, l.retry) {
		l.retry = 0
		if err := l.rotate(); err != nil {
			if l.f == nil {
				if open := l.open(); open != nil {
					return 0, errors.Join(err, open)
				}
			}
			l.retry = l.size + max(l.maxBytes/10, 1)
		}
	}
	w, err := l.f.Write(b)
	l.size += int64(w)
	if err != nil {
		return w, err
	}
	return n, nil
}

// Tail returns up to n of the last bytes logged, reaching into the
// previous file when the current one is shorter. For crash bundles.
func (l *LogFile) Tail(n int) []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []byte
	for i := 0; i < l.files && len(out) < n; i++ {
		b, err := readTail(l.path(i), int64(n-len(out)))
		if err != nil {
			break
		}
		out = append(b, out...)
	}
	return out
}

func readTail(path string, n int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	off := max(st.Size()-n, 0)
	b := make([]byte, st.Size()-off)
	_, err = f.ReadAt(b, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return b, nil
}

// Close closes the log for good.
func (l *LogFile) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}
