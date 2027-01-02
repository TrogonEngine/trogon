package browser

import (
	"io/fs"
	"os"
	"time"
)

// Memo keeps what was read from small files, so that a listing reads only
// those that changed since the one before. The zero Memo is empty. It is not
// safe for concurrent use.
type Memo[T any] struct {
	before, kept map[string]memoFile[T]
}

type memoFile[T any] struct {
	info  fs.FileInfo
	value T
}

// memoAge is how old a file must be to be kept. A younger one may change again
// without a change of its time or size.
const memoAge = 2 * time.Second

// Next starts a listing. Files that neither this one nor the last one asks
// for are forgotten.
func (m *Memo[T]) Next() { m.before, m.kept = m.kept, make(map[string]memoFile[T]) }

// Get returns what read returned for the file name, and calls it only if the
// file changed since. The caller must not change a value it shares.
func (m *Memo[T]) Get(root *os.Root, name string, read func() (T, error)) (T, error) {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return read() // it says what is wrong, or follows the link
	}
	f, ok := m.kept[name]
	if !ok {
		f, ok = m.before[name]
	}
	if !ok || f.info.Size() != info.Size() || !f.info.ModTime().Equal(info.ModTime()) || !os.SameFile(f.info, info) {
		v, err := read()
		if err != nil {
			return v, err
		}
		f = memoFile[T]{info, v}
	}
	if m.kept != nil && time.Since(info.ModTime()) > memoAge {
		m.kept[name] = f
	}
	return f.value, nil
}
