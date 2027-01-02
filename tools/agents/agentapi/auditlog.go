//go:build agentapi

package agentapi

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Audit log storage (blueprint §10, §11; decision "Agent review and
// retention"): the log lives in the project's .engine/audit/, which the
// files scope cannot write, as audit.log plus up to Keep-1 older segments
// audit.1.log (newest) to audit.<Keep-1>.log (oldest).
const (
	// AuditDir is the audit directory under a project root.
	AuditDir = ".engine/audit"
	// DefaultAuditSegment is the size at which a segment rotates.
	DefaultAuditSegment = 100 << 20
	// DefaultAuditKeep is the number of segments kept, the current one
	// included.
	DefaultAuditKeep = 5
)

// AuditLog is an append-only, rotating audit log: pass it as
// [Config.Audit]. Each Write must be one whole line; a line never spans
// two segments.
type AuditLog struct {
	dir     string
	segment int64
	keep    int

	mu     sync.Mutex
	f      *os.File // nil when it could not be opened again, and once closed
	size   int64
	closed bool
}

// OpenAuditLog opens the audit log in dir, creating it 0700, with the
// default segment size and count.
func OpenAuditLog(dir string) (*AuditLog, error) {
	return openAuditLog(dir, DefaultAuditSegment, DefaultAuditKeep)
}

func openAuditLog(dir string, segment int64, keep int) (*AuditLog, error) {
	if segment <= 0 || keep < 1 {
		return nil, errors.New("agentapi: audit log needs a positive segment size and count")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	l := &AuditLog{dir: dir, segment: segment, keep: keep}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *AuditLog) name(i int) string {
	if i == 0 {
		return filepath.Join(l.dir, "audit.log")
	}
	return filepath.Join(l.dir, fmt.Sprintf("audit.%d.log", i))
}

func (l *AuditLog) open() error {
	f, err := os.OpenFile(l.name(0), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size = f, info.Size()
	return nil
}

// Write appends one line, rotating first when it would overflow the
// current segment (a line longer than a segment gets a segment alone). If the
// rotation fails, the line goes to the current segment, Write returns the
// error with the line's length, and the next Write tries again.
func (l *AuditLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, os.ErrClosed
	}
	if l.f == nil {
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	var failed error
	if l.size > 0 && l.size+int64(len(p)) > l.segment {
		failed = l.rotate()
		if l.f == nil {
			return 0, failed
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, errors.Join(failed, err)
}

// rotate shifts the segments up by one and opens a new current one, or the
// old one again if the shift fails.
func (l *AuditLog) rotate() error {
	err := l.f.Close() // first: Windows does not rename an open file
	l.f = nil
	return errors.Join(err, l.shift(), l.open())
}

// shift makes room for a new current segment. Segments move up only as far
// as the first free place, so that a shift that failed halfway costs no more
// segments when it is tried again. Without one the oldest is dropped.
func (l *AuditLog) shift() error {
	last := 0
	for last < l.keep-1 {
		if _, err := os.Lstat(l.name(last)); errors.Is(err, os.ErrNotExist) {
			break
		}
		last++
	}
	if err := os.Remove(l.name(last)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for i := last - 1; i >= 0; i-- {
		if err := os.Rename(l.name(i), l.name(i+1)); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the log for good.
func (l *AuditLog) Close() error {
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
