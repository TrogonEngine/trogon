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

	mu   sync.Mutex
	f    *os.File
	size int64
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
// current segment (a line longer than a segment gets a segment alone).
func (l *AuditLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return 0, os.ErrClosed
	}
	if l.size > 0 && l.size+int64(len(p)) > l.segment {
		if err := l.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// rotate drops the oldest segment and shifts the others up by one.
func (l *AuditLog) rotate() error {
	if err := l.f.Close(); err != nil {
		return err
	}
	l.f = nil
	_ = os.Remove(l.name(l.keep - 1))
	for i := l.keep - 2; i >= 0; i-- {
		if err := os.Rename(l.name(i), l.name(i+1)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return l.open()
}

// Close closes the current segment.
func (l *AuditLog) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}
