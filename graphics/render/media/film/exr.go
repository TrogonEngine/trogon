package film

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/trogonengine/trogon/graphics/render"
)

var le = binary.LittleEndian

// EXR writes a single-part uncompressed scanline OpenEXR image. All
// channels are linear FLOAT except ID (packet instance number + 1), the
// same number in Glass.ID and optional Samples (paths across passes and
// subframes), which are UINT.
// When Denoised is present it supplies RGB, with the original beauty in Raw.
func EXR(w io.Writer, f *render.ReferenceFrame) error {
	return writeEXR(w, f, nil, frameHeader{})
}

// EXRZIP writes lossless OpenEXR ZIP blocks of up to 16 scanlines.
// Start at byte zero. The writer seeks back to fill the block offsets.
func EXRZIP(w io.WriteSeeker, f *render.ReferenceFrame) error {
	if _, err := w.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return writeEXR(w, f, w, frameHeader{})
}

func imageAttributes(f *render.ReferenceFrame, shot frameHeader, attr func(string, string, []byte)) error {
	m := shot.border
	if m < 0 || m >= f.Width-m || m >= f.Height-m {
		return fmt.Errorf("film: invalid EXR display window")
	}
	for i, name := range []string{"dataWindow", "displayWindow"} {
		box := make([]byte, 16)
		le.PutUint32(box, uint32((i-1)*m))
		le.PutUint32(box[4:], uint32((i-1)*m))
		le.PutUint32(box[8:], uint32(f.Width-1-(i+1)*m))
		le.PutUint32(box[12:], uint32(f.Height-1-(i+1)*m))
		attr(name, "box2i", box)
	}
	attr("lineOrder", "lineOrder", []byte{0})
	one := le.AppendUint32(nil, math.Float32bits(1))
	attr("pixelAspectRatio", "float", one)
	attr("screenWindowCenter", "v2f", make([]byte, 8))
	attr("screenWindowWidth", "float", one)
	attr("chromaticities", "chromaticities", floats(.64, .33, .30, .60, .15, .06, .3127, .329))
	for _, field := range shot.fields {
		attr(field.name, field.kind, field.data)
	}
	return nil
}

func writeEXR(w io.Writer, f *render.ReferenceFrame, zip io.Seeker, shot frameHeader) error {
	if f == nil || f.Width <= 0 || f.Height <= 0 || f.Width > 1<<20 || f.Height > 1<<20 || len(f.Pixels) != f.Width*f.Height {
		return fmt.Errorf("film: invalid image")
	}
	names := []string{"R", "G", "B", "Z", "N.X", "N.Y", "N.Z", "Motion.X", "Motion.Y", "ID", "Direct.R", "Direct.G", "Direct.B", "Indirect.R", "Indirect.G", "Indirect.B", "Emission.R", "Emission.G", "Emission.B", "Albedo.R", "Albedo.G", "Albedo.B", "Roughness", "Sun", "Raster.R", "Raster.G", "Raster.B"}
	if f.Passes != nil {
		names[16], names[17], names[18] = "LampEmission.R", "LampEmission.G", "LampEmission.B"
	}
	if f.Denoised != nil {
		if len(f.Denoised) != len(f.Pixels) {
			return fmt.Errorf("film: invalid denoised image dimensions")
		}
		names = append(names, "Raw.R", "Raw.G", "Raw.B")
	}
	countIndex := -1
	if f.SampleCounts != nil {
		if len(f.SampleCounts) != len(f.Pixels) {
			return fmt.Errorf("film: invalid sample count dimensions")
		}
		countIndex = len(names)
		names = append(names, "Samples")
	}
	layers, err := extraLayers(f)
	if err != nil {
		return err
	}
	extra := len(names)
	names = append(names, layers.channels...)
	order := make([]int, len(names))
	for i := range order {
		order[i] = i
	}
	if f.Panorama {
		// Raster RGB is available only for planar comparison images.
		order = append(order[:24], order[27:]...)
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
		if names[i] == "ID" || names[i] == "Glass.ID" || i == countIndex {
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
	block, compression := 1, byte(0)
	if zip != nil {
		block, compression = 16, 3
	}
	attr("compression", "compression", []byte{compression})
	m := shot.border
	if err := imageAttributes(f, shot, attr); err != nil {
		return err
	}
	for _, kv := range layers.attributes {
		attr(kv[0], "string", []byte(kv[1]))
	}
	header.WriteByte(0)
	size := f.Width * len(order) * 4
	packLine := func(line []byte, y int) {
		for x, p := range f.Pixels[y*f.Width : (y+1)*f.Width] {
			c := p.Beauty()
			if f.Passes != nil {
				b := f.Passes[y*f.Width+x]
				p.Emission = p.Emission.Sub(b.PrimaryMesh)
				p.Indirect = p.Indirect.Sub(b.SecondaryMesh).Sub(b.Environment).Sub(b.Scattering).Sub(b.PhotonGather)
			}
			values := [30]float32{c[0], c[1], c[2], p.Depth, p.Normal[0], p.Normal[1], p.Normal[2], p.Motion[0], p.Motion[1], 0, p.Direct[0], p.Direct[1], p.Direct[2], p.Indirect[0], p.Indirect[1], p.Indirect[2], p.Emission[0], p.Emission[1], p.Emission[2], p.Albedo[0], p.Albedo[1], p.Albedo[2], p.Roughness, p.Sun, p.Raster[0], p.Raster[1], p.Raster[2]}
			if f.Denoised != nil {
				copy(values[27:], c[:])
				copy(values[:3], f.Denoised[y*f.Width+x][:])
			}
			if len(layers.channels) > 0 {
				layers.sample(f, y*f.Width+x)
			}
			for j, i := range order {
				var bits uint32
				switch i {
				case 9:
					bits = p.Object
				case countIndex:
					bits = f.SampleCounts[y*f.Width+x]
				default:
					if i >= extra {
						bits = layers.values[i-extra]
					} else {
						bits = math.Float32bits(values[i])
					}
				}
				le.PutUint32(line[(j*f.Width+x)*4:], bits)
			}
		}
	}
	blocks := (f.Height + block - 1) / block
	tableAt := int64(header.Len())
	offsets := make([]byte, blocks*8)
	offset := tableAt + int64(len(offsets))
	if zip == nil {
		for y := range blocks {
			le.PutUint64(offsets[y*8:], uint64(offset)+uint64(y)*uint64(size+8))
		}
	}
	if _, err := header.WriteTo(w); err != nil {
		return err
	}
	if err := writeBytes(w, offsets); err != nil {
		return err
	}
	raw := make([]byte, min(f.Height, block)*size)
	var prefix [8]byte
	var compressor exrZIP
	for y := 0; y < f.Height; y += block {
		count := min(block, f.Height-y)
		for j := range count {
			packLine(raw[j*size:(j+1)*size], y+j)
		}
		packed := raw[:count*size]
		if zip != nil {
			le.PutUint64(offsets[y/block*8:], uint64(offset))
			var err error
			packed, err = compressor.pack(packed)
			if err != nil {
				return err
			}
		}
		le.PutUint32(prefix[:], uint32(y-m))
		le.PutUint32(prefix[4:], uint32(len(packed)))
		if err := writeBytes(w, prefix[:]); err != nil {
			return err
		}
		if err := writeBytes(w, packed); err != nil {
			return err
		}
		offset += 8 + int64(len(packed))
	}
	if zip != nil {
		if _, err := zip.Seek(tableAt, io.SeekStart); err != nil {
			return err
		}
		if err := writeBytes(w, offsets); err != nil {
			return err
		}
		_, err := zip.Seek(offset, io.SeekStart)
		return err
	}
	return nil
}

func writeBytes(w io.Writer, p []byte) error {
	n, err := w.Write(p)
	if err == nil && n != len(p) {
		return io.ErrShortWrite
	}
	return err
}

type exrZIP struct {
	tmp []byte
	out bytes.Buffer
	z   *zlib.Writer
}

func (e *exrZIP) pack(raw []byte) ([]byte, error) {
	if e.z == nil {
		e.tmp = make([]byte, len(raw))
		e.z = zlib.NewWriter(&e.out)
	} else {
		e.out.Reset()
		e.z.Reset(&e.out)
	}
	// EXR separates even and odd bytes before differencing adjacent
	// values modulo 256. Leave the first byte unmodified.
	tmp := e.tmp[:len(raw)]
	for i := range len(raw) / 2 {
		tmp[i] = raw[2*i]
		tmp[len(raw)/2+i] = raw[2*i+1]
	}
	for i := len(tmp) - 1; i > 0; i-- {
		tmp[i] = tmp[i] - tmp[i-1] + 128
	}
	if _, err := e.z.Write(tmp); err != nil {
		return nil, err
	}
	if err := e.z.Close(); err != nil {
		return nil, err
	}
	if e.out.Len() >= len(raw) {
		return raw, nil
	}
	return e.out.Bytes(), nil
}
