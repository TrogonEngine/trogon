// Package vfs looks up asset paths the same way on every OS (rule W12,
// §15.15 "Case and Unicode in paths"): exact-case, and in Unicode NFC.
//
// Windows and macOS file systems are case-insensitive by default, and
// macOS's also folds Unicode normalization, so opening "Rock.png" there
// finds "rock.png", and a project that works on the author's Mac breaks on
// Linux and in the pak, which compare bytes. An [FS] refuses such a lookup
// on every OS: it checks each element of a path against the names its
// directory lists (fs.ReadDir), which are the names as stored, before it
// opens anything. A name that is not NFC is refused before that.
//
// Directory listings are cached: a lookup costs one map access per path
// element once the directories on its path are listed. A name the cached
// listing lacks lists that directory again before the lookup fails (a file
// created since). A file renamed in case only is the one change a cached
// listing cannot see; whoever watches the tree calls [FS.Forget] for each
// changed path.
//
// The NFC check uses the standard library only: golang.org/x/text would
// be a new dependency, which needs a reviewed licence record. Without a
// normalization table it is conservative. A name passes when it is valid
// UTF-8 and holds no combining mark (Unicode category M) and no rune of
// nfcUnsafeRanges. Every such name is in NFC, so two different passing names
// are never canonically equivalent; the cost is that a name in NFC that
// needs combining marks (most Indic and Thai text, Hebrew points) is
// refused too. Precomposed letters (é, ñ, ç, Å), Greek, Cyrillic, CJK,
// kana and Hangul syllables pass.
package vfs

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"sync"
)

// CaseError is a lookup whose path names an entry that exists only in
// another case (or with another Unicode form of the same letters, on a
// file system that folds those). It is an fs.ErrNotExist: on a
// case-sensitive file system the lookup would not find it either.
type CaseError struct {
	Path string // as looked up
	Want string // the path with the element as stored
}

func (e *CaseError) Error() string {
	return fmt.Sprintf("%s does not exist: the file is %s (asset paths are exact-case on every OS)", e.Path, e.Want)
}

// Is makes a CaseError an fs.ErrNotExist.
func (e *CaseError) Is(target error) bool { return target == fs.ErrNotExist }

// NFCError is a lookup of a path whose element is not in NFC. It is an
// fs.ErrInvalid.
type NFCError struct {
	Path string
	Msg  string // NFCProblem's message for the element
}

func (e *NFCError) Error() string { return e.Path + ": " + e.Msg }

// Is makes an NFCError an fs.ErrInvalid.
func (e *NFCError) Is(target error) bool { return target == fs.ErrInvalid }

// FS is an fs.FS whose lookups are exact-case and NFC whatever the file
// system under it does. It is safe for concurrent use.
type FS struct {
	fsys fs.FS

	mu   sync.Mutex
	dirs map[string]map[string]struct{} // directory -> the names it lists
}

// New returns an FS over fsys, such as an os.Root's FS.
func New(fsys fs.FS) *FS {
	return &FS{fsys: fsys, dirs: map[string]map[string]struct{}{}}
}

var (
	_ fs.FS         = (*FS)(nil)
	_ fs.ReadFileFS = (*FS)(nil)
	_ fs.StatFS     = (*FS)(nil)
	_ fs.ReadDirFS  = (*FS)(nil)
)

// Check reports whether name, a slash-separated path as fs.ValidPath
// takes it, names an existing entry with exactly that spelling: every
// element NFC and listed, byte for byte, by its directory. The error is a
// *NFCError, a *CaseError, or an fs.ErrNotExist or fs.ErrInvalid
// *fs.PathError.
func (f *FS) Check(name string) error {
	if !fs.ValidPath(name) {
		return &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	if name == "." {
		return nil
	}
	dir := "."
	rest := name
	for {
		elem, more, _ := strings.Cut(rest, "/")
		if msg := NFCProblem(elem); msg != "" {
			return &NFCError{Path: name, Msg: fmt.Sprintf("%q %s", elem, msg)}
		}
		stored, err := f.lookup(name, dir, elem)
		if err != nil {
			return err
		}
		if stored != elem {
			want := path.Join(dir, stored)
			if more != "" {
				want += "/" + more
			}
			return &CaseError{Path: name, Want: want}
		}
		if more == "" {
			return nil
		}
		dir = path.Join(dir, elem)
		rest = more
	}
}

// lookup returns elem as directory dir lists it: elem itself, or the
// name stored that differs from it only in case. It lists dir again once
// if the cached listing has neither (a file created since).
func (f *FS) lookup(name, dir, elem string) (string, error) {
	f.mu.Lock()
	names, cached := f.dirs[dir]
	_, ok := names[elem]
	f.mu.Unlock()
	if ok {
		return elem, nil
	}
	if cached {
		f.mu.Lock()
		delete(f.dirs, dir)
		f.mu.Unlock()
	}
	names, err := f.list(dir)
	if err != nil {
		return "", err
	}
	if _, ok := names[elem]; ok {
		return elem, nil
	}
	key := FoldKey(elem)
	for n := range names {
		if FoldKey(n) == key {
			return n, nil
		}
	}
	return "", &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

// list returns the names directory dir lists, from the cache or read now.
func (f *FS) list(dir string) (map[string]struct{}, error) {
	f.mu.Lock()
	names, ok := f.dirs[dir]
	f.mu.Unlock()
	if ok {
		return names, nil
	}
	entries, err := fs.ReadDir(f.fsys, dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, &fs.PathError{Op: "open", Path: dir, Err: fs.ErrNotExist}
		}
		return nil, err
	}
	names = make(map[string]struct{}, len(entries))
	for _, e := range entries {
		names[e.Name()] = struct{}{}
	}
	f.mu.Lock()
	f.dirs[dir] = names
	f.mu.Unlock()
	return names, nil
}

// Forget drops what is cached about p: the listing of its directory, and
// its own and those under it if it is a directory. Call it for every path
// that changed (a rename that changes only the case is the change the
// cache cannot see by itself).
func (f *FS) Forget(p string) {
	p = path.Clean(p)
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.dirs, path.Dir(p))
	for d := range f.dirs {
		if d == p || strings.HasPrefix(d, p+"/") || p == "." {
			delete(f.dirs, d)
		}
	}
}

// Open implements fs.FS: it opens name after Check.
func (f *FS) Open(name string) (fs.File, error) {
	if err := f.Check(name); err != nil {
		return nil, err
	}
	return f.fsys.Open(name)
}

// ReadFile implements fs.ReadFileFS.
func (f *FS) ReadFile(name string) ([]byte, error) {
	if err := f.Check(name); err != nil {
		return nil, err
	}
	return fs.ReadFile(f.fsys, name)
}

// Stat implements fs.StatFS.
func (f *FS) Stat(name string) (fs.FileInfo, error) {
	if err := f.Check(name); err != nil {
		return nil, err
	}
	return fs.Stat(f.fsys, name)
}

// ReadDir implements fs.ReadDirFS. It does not use the cache: it is how
// a tree is walked, and the names it returns are exact.
func (f *FS) ReadDir(name string) ([]fs.DirEntry, error) {
	if err := f.Check(name); err != nil {
		return nil, err
	}
	return fs.ReadDir(f.fsys, name)
}
