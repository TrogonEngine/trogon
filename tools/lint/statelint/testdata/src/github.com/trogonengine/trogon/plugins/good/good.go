// Package good keeps its state in a plugin value.
package good

import (
	"embed"
	"errors"
	"fmt"
	"io"
)

// Sentinel errors are allowed.
var (
	ErrClosed = errors.New("good: closed")
	ErrBad    = fmt.Errorf("good: bad: %w", ErrClosed)
)

// Compile-time interface checks are allowed.
var _ io.Writer = (*Plugin)(nil)

//go:embed good.go
var source string

//go:embed good.go
var files embed.FS

const limit = 4

// Plugin holds the state.
type Plugin struct{ count int }

func (p *Plugin) Write(b []byte) (int, error) {
	p.count += len(b) + len(source) + limit
	_ = files
	return len(b), nil
}
