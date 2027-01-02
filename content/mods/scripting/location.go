package scripting

import (
	"errors"
	"fmt"
	"go/token"
)

// SourceError locates the first failing operation in the original .tmod
// source. Lines and byte columns start at one, just as in Go diagnostics.
type SourceError struct {
	Line, Column int
	Err          error
}

func (e *SourceError) Error() string {
	return fmt.Sprintf("line %d, column %d: %v", e.Line, e.Column, e.Err)
}
func (e *SourceError) Unwrap() error { return e.Err }

// The implicit package declaration takes one line. Always use physical
// positions, so a //line directive cannot redirect the editor elsewhere.
type sourceMap struct{ files *token.FileSet }
type location struct{ line, column int }

func (s sourceMap) at(pos token.Pos) location {
	p := s.files.PositionFor(pos, false)
	return location{max(1, p.Line-1), max(1, p.Column)}
}

func (at location) wrap(err error) error {
	if _, ok := errors.AsType[*SourceError](err); ok {
		return err
	}
	return &SourceError{Line: at.line, Column: at.column, Err: err}
}

// Only numeric positions enter compiled closures. On success the fast path
// holds neither an error nor any part of the parser's syntax tree.
func (f *frame) fail(at location, reason string) {
	if f.fault == nil {
		f.fault = &SourceError{Line: at.line, Column: at.column, Err: errors.New(reason)}
	}
}
