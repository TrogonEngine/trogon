package core

import (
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
	dir := filepath.Dir(name)
	f, err := os.CreateTemp(dir, "."+filepath.Base(name)+".tmp.*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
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
