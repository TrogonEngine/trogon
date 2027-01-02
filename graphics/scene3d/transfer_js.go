//go:build !scene3d_webgpu

package scene3d

import (
	"encoding/binary"
	"syscall/js"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// WebGL copies client data before returning. All synchronous uploads can
// share a single JS ArrayBuffer, including repeated frames and scene swaps.
// Separate views avoid allocating a new typed array for each draw.
type glTransfer struct {
	bytes, floats, halves js.Value
	scratch               []byte
}

func newTransfer() glTransfer {
	b := js.Global().Get("ArrayBuffer").New(uploadBytes)
	return glTransfer{
		bytes:   js.Global().Get("Uint8Array").New(b),
		floats:  js.Global().Get("Float32Array").New(b),
		halves:  js.Global().Get("Uint16Array").New(b),
		scratch: make([]byte, uploadBytes),
	}
}

// Submit one window of the currently bound buffer. Allocate once for a
// multi-window upload. A zero usage updates an existing buffer in place.
func (r *glViewer) bufferWindow(target, usage, size, offset int, data []byte) {
	js.CopyBytesToJS(r.transfer.bytes, data)
	if usage != 0 && offset == 0 {
		if len(data) == size {
			r.Call("bufferData", target, r.transfer.bytes, usage, 0, size)
			return
		}
		r.Call("bufferData", target, size, usage)
	}
	r.Call("bufferSubData", target, offset, r.transfer.bytes, 0, len(data))
}

func uploadStatic[T float32 | uint32 | gfx.Influence](r *glViewer, target int, data []T) error {
	var value T
	size := binary.Size(value)
	step := uploadBytes / size
	for i := 0; i < len(data); i += step {
		buf, err := binary.Append(r.transfer.scratch[:0], binary.LittleEndian, data[i:min(i+step, len(data))])
		if err != nil {
			return err
		}
		r.bufferWindow(target, staticDraw, len(data)*size, i*size, buf)
	}
	return nil
}

// Upload RGBA8 images and RGBA16F cubemap faces a few rows at a time.
func (r *glViewer) imageRows(target, level, format, w, h, kind int, pixels []byte) {
	rowBytes, bytes := w*4, r.transfer.bytes
	view := bytes
	if kind == 0x140b { // HALF_FLOAT
		rowBytes, view = w*8, r.transfer.halves
	}
	rows := uploadBytes / rowBytes
	if rows == 0 {
		// Even unusually wide textures only need one row of staging.
		rows = 1
		bytes = js.Global().Get("Uint8Array").New(rowBytes)
		view = bytes
		if kind == 0x140b {
			view = js.Global().Get("Uint16Array").New(bytes.Get("buffer"))
		}
	}
	if h <= rows {
		js.CopyBytesToJS(bytes, pixels)
		r.Call("texImage2D", target, level, format, w, h, 0, rgba, kind, view)
		return
	}
	r.Call("texImage2D", target, level, format, w, h, 0, rgba, kind, js.Null())
	for y := 0; y < h; y += rows {
		n := min(h-y, rows)
		js.CopyBytesToJS(bytes, pixels[y*rowBytes:(y+n)*rowBytes])
		r.Call("texSubImage2D", target, level, 0, y, w, n, rgba, kind, view)
	}
}
