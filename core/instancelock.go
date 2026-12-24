package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// InstanceLockFile is where the instance lock lives, relative to the
// project directory (blueprint §10: one writer per project).
const InstanceLockFile = ".engine/instance.lock"

// ErrInstanceLocked reports a project another engine instance holds. The
// error message names the holder's process ID when it can be read.
const ErrInstanceLocked Error = "core: project is locked by another engine instance"

// InstanceLock is held by the one engine instance (editor or headless)
// that may write a project. Agents that need their own instance work in
// their own git worktree, which has its own lock.
//
// The lock is an operating-system lock on [InstanceLockFile]: flock on
// Unix systems, a file opened without write sharing on Windows. The
// system releases it when the process ends, however it ends, so a crash
// never leaves a stale lock behind. The file stays on disk and holds the
// holder's process ID for diagnosis. Platforms without file locking
// (js/wasm) get [errors.ErrUnsupported].
type InstanceLock struct {
	f    *os.File
	path string
}

// LockInstance takes the instance lock of the project in dir, creating
// the .engine directory if needed. It fails at once, without waiting, with
// [ErrInstanceLocked] if another instance holds it, including another lock
// taken by this process.
func LockInstance(dir string) (*InstanceLock, error) {
	path := filepath.Join(dir, filepath.FromSlash(InstanceLockFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("core: instance lock: %w", err)
	}
	f, err := lockFile(path)
	if err != nil {
		if err == ErrInstanceLocked {
			return nil, fmt.Errorf("%w: %s%s", ErrInstanceLocked, path, holder(path))
		}
		return nil, fmt.Errorf("core: instance lock %s: %w", path, err)
	}
	// Record who holds it. A failure here does not weaken the lock.
	if err := f.Truncate(0); err == nil {
		_, _ = f.WriteAt([]byte("pid "+strconv.Itoa(os.Getpid())+"\n"), 0)
	}
	return &InstanceLock{f: f, path: path}, nil
}

// holder returns " (held by pid N)" if the lock file names its holder.
func holder(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	pid, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "pid ")
	if !ok {
		return ""
	}
	return " (held by pid " + pid + ")"
}

// Path returns the lock file's path.
func (l *InstanceLock) Path() string { return l.path }

// Unlock releases the lock. Calling it again does nothing.
func (l *InstanceLock) Unlock() error {
	if l.f == nil {
		return nil
	}
	f := l.f
	l.f = nil
	return f.Close()
}
