package world

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestExpandSize(t *testing.T) {
	// Cover each change in varint width with and without space for
	// expansion. A preceding component and the payload must survive.
	ct := &ComponentType{byteLimit: MaxArrayComponentBytes}
	for _, size := range []int{128, 16383, 16384, 1<<21 - 1, 1 << 21} {
		payload := make([]byte, size)
		for i := range payload {
			payload[i] = byte(i)
		}
		prefix := []byte{1, 2, 3}
		want := binary.AppendUvarint(bytes.Clone(prefix), uint64(size))
		want = append(want, payload...)
		for _, capacity := range []int{len(prefix) + 1 + size, len(want)} {
			dst := make([]byte, len(prefix)+1, capacity)
			copy(dst, prefix)
			dst = append(dst, payload...)
			got := expandSize(dst, len(prefix), size, ct)
			if !bytes.Equal(got, want) {
				t.Fatalf("wrong encoding for %d bytes with capacity %d", size, capacity)
			}
		}
	}
}
