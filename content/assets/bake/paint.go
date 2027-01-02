package bake

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"io"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Paint programs' own files, read without the programs. Each is the picture
// its program shows, with all visible layers.

func corruptf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", assets.ErrCorrupt, fmt.Sprintf(format, args...))
}

// paintFormat returns the decoder of a paint program's file, or nil.
func paintFormat(data []byte) func([]byte, assets.Limits) (*image.NRGBA, error) {
	switch {
	case bytes.HasPrefix(data, []byte("8BPS")):
		return decodePSD
	case len(data) >= 6 && binary.LittleEndian.Uint16(data[4:]) == aseMagic:
		return decodeAseprite
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		return decodeMerged
	}
	return nil
}

// checkSize accepts what DecodeImage does: up to twice the baked limit.
func checkSize(format string, w, h int, lim assets.Limits) error {
	if w <= 0 || h <= 0 || w > 2*int(lim.MaxTextureSize) || h > 2*int(lim.MaxTextureSize) {
		return fmt.Errorf("%w: %s image of %dx%d", assets.ErrLimit, format, w, h)
	}
	return nil
}

// decodeMerged reads the picture that Krita and OpenRaster files hold beside
// their layers.
func decodeMerged(data []byte, lim assets.Limits) (*image.NRGBA, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, corruptf("%v", err)
	}
	for _, f := range z.File {
		if f.Name != "mergedimage.png" {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, corruptf("mergedimage.png: %v", err)
		}
		defer r.Close()
		png, err := io.ReadAll(io.LimitReader(r, lim.MaxFileBytes+1))
		if err != nil {
			return nil, corruptf("mergedimage.png: %v", err)
		}
		if int64(len(png)) > lim.MaxFileBytes {
			return nil, fmt.Errorf("%w: mergedimage.png is over %d bytes", assets.ErrLimit, lim.MaxFileBytes)
		}
		if !bytes.HasPrefix(png, []byte("\x89PNG")) {
			return nil, corruptf("mergedimage.png is not a PNG image")
		}
		return decodeStandard(png, lim)
	}
	return nil, fmt.Errorf("%w: a .zip without mergedimage.png is not a Krita or OpenRaster image", assets.ErrUnsupported)
}

// reader reads numbers of one byte order until the first error.
type reader struct {
	b     []byte
	order binary.ByteOrder
	short bool
}

func (r *reader) take(n int) []byte {
	if n < 0 || n > len(r.b) {
		r.short, r.b = true, nil
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) u8() int {
	if b := r.take(1); b != nil {
		return int(b[0])
	}
	return 0
}

func (r *reader) u16() int {
	if b := r.take(2); b != nil {
		return int(r.order.Uint16(b))
	}
	return 0
}

func (r *reader) u32() int {
	if b := r.take(4); b != nil {
		return int(r.order.Uint32(b))
	}
	return 0
}

// decodePSD reads the merged picture of a Photoshop file (.psd, .psb) in RGB
// or grey with 8 or 16 bits a channel.
func decodePSD(data []byte, lim assets.Limits) (*image.NRGBA, error) {
	r := &reader{b: data, order: binary.BigEndian}
	r.take(4)
	version := r.u16()
	r.take(6)
	channels, h, w, depth, mode := r.u16(), r.u32(), r.u32(), r.u16(), r.u16()
	if r.short || version != 1 && version != 2 || channels < 1 || channels > 56 {
		return nil, corruptf("not a Photoshop header")
	}
	if err := checkSize("Photoshop", w, h, lim); err != nil {
		return nil, err
	}
	colors := map[int]int{1: 1, 3: 3}[mode]
	if colors == 0 || channels < colors || depth != 8 && depth != 16 {
		return nil, fmt.Errorf("%w: Photoshop colour mode %d with %d bits; save it as RGB with 8 or 16", assets.ErrUnsupported, mode, depth)
	}
	r.take(r.u32()) // colour mode data
	resources := &reader{b: r.take(r.u32()), order: binary.BigEndian}
	for len(resources.b) >= 12 {
		resources.take(4)
		id := resources.u16()
		name := resources.u8()
		resources.take(name + (name+1)%2)
		n := resources.u32()
		v := resources.take(n + n%2)
		if id == 1057 && len(v) >= 5 && v[4] == 0 { // version info: no merged data
			return nil, fmt.Errorf("%w: the Photoshop file has no merged picture; save it with Maximize Compatibility", assets.ErrUnsupported)
		}
	}
	size := r.u32()
	if version == 2 {
		size = size<<32 | r.u32()
	}
	layers := &reader{b: r.take(size), order: binary.BigEndian}
	// A negative layer count says that the first extra channel is the
	// picture's transparency, over white. Otherwise it is a channel that
	// someone added, which games use as alpha too.
	matte := false
	size = layers.u32()
	if version == 2 {
		size |= layers.u32()
	}
	if size != 0 {
		matte = int16(layers.u16()) < 0
	} else {
		// Files with 16 bits keep their layers in a tagged block instead.
		layers.take(layers.u32()) // the global mask
		matte = psdMatte(layers, version)
	}
	used := min(channels, colors+1)
	row := w * depth / 8
	plane := make([]byte, row)
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	var rows func(c, y int) []byte
	switch compression := r.u16(); {
	case r.short:
		return nil, corruptf("the Photoshop file ends early")
	case compression == 0:
		all := r.take(row * h * channels)
		rows = func(c, y int) []byte {
			if all == nil {
				return nil
			}
			return all[(c*h+y)*row:][:row]
		}
	case compression == 1:
		lengths := make([]int, h*channels)
		for i := range lengths {
			if version == 2 {
				lengths[i] = r.u32()
			} else {
				lengths[i] = r.u16()
			}
		}
		rows = func(c, y int) []byte { // called in order
			if !unpackBits(plane, r.take(lengths[c*h+y])) {
				return nil
			}
			return plane
		}
	default:
		return nil, fmt.Errorf("%w: Photoshop compression %d", assets.ErrUnsupported, compression)
	}
	for c := range used {
		for y := range h {
			line := rows(c, y)
			if line == nil {
				return nil, corruptf("the Photoshop file ends early")
			}
			for x := range w {
				v, p := line[x*depth/8], img.Pix[y*img.Stride+4*x:]
				switch {
				case c == colors:
					p[3] = v
				case colors == 1:
					p[0], p[1], p[2], p[3] = v, v, v, 255
				default:
					p[c], p[3] = v, 255
				}
			}
		}
	}
	if matte && used > colors {
		for i := 0; i < len(img.Pix); i += 4 {
			a := int(img.Pix[i+3])
			if a == 0 || a == 255 {
				continue
			}
			for k := range 3 {
				over := int(img.Pix[i+k]) - (255 - a)
				img.Pix[i+k] = uint8(min(max((over*255+a/2)/a, 0), 255))
			}
		}
	}
	return img, nil
}

// psdMatte looks for merged transparency in the tagged blocks after the
// layers of a Photoshop file.
func psdMatte(r *reader, version int) bool {
	for len(r.b) >= 12 {
		if sig := string(r.take(4)); sig != "8BIM" && sig != "8B64" {
			return false
		}
		key := string(r.take(4))
		n := r.u32()
		if version == 2 {
			switch key { // the blocks with a long length in a .psb
			case "LMsk", "Lr16", "Lr32", "Layr", "Mt16", "Mt32", "Mtrn", "Alph", "FMsk", "lnk2", "FEid", "FXid", "PxSD":
				n = n<<32 | r.u32()
			}
		}
		block := &reader{b: r.take(n), order: r.order}
		switch {
		case key == "Mt16" || key == "Mtrn":
			return true
		case key == "Lr16" && int16(block.u16()) < 0:
			return true
		}
		r.take(-n & 3)
	}
	return false
}

// unpackBits fills dst from PackBits data, and reports whether it did.
func unpackBits(dst, src []byte) bool {
	for len(dst) > 0 && len(src) > 0 {
		n := int(int8(src[0]))
		src = src[1:]
		switch {
		case n >= 0:
			n++
			if n > len(src) || n > len(dst) {
				return false
			}
			copy(dst, src[:n])
			dst, src = dst[n:], src[n:]
		case n > -128:
			n = 1 - n
			if len(src) == 0 || n > len(dst) {
				return false
			}
			for i := range n {
				dst[i] = src[0]
			}
			dst, src = dst[n:], src[1:]
		}
	}
	return len(dst) == 0
}
