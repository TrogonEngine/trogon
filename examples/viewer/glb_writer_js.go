package main

import (
	"encoding/binary"
	"errors"
	"io"
	"syscall/js"
)

// The GLB header announces the exact output length. Copy the encoder's
// chunks straight to the array returned to JavaScript. Buffering the whole
// file again in Go would permanently raise the Wasm memory high-water mark.
type glbWriter struct {
	header       [12]byte
	offset, size int
	data         js.Value
}

func (w *glbWriter) Write(p []byte) (int, error) {
	n := len(p)
	if w.offset < len(w.header) {
		k := copy(w.header[w.offset:], p)
		w.offset += k
		if w.offset < len(w.header) {
			return n, nil
		}
		w.size = int(binary.LittleEndian.Uint32(w.header[8:]))
		if string(w.header[:4]) != "glTF" || w.size < len(w.header) {
			return 0, errors.New("viewer: invalid GLB header")
		}
		w.data = js.Global().Get("Uint8Array").New(w.size)
		js.CopyBytesToJS(w.data, w.header[:])
		p = p[k:]
	}
	if len(p) > w.size-w.offset {
		return n - len(p), io.ErrShortWrite
	}
	if len(p) > 0 {
		js.CopyBytesToJS(w.data.Call("subarray", w.offset), p)
		w.offset += len(p)
	}
	return n, nil
}

func (w *glbWriter) result() (js.Value, error) {
	if w.offset != w.size || !w.data.Truthy() {
		return js.Undefined(), io.ErrUnexpectedEOF
	}
	return w.data, nil
}
