//go:build !linux

package child

import (
	"context"
	"errors"
	"fmt"
	"runtime"
)

// The limits need Linux's process groups, prlimit(2) and /proc.
func run(context.Context, Command, Limits) (Result, error) {
	return Result{}, fmt.Errorf("child: limited child processes on %s: %w", runtime.GOOS, errors.ErrUnsupported)
}
