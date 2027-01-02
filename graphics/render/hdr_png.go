package render

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// WriteHDR10PNG writes an HDR view as a full-range BT.2100 PQ PNG.
// The image is opaque and carries ten significant bits per channel.
func (r *Renderer) WriteHDR10PNG(view int, dst io.Writer) error {
	if dst == nil {
		return fmt.Errorf("render: missing HDR PNG writer")
	}
	img, err := r.hdrImage(view)
	if err != nil {
		return err
	}
	return img.EncodePNG(dst)
}

// ReadHDR10Image copies an HDR target on the render thread. The returned
// image owns its pixels and can encode its PNG on a worker. Window views
// must be retained with KeepViews before rendering.
func (r *Renderer) ReadHDR10Image(view int) (image.Image, error) {
	img, err := r.hdrImage(view)
	if err != nil {
		return nil, err
	}
	return img, nil
}

func (r *Renderer) hdrImage(view int) (*pqImage, error) {
	if r.closed {
		return nil, gfx.ErrClosed
	}
	if view < 0 || view >= len(r.views) {
		return nil, gfx.ErrInvalidHandle
	}
	t := &r.views[view]
	if (t.outFormat != gfx.FormatRGB10A2Unorm && t.outFormat != hdrFormat) || t.surface && !t.kept || t.out == 0 {
		return nil, gfx.ErrUnsupported
	}
	img := &pqImage{bounds: image.Rect(0, 0, int(t.nativeW), int(t.nativeH)), pixels: make([]byte, int(t.nativeW)*int(t.nativeH)*t.outFormat.BytesPerPixel()), linear: t.outFormat == hdrFormat}
	if err := r.dev.ReadTextureRegion(t.out, t.nativeW, t.nativeH, img.pixels); err != nil {
		return nil, err
	}
	return img, nil
}

// Match pq.wgsl for an scRGB target. Leave packed HDR10 untouched.
func pqFromLinear(data []byte) uint32 {
	r, g, b := float64(halfValue(data)), float64(halfValue(data[2:])), float64(halfValue(data[4:]))
	encode := func(v float64) uint32 {
		if !(v > 0) {
			return 0
		}
		p := math.Pow(min(1, v*.008), .1593017578125)
		return uint32(1023*math.Pow((.8359375+18.8515625*p)/(1+18.6875*p), 78.84375) + .5)
	}
	return encode(.627404*r+.329283*g+.043313*b) | encode(.069097*r+.919540*g+.011363*b)<<10 | encode(.016391*r+.088013*g+.895596*b)<<20
}

// Adapt the packed readback directly to PNG. No second full-size image,
// inverse tone map or second round of PQ quantization is needed.
type pqImage struct {
	bounds image.Rectangle
	pixels []byte
	linear bool
}

func (p *pqImage) Bounds() image.Rectangle { return p.bounds }
func (*pqImage) Opaque() bool              { return true }
func (*pqImage) ColorModel() color.Model   { return color.RGBA64Model }
func (p *pqImage) At(x, y int) color.Color {
	if !image.Pt(x, y).In(p.bounds) {
		return color.RGBA64{}
	}
	i := y*p.bounds.Dx() + x
	var code uint32
	if p.linear {
		code = pqFromLinear(p.pixels[8*i:])
	} else {
		code = binary.LittleEndian.Uint32(p.pixels[4*i:])
	}
	expand := func(v uint32) uint16 { return uint16(((v&1023)*65535 + 511) / 1023) }
	return color.RGBA64{R: expand(code), G: expand(code >> 10), B: expand(code >> 20), A: 65535}
}

func (p *pqImage) EncodePNG(dst io.Writer) error {
	// The PNG signature and fixed-length IHDR always occupy 8+12+13 bytes.
	return png.Encode(&pqWriter{dst: dst, header: 33}, p)
}

// Insert PNG Third Edition colour metadata after IHDR, independent of
// where image/png splits its writes. Keep IDAT streaming to the caller.
type pqWriter struct {
	dst    io.Writer
	header int
}

func (w *pqWriter) Write(p []byte) (int, error) {
	n := 0
	if w.header > 0 {
		size := min(w.header, len(p))
		k, err := w.dst.Write(p[:size])
		if err != nil {
			return k, err
		}
		if k != size {
			return k, io.ErrShortWrite
		}
		n = k
		w.header -= k
		if w.header != 0 {
			return n, nil
		}
		// BT.2020 primaries, ST 2084 transfer, RGB matrix, full range.
		if err := w.chunk("cICP", []byte{9, 16, 0, 1}); err != nil {
			return n, err
		}
		if err := w.chunk("sBIT", []byte{10, 10, 10}); err != nil {
			return n, err
		}
	}
	if n == len(p) {
		return n, nil
	}
	k, err := w.dst.Write(p[n:])
	if err == nil && n+k != len(p) {
		err = io.ErrShortWrite
	}
	return n + k, err
}

func (w *pqWriter) chunk(name string, data []byte) error {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	b = append(b, name...)
	b = append(b, data...)
	b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
	n, err := w.dst.Write(b)
	if err == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return err
}
