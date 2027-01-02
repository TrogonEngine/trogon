package world

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
)

// Rewrite returns the new content of one project file. Returning data
// unchanged (byte-equal) means the file needs no write. It must be a pure
// function of its arguments: [RewriteFiles] runs it on every file before
// writing any.
type Rewrite func(path string, data []byte) ([]byte, error)

// SceneRewrite returns the [Rewrite] that migrates a scene or prefab file
// to [SceneVersion] in memory and writes it in canonical form: ParseScene
// with migs, then MarshalScene. A file that is already current and
// canonical comes back unchanged.
func SceneRewrite(types *Types, migs *Migrations) Rewrite {
	return func(_ string, data []byte) ([]byte, error) {
		sc, err := ParseScene(data, types, migs)
		if err != nil {
			return nil, err
		}
		return MarshalScene(sc, types)
	}
}

// MigrateProject migrates every scene and prefab file of a project, all
// or nothing (blueprint §7, §15.7 "partial migration"): every file is read
// and migrated in memory first, and only if all of them succeed are the
// changed ones written, atomically as a set (see [RewriteFiles]). paths
// are relative to root, slash-separated; [SceneFiles] lists a project's.
// It returns the paths it wrote, sorted.
func MigrateProject(root *os.Root, paths []string, types *Types, migs *Migrations) ([]string, error) {
	return RewriteFiles(root, paths, SceneRewrite(types, migs))
}

// SceneFiles returns the scene and prefab files under root: the files
// whose names end in one of exts (".scene" and ".prefab" when exts is
// empty), skipping hidden directories, as slash-separated paths in sorted
// order.
func SceneFiles(root *os.Root, exts ...string) ([]string, error) {
	if len(exts) == 0 {
		exts = []string{".scene", ".prefab"}
	}
	var out []string
	err := fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != "." && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if slices.ContainsFunc(exts, func(e string) bool { return e != "" && strings.HasSuffix(d.Name(), e) }) {
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

// RewriteFiles rewrites a set of files under root, all or none: it reads
// every file and runs fn on each in memory; if any read or rewrite fails
// it returns every failure (errors.Join) and writes nothing. Otherwise it
// writes the files whose content changed as one atomic set:
//
//  1. For each changed file, a new copy and a backup of the old content
//     are written beside it (".<name>.rewrite~" and ".<name>.bak~", both
//     synced). A failure here removes them; no file was touched.
//  2. Each new copy is renamed over its file (an atomic replace on one
//     file system, so a file is never missing or half written), after
//     checking the file still holds what was read: a file changed by
//     someone else meanwhile fails with core.CodeConflict instead of
//     being overwritten (conventions W7). If a check or a rename fails,
//     the files already replaced are restored from their backups, in
//     reverse order, and the error is returned: every file again holds
//     what it held before.
//  3. The directories are synced and the backups removed.
//
// A crash in step 2 can leave some files replaced; their old content is
// in the ".bak~" files beside them. The temporary names end in "~" so the
// asset watcher ignores them. It returns the paths it wrote, sorted.
func RewriteFiles(root *os.Root, paths []string, fn Rewrite) ([]string, error) {
	return rewriteFiles(rootFS{root}, paths, fn)
}

// projectFS is the file access RewriteFiles needs, so tests can make any
// step fail. Names are slash-separated and relative to the project root.
type projectFS interface {
	ReadFile(name string) ([]byte, error)
	Mode(name string) (fs.FileMode, error)
	// WriteNew creates name, which must not exist, writes data and syncs.
	WriteNew(name string, data []byte, perm fs.FileMode) error
	Rename(oldname, newname string) error
	Remove(name string) error
	SyncDir(dir string) error
}

type rootFS struct{ r *os.Root }

func (f rootFS) ReadFile(name string) ([]byte, error) { return f.r.ReadFile(filepath.FromSlash(name)) }

func (f rootFS) Mode(name string) (fs.FileMode, error) {
	fi, err := f.r.Stat(filepath.FromSlash(name))
	if err != nil {
		return 0, err
	}
	return fi.Mode().Perm(), nil
}

func (f rootFS) WriteNew(name string, data []byte, perm fs.FileMode) error {
	w, err := f.r.OpenFile(filepath.FromSlash(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	if err == nil {
		err = w.Sync()
	}
	return errors.Join(err, w.Close())
}

func (f rootFS) Rename(oldname, newname string) error {
	return f.r.Rename(filepath.FromSlash(oldname), filepath.FromSlash(newname))
}

func (f rootFS) Remove(name string) error { return f.r.Remove(filepath.FromSlash(name)) }

func (f rootFS) SyncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil // directories cannot be synced there; renames are durable
	}
	d, err := f.r.Open(filepath.FromSlash(dir))
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// fileChange is one file RewriteFiles writes.
type fileChange struct {
	path, tmp, bak string
	old, new       []byte
	perm           fs.FileMode
}

func rewriteFiles(fsys projectFS, paths []string, fn Rewrite) ([]string, error) {
	paths = slices.Clone(paths)
	for i, p := range paths {
		paths[i] = path.Clean(filepath.ToSlash(p))
	}
	slices.Sort(paths)
	paths = slices.Compact(paths)

	// In memory: read and rewrite everything before writing anything.
	var changes []fileChange
	var errs []error
	for _, p := range paths {
		old, err := fsys.ReadFile(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
			continue
		}
		perm, err := fsys.Mode(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
			continue
		}
		out, err := fn(p, bytes.Clone(old))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
			continue
		}
		if bytes.Equal(out, old) {
			continue
		}
		dir, base := path.Split(p)
		changes = append(changes, fileChange{
			path: p, tmp: dir + "." + base + ".rewrite~", bak: dir + "." + base + ".bak~",
			old: old, new: out, perm: perm,
		})
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("nothing was written: %w", errors.Join(errs...))
	}
	if len(changes) == 0 {
		return nil, nil
	}

	// Step 1: new copies and backups beside each file.
	var made []string
	cleanup := func() error {
		var errs []error
		for _, name := range made {
			if err := fsys.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}
	for _, c := range changes {
		for _, w := range [...]struct {
			name string
			data []byte
		}{{c.bak, c.old}, {c.tmp, c.new}} {
			if err := fsys.WriteNew(w.name, w.data, c.perm); err != nil {
				return nil, fmt.Errorf("nothing was written: %s: %w", w.name, errors.Join(err, cleanup()))
			}
			made = append(made, w.name)
		}
	}

	// Step 2: replace each file, checking it still holds what was read.
	for i, c := range changes {
		err := checkUnchanged(fsys, c)
		if err == nil {
			err = fsys.Rename(c.tmp, c.path)
		}
		if err == nil {
			continue
		}
		var failed []error
		for j := i - 1; j >= 0; j-- {
			if rerr := fsys.Rename(changes[j].bak, changes[j].path); rerr != nil {
				failed = append(failed, fmt.Errorf("%s could not be restored; its old content is in %s: %w", changes[j].path, changes[j].bak, rerr))
				made = slices.DeleteFunc(made, func(n string) bool { return n == changes[j].bak })
			}
		}
		syncDirs(fsys, changes)
		if len(failed) > 0 {
			return nil, fmt.Errorf("%s: %w; rolling back failed: %w", c.path, err, errors.Join(append(failed, cleanup())...))
		}
		return nil, fmt.Errorf("nothing was written (rolled back): %s: %w", c.path, errors.Join(err, cleanup()))
	}

	// Step 3: make the renames durable, then drop the backups.
	written := make([]string, len(changes))
	for i, c := range changes {
		written[i] = c.path
	}
	if err := syncDirs(fsys, changes); err != nil {
		return written, fmt.Errorf("files written, but syncing their directories failed: %w", err)
	}
	var rest []error
	for _, c := range changes {
		if err := fsys.Remove(c.bak); err != nil && !errors.Is(err, fs.ErrNotExist) {
			rest = append(rest, err)
		}
	}
	if len(rest) > 0 {
		return written, fmt.Errorf("files written, but removing backups failed: %w", errors.Join(rest...))
	}
	return written, nil
}

// checkUnchanged fails with core.CodeConflict if c's file no longer holds
// what was read.
func checkUnchanged(fsys projectFS, c fileChange) error {
	now, err := fsys.ReadFile(c.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(now, c.old) {
		return core.Codef(core.CodeConflict, "%s changed on disk while it was being rewritten; re-read it and retry", c.path)
	}
	return nil
}

func syncDirs(fsys projectFS, changes []fileChange) error {
	var dirs []string
	for _, c := range changes {
		dirs = append(dirs, path.Dir(c.path))
	}
	slices.Sort(dirs)
	var errs []error
	for _, d := range slices.Compact(dirs) {
		errs = append(errs, fsys.SyncDir(d))
	}
	return errors.Join(errs...)
}
