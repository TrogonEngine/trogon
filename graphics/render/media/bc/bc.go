// Package bc decodes and encodes the block-compressed texture formats the
// renderer accepts (decision 0003, option A: BC1, BC3, BC4, BC5 and BC7).
// [Decode], [SampleGrid] and [AlphaPlane] also take the ETC2, EAC and ASTC
// formats, which foundation/core/contracts/texcodec decodes.
//
// Decode is the renderer's fallback for devices without
// [gfx.FeatureTextureCompressionBC]: it turns a level into RGBA8 at
// upload. It reads every mode of BC1, BC3, BC4, BC5 and BC7, as a texture
// may come from another tool than the bake step.
//
// Encode is a small, fast and lossy encoder (bounding-box endpoints, the
// nearest palette entry per texel). It makes test textures and is a
// stand-in until the asset bake has a quality encoder.
package bc

import (
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/texcodec"
)

// DecodedFormat is the format Decode produces for f: RGBA8, sRGB when f
// is.
func DecodedFormat(f gfx.TextureFormat) gfx.TextureFormat {
	if f.IsSRGB() {
		return gfx.FormatRGBA8UnormSRGB
	}
	return gfx.FormatRGBA8Unorm
}

// Decode decodes one level of w by h texels of format f into tightly
// packed RGBA8. BC4 gives (r, 0, 0, 255) and BC5 (r, g, 0, 255), as
// sampling the compressed texture would.
func Decode(f gfx.TextureFormat, w, h uint32, src []byte) ([]byte, error) {
	if !f.IsCompressed() {
		return nil, fmt.Errorf("bc: %s is not block-compressed", f)
	}
	if !f.IsBC() {
		return texcodec.Decode(f, int(w), int(h), src)
	}
	bw, bh := (w+3)/4, (h+3)/4
	bs := f.BlockBytes()
	if len(src) != int(bw*bh)*bs {
		return nil, fmt.Errorf("bc: %s %dx%d needs %d bytes, got %d", f, w, h, int(bw*bh)*bs, len(src))
	}
	out := make([]byte, int(w*h)*4)
	var block [16][4]byte
	for by := range bh {
		for bx := range bw {
			b := src[int(by*bw+bx)*bs:][:bs]
			if err := decodeBlock(f, b, &block); err != nil {
				return nil, fmt.Errorf("block (%d, %d): %w", bx, by, err)
			}
			for y := range uint32(4) {
				for x := range uint32(4) {
					px, py := bx*4+x, by*4+y
					if px < w && py < h {
						copy(out[(py*w+px)*4:], block[y*4+x][:])
					}
				}
			}
		}
	}
	return out, nil
}

func decodeBlock(f gfx.TextureFormat, b []byte, out *[16][4]byte) error {
	switch f {
	case gfx.FormatBC1RGBAUnorm, gfx.FormatBC1RGBAUnormSRGB:
		decodeColor(b, out, true)
	case gfx.FormatBC3RGBAUnorm, gfx.FormatBC3RGBAUnormSRGB:
		decodeColor(b[8:], out, false)
		var a [16]byte
		decodeAlpha(b, &a)
		for i := range out {
			out[i][3] = a[i]
		}
	case gfx.FormatBC4RUnorm, gfx.FormatBC5RGUnorm:
		var r, g [16]byte
		decodeAlpha(b, &r)
		if f == gfx.FormatBC5RGUnorm {
			decodeAlpha(b[8:], &g)
		}
		for i := range out {
			out[i] = [4]byte{r[i], g[i], 0, 255}
		}
	case gfx.FormatBC7RGBAUnorm, gfx.FormatBC7RGBAUnormSRGB:
		var err error
		*out, err = texcodec.DecodeBC7(b)
		return err
	default:
		return fmt.Errorf("bc: cannot decode %s", f)
	}
	return nil
}

func rgb565(c uint16) [3]int {
	r, g, b := int(c>>11&31), int(c>>5&63), int(c&31)
	return [3]int{r<<3 | r>>2, g<<2 | g>>4, b<<3 | b>>2}
}

// decodeColor decodes a BC1 colour block. In a BC3 block the colour part
// always uses four colours.
func decodeColor(b []byte, out *[16][4]byte, bc1 bool) {
	c0 := uint16(b[0]) | uint16(b[1])<<8
	c1 := uint16(b[2]) | uint16(b[3])<<8
	e0, e1 := rgb565(c0), rgb565(c1)
	var pal [4][4]byte
	for i := range 3 {
		pal[0][i], pal[1][i] = byte(e0[i]), byte(e1[i])
		if c0 > c1 || !bc1 {
			pal[2][i] = byte((2*e0[i] + e1[i]) / 3)
			pal[3][i] = byte((e0[i] + 2*e1[i]) / 3)
		} else {
			pal[2][i] = byte((e0[i] + e1[i]) / 2)
		}
	}
	pal[0][3], pal[1][3], pal[2][3] = 255, 255, 255
	if c0 > c1 || !bc1 {
		pal[3][3] = 255
	}
	idx := uint32(b[4]) | uint32(b[5])<<8 | uint32(b[6])<<16 | uint32(b[7])<<24
	for i := range out {
		out[i] = pal[idx>>(2*i)&3]
	}
}

// decodeAlpha decodes a BC4 block (also BC3's alpha and each BC5 channel).
func decodeAlpha(b []byte, out *[16]byte) {
	a0, a1 := int(b[0]), int(b[1])
	var pal [8]int
	pal[0], pal[1] = a0, a1
	if a0 > a1 {
		for i := 1; i < 7; i++ {
			pal[i+1] = ((7-i)*a0 + i*a1) / 7
		}
	} else {
		for i := 1; i < 5; i++ {
			pal[i+1] = ((5-i)*a0 + i*a1) / 5
		}
		pal[6], pal[7] = 0, 255
	}
	var bits uint64
	for i := range 6 {
		bits |= uint64(b[2+i]) << (8 * i)
	}
	for i := range out {
		out[i] = byte(pal[bits>>(3*i)&7])
	}
}

// bc7Weights4 are BC7's interpolation weights for 4-bit indices.
func bc7Weights4() [16]int {
	return [16]int{0, 4, 9, 13, 17, 21, 26, 30, 34, 38, 43, 47, 51, 55, 60, 64}
}
