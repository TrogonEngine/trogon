package film

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"math"

	"github.com/trogonengine/trogon/graphics/render"
)

// DeepEXR writes an uncompressed single-part deep scanline image. Pixel
// stacks are sorted, disjoint, and contain premultiplied scene-linear RGB.
// https://openexr.com/en/latest/OpenEXRFileLayout.html
func DeepEXR(w io.Writer, f *render.ReferenceFrame) error {
	return writeDeep(w, f, frameHeader{})
}

func writeDeep(w io.Writer, f *render.ReferenceFrame, shot frameHeader) error {
	if f == nil || f.Width < 1 || f.Height < 1 || f.Width > 1<<20 || f.Height > 1<<20 || uint64(f.Width)*uint64(f.Height) != uint64(len(f.Deep)) {
		return fmt.Errorf("film: invalid deep image dimensions")
	}
	var header, channels bytes.Buffer
	header.Write(le.AppendUint32(nil, 20000630))
	header.Write(le.AppendUint32(nil, 0x802))
	attr := func(name, kind string, b []byte) {
		header.WriteString(name + "\x00" + kind + "\x00")
		header.Write(le.AppendUint32(nil, uint32(len(b))))
		header.Write(b)
	}
	for _, name := range []string{"A", "B", "G", "R", "Z", "ZBack"} {
		channels.WriteString(name + "\x00")
		for _, v := range []uint32{2, 0, 1, 1} {
			channels.Write(le.AppendUint32(nil, v))
		}
	}
	channels.WriteByte(0)
	attr("channels", "chlist", channels.Bytes())
	attr("compression", "compression", []byte{0})
	attr("type", "string", []byte("deepscanline"))
	attr("version", "int", le.AppendUint32(nil, 1))
	attr("chunkCount", "int", le.AppendUint32(nil, uint32(f.Height)))
	if err := imageAttributes(f, shot, attr); err != nil {
		return err
	}
	header.WriteByte(0)

	// The table precedes the chunks. Count without staging an image-sized copy.
	offset := uint64(header.Len() + 8*f.Height)
	rows := make([]uint32, f.Height)
	for y := range f.Height {
		header.Write(le.AppendUint64(nil, offset))
		var samples uint64
		for x, stack := range f.Deep[y*f.Width : (y+1)*f.Width] {
			samples += uint64(len(stack))
			var far float32
			for _, p := range stack {
				if !(p.Z >= far && p.ZBack >= p.Z && p.ZBack <= math.MaxFloat32 && p.Alpha >= 0 && p.Alpha <= 1) {
					return fmt.Errorf("film: unordered deep stack or invalid opacity at (%d,%d)", x, y)
				}
				for _, v := range p.Color {
					if !(v >= -math.MaxFloat32 && v <= math.MaxFloat32) {
						return fmt.Errorf("film: invalid deep color at (%d,%d)", x, y)
					}
				}
				far = p.ZBack
			}
		}
		if samples > math.MaxInt32/24 {
			return fmt.Errorf("film: too many deep samples in row %d", y)
		}
		rows[y] = uint32(samples)
		offset += 28 + uint64(f.Width)*4 + samples*24
	}
	dst := bufio.NewWriterSize(w, 65536)
	if _, err := header.WriteTo(dst); err != nil {
		return err
	}
	var line []byte
	for y, count := range rows {
		data := f.Deep[y*f.Width : (y+1)*f.Width]
		line = le.AppendUint32(line[:0], uint32(y-shot.border))
		line = le.AppendUint64(line, uint64(4*f.Width))
		line = le.AppendUint64(line, 24*uint64(count))
		line = le.AppendUint64(line, 24*uint64(count))
		var cumulative uint32
		for _, stack := range data {
			cumulative += uint32(len(stack))
			line = le.AppendUint32(line, cumulative)
		}
		for ch := range 6 {
			for _, stack := range data {
				for _, p := range stack {
					v := [6]float32{p.Alpha, p.Color[2], p.Color[1], p.Color[0], p.Z, p.ZBack}
					line = le.AppendUint32(line, math.Float32bits(v[ch]))
				}
			}
		}
		if _, err := dst.Write(line); err != nil {
			return err
		}
	}
	return dst.Flush()
}
