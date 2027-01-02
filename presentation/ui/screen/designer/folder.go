package designer

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
)

// ErrChanged is what [Editor.WriteFile] returns if a file does not hold what
// the editor has read of it.
var ErrChanged = errors.New("the file has changed on the disk")

// Folder returns an [Editor.WriteFile] for a folder of the disk. It writes
// beside a file and renames, so that a crash leaves the old text or the new one,
// and does not leave the folder.
func Folder(dir string) func(name, old, text string) error {
	return func(name, old, text string) error {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer func() { _ = root.Close() }()
		name = filepath.FromSlash(name)
		if old == "" {
			return create(root, name, text)
		}
		info, err := root.Lstat(name)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("%s: %w", name, ErrChanged)
			}
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is a link, and not a file of this folder", name)
		}
		now, err := root.ReadFile(name)
		switch {
		case err != nil:
			return err
		case string(now) != old:
			return fmt.Errorf("%s: %w", name, ErrChanged)
		case text == old:
			return nil
		case text == "":
			return root.Remove(name)
		}
		beside := filepath.Join(filepath.Dir(name), fmt.Sprintf(".%s.%x.tmp", filepath.Base(name), rand.Uint64())) //nolint:gosec // it only has to be another name
		if err := create(root, beside, text); err != nil {
			return err
		}
		if err := errors.Join(root.Chmod(beside, info.Mode().Perm()), root.Rename(beside, name)); err != nil {
			return errors.Join(err, root.Remove(beside))
		}
		return nil
	}
}

// create writes a file that is not there yet.
func create(root *os.Root, name, text string) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("there is already a file %s", name)
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
}
