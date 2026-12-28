package core

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// WriteFileAtomic publishes a private file inside an existing directory.
// An error before rename leaves the previous version intact. An error
// after rename means the new file is visible but durability is uncertain.
func WriteFileAtomic(name string, data []byte) error {
	return WriteFileAtomicChecked(name, data, nil)
}

// WriteFileAtomicChecked stages and syncs data before invoking check.
// A failed check leaves the destination untouched. Rename is atomic,
// but an uncooperative writer could still race between check and rename.
func WriteFileAtomicChecked(name string, data []byte, check func() error) error {
	return writeFile(name, 0o600, 0o600, data, check)
}

// WriteProjectFile is WriteFileAtomicChecked for a file that people share, such
// as a scene in a repository. A new file gets the mode the system gives new
// files, and one that is there keeps its own. For a symbolic link it writes the
// file that the link names. Check may be nil.
func WriteProjectFile(name string, data []byte, check func() error) error {
	info, err := os.Lstat(name)
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if name, err = filepath.EvalSymlinks(name); err == nil {
			info, err = os.Stat(name)
		}
		if err != nil {
			return err
		}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return writeFile(name, 0o666, 0, data, check)
	case err != nil:
		return err
	}
	return writeFile(name, 0o600, info.Mode().Perm(), data, check)
}

// writeFile stages the file with the mode create, less what the system takes
// from it, and gives it the mode perm, unless that is 0, before the rename.
func writeFile(name string, create, perm fs.FileMode, data []byte, check func() error) error {
	dir := filepath.Dir(name)
	f, err := os.OpenFile(filepath.Join(dir, "."+filepath.Base(name)+".tmp."+rand.Text()[:10]), os.O_WRONLY|os.O_CREATE|os.O_EXCL, create)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if perm != 0 && perm != create {
		// The data matters more than the mode, which not every file system has.
		_ = os.Chmod(f.Name(), perm)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if check != nil {
		if err = check(); err != nil {
			return err
		}
	}
	if err = os.Rename(f.Name(), name); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
