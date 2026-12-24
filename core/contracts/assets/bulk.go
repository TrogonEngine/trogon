package assets

import (
	"encoding/binary"
	"unsafe"
)

// The bake format stores numeric blocks in little-endian order.
func nativeBlocks() bool { return binary.NativeEndian.Uint16([]byte{1, 0}) == 1 }

// blockBytes is a temporary view for copying between owned numeric storage
// and a bake buffer. Never cast input bytes to typed pointers: chunks and
// their fields may be unaligned. Only pointer-free, packed types belong here.
func blockBytes[T float32 | uint32 | [3]int16 | LineOrigin](s []T) []byte {
	var v T
	return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(s))), len(s)*int(unsafe.Sizeof(v)))
}

// Reject layout changes that would expose padding or change the wire order.
var (
	_ [8]byte = [unsafe.Sizeof(LineOrigin{})]byte{}
	_ [4]byte = [unsafe.Offsetof(LineOrigin{}.Line)]byte{}
	_ [6]byte = [unsafe.Sizeof([3]int16{})]byte{}
)
