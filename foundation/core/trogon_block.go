//go:build trogonheap

package core

import (
	"reflect"
	"runtime"
)

// TrogonHeapBlock reports the backing slot without exposing mutable values.
// The array table keeps these immutable sequences live.
func (a Array) TrogonHeapBlock() (runtime.TrogonBlock, bool) {
	values := a.entry().values
	if len(values) == 0 {
		return runtime.TrogonBlock{}, false
	}
	return runtime.TrogonBlockFor(reflect.ValueOf(values).UnsafePointer())
}
