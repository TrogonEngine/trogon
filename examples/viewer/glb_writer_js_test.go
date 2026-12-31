package main

import (
	"bytes"
	"encoding/binary"
	"syscall/js"
	"testing"
)

func TestGLBWriter(t *testing.T) {
	want := []byte("glTF\x02\x00\x00\x00\x00\x00\x00\x00some data")
	binary.LittleEndian.PutUint32(want[8:], uint32(len(want)))
	for cut := 0; cut <= len(want); cut++ {
		var w glbWriter
		for _, p := range [][]byte{want[:cut], want[cut:]} {
			if n, err := w.Write(p); err != nil || n != len(p) {
				t.Fatalf("split %d: %d, %v", cut, n, err)
			}
		}
		data, err := w.result()
		if err != nil {
			t.Fatal(err)
		}
		got := make([]byte, data.Length())
		js.CopyBytesToGo(got, data)
		if !bytes.Equal(got, want) {
			t.Fatal("changed output", cut)
		}
		if _, err := w.Write([]byte{1}); err == nil {
			t.Fatal("accepted excess data")
		}
	}
	var truncated glbWriter
	if _, err := truncated.Write(want[:14]); err != nil {
		t.Fatal(err)
	}
	if _, err := truncated.result(); err == nil {
		t.Fatal("accepted truncated GLB")
	}
}
