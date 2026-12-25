package film

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/trogonengine/trogon/render"
)

var le = binary.LittleEndian

// EXR writes a single-part uncompressed scanline OpenEXR image. All
// channels are linear FLOAT except ID, a UINT packet instance number + 1.
func EXR(w io.Writer, f *render.ReferenceFrame) error {
	if f == nil || f.Width <= 0 || f.Height <= 0 || f.Width > 1<<20 || f.Height > 1<<20 || len(f.Pixels) != f.Width*f.Height {
		return fmt.Errorf("film: invalid image")
	}
	names := []string{"R", "G", "B", "Z", "N.X", "N.Y", "N.Z", "Motion.X", "Motion.Y", "ID", "Direct.R", "Direct.G", "Direct.B", "Indirect.R", "Indirect.G", "Indirect.B", "Emission.R", "Emission.G", "Emission.B", "Albedo.R", "Albedo.G", "Albedo.B", "Roughness", "Sun", "Raster.R", "Raster.G", "Raster.B"}
	order := make([]int, len(names))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return bytes.Compare([]byte(names[a]), []byte(names[b])) })
	var header, channels bytes.Buffer
	put := func(b *bytes.Buffer, x uint32) { b.Write(le.AppendUint32(nil, x)) }
	put(&header, 20000630)
	put(&header, 2)
	attr := func(name, typ string, data []byte) {
		header.WriteString(name + "\x00" + typ + "\x00")
		put(&header, uint32(len(data)))
		header.Write(data)
	}
	for _, i := range order {
		channels.WriteString(names[i] + "\x00")
		if names[i] == "ID" {
			put(&channels, 0)
		} else {
			put(&channels, 2)
		}
		put(&channels, 0)
		put(&channels, 1)
		put(&channels, 1)
	}
	channels.WriteByte(0)
	attr("channels", "chlist", channels.Bytes())
	attr("compression", "compression", []byte{0})
	box := make([]byte, 16)
	le.PutUint32(box[8:], uint32(f.Width-1))
	le.PutUint32(box[12:], uint32(f.Height-1))
	attr("dataWindow", "box2i", box)
	attr("displayWindow", "box2i", box)
	attr("lineOrder", "lineOrder", []byte{0})
	one := le.AppendUint32(nil, math.Float32bits(1))
	attr("pixelAspectRatio", "float", one)
	attr("screenWindowCenter", "v2f", make([]byte, 8))
	attr("screenWindowWidth", "float", one)
	header.WriteByte(0)
	size := f.Width * len(order) * 4
	first := header.Len() + 8*f.Height
	for y := range f.Height {
		header.Write(le.AppendUint64(nil, uint64(first+y*(8+size))))
	}
	if _, err := header.WriteTo(w); err != nil {
		return err
	}
	line := make([]byte, size+8)
	le.PutUint32(line[4:], uint32(size))
	for y := range f.Height {
		le.PutUint32(line, uint32(y))
		for x, p := range f.Pixels[y*f.Width : (y+1)*f.Width] {
			c := p.Beauty()
			values := [27]float32{c[0], c[1], c[2], p.Depth, p.Normal[0], p.Normal[1], p.Normal[2], p.Motion[0], p.Motion[1], 0, p.Direct[0], p.Direct[1], p.Direct[2], p.Indirect[0], p.Indirect[1], p.Indirect[2], p.Emission[0], p.Emission[1], p.Emission[2], p.Albedo[0], p.Albedo[1], p.Albedo[2], p.Roughness, p.Sun, p.Raster[0], p.Raster[1], p.Raster[2]}
			for j, i := range order {
				bits := math.Float32bits(values[i])
				if i == 9 {
					bits = p.Object
				}
				le.PutUint32(line[8+(j*f.Width+x)*4:], bits)
			}
		}
		if n, err := w.Write(line); err != nil {
			return err
		} else if n != len(line) {
			return io.ErrShortWrite
		}
	}
	return nil
}
