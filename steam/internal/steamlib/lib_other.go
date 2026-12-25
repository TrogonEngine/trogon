//go:build !(((linux && !android) || windows) && amd64)

package steamlib

import "errors"

// Lib cannot be opened on this system.
type Lib struct{}

// Value is the result of a call.
type Value struct{}

// Open fails.
func Open(string) (*Lib, error) {
	return nil, errors.New("there is no Steam library for this system")
}

// The rest is never called, as Open gives no Lib.

func (*Lib) Close() error                                    { return nil }
func (*Lib) Bind(string) error                               { return nil }
func (*Lib) Call(string, ...any) Value                       { return Value{} }
func (*Lib) NextCallback(int32, func(int32, []byte)) bool    { return false }
func (*Lib) Receive(int, func(from uint64, data []byte)) int { return 0 }

func (Value) Bool() bool     { return false }
func (Value) Int() int       { return 0 }
func (Value) Uint32() uint32 { return 0 }
func (Value) Uint64() uint64 { return 0 }
func (Value) Text() string   { return "" }
func (Value) Bytes() []byte  { return nil }
