// Package materialfile publishes validated material bytes for both the
// document editor and the browser worker.
package materialfile

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"runtime"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Publish stages beside name, then lets check revalidate the existing file.
// A false result skips an unnecessary rename. The rename commits the edit.
func Publish(ctx context.Context, dir *os.Root, name string, data []byte, check func() (bool, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := dir.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fs.ErrInvalid
	}
	tmp := ".material-" + assets.NewGUID().String()
	file, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(tmp)
	if _, err = file.Write(data); err == nil {
		err = file.Chmod(info.Mode().Perm())
	}
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	replace, err := check()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !replace {
		return nil
	}
	if err := dir.Rename(tmp, name); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	folder, err := dir.Open(".")
	if err != nil {
		return err
	}
	defer folder.Close()
	return folder.Sync()
}
