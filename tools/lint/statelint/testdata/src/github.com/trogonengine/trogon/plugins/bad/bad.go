// Package bad keeps state in package variables.
package bad

import (
	"errors"
	"sync"
)

var count int // want `statelint: package-level variable count`

var (
	table = []int{1, 2, 3} // want `statelint: package-level variable table`
	mu    sync.Mutex       // want `statelint: package-level variable mu`
)

// ErrReassigned looks like a sentinel but is assigned below.
var ErrReassigned = errors.New("bad: x") // want `statelint: package-level variable ErrReassigned`

//go:embed bad.go
var raw []byte // want `statelint: package-level variable raw`

var lookup = [...]float32{0.5, 1} // want `statelint: package-level variable lookup`

func Bump() {
	count++
	ErrReassigned = nil
	_ = table
	_ = &mu
	_ = raw
	_ = lookup
}
