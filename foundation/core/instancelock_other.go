//go:build !(linux || darwin || freebsd || netbsd || openbsd || dragonfly || windows)

package core

import (
	"errors"
	"os"
)

// lockFile reports that this platform has no file locking.
func lockFile(string) (*os.File, error) { return nil, errors.ErrUnsupported }
