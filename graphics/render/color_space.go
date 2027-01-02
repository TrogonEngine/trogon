package render

import (
	"encoding/binary"
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/media/bc"
)

// RGBSpace identifies D65 RGB primaries, independent of the transfer function.
type RGBSpace uint8

const (
	Rec709 RGBSpace = iota
	Rec2020
	DisplayP3 // import and conversion only
)

// Convert xy chromaticities to XYZ columns scaled to reproduce D65 white.
func rgbToXYZ(red, green, blue mgl32.Vec2) mgl32.Mat3 {
	xyz := func(xy mgl32.Vec2) mgl32.Vec3 { return mgl32.Vec3{xy[0], xy[1], 1 - xy[0] - xy[1]} }
	r, g, b := xyz(red), xyz(green), xyz(blue)
	white := xyz(mgl32.Vec2{.3127, .329}).Mul(1 / .329)
	scale := mgl32.Mat3FromCols(r, g, b).Inv().Mul3x1(white)
	return mgl32.Mat3FromCols(r.Mul(scale[0]), g.Mul(scale[1]), b.Mul(scale[2]))
}

var rgbPrimaries = [...]mgl32.Mat3{
	Rec709:    rgbToXYZ(mgl32.Vec2{.64, .33}, mgl32.Vec2{.3, .6}, mgl32.Vec2{.15, .06}),
	Rec2020:   rgbToXYZ(mgl32.Vec2{.708, .292}, mgl32.Vec2{.17, .797}, mgl32.Vec2{.131, .046}),
	DisplayP3: rgbToXYZ(mgl32.Vec2{.68, .32}, mgl32.Vec2{.265, .69}, mgl32.Vec2{.15, .06}),
}

func colorTransform(from, to RGBSpace) (mgl32.Mat3, error) {
	if int(from) >= len(rgbPrimaries) || int(to) >= len(rgbPrimaries) {
		return mgl32.Mat3{}, fmt.Errorf("render: unknown RGB space %d to %d", from, to)
	}
	if from == to {
		return mgl32.Ident3(), nil
	}
	return rgbPrimaries[to].Inv().Mul3(rgbPrimaries[from]), nil
}

// ConvertLinearRGB converts linear lights and material values without
// clipping negative or brighter-than-white channels.
func ConvertLinearRGB(rgb mgl32.Vec3, from, to RGBSpace) (mgl32.Vec3, error) {
	m, err := colorTransform(from, to)
	if err != nil {
		return mgl32.Vec3{}, err
	}
	return m.Mul3x1(rgb), nil
}

// UploadColorTexture converts colour mips to the configured working space.
// Alpha and mip order are preserved. Upload data maps such as normals,
// roughness and masks with UploadTexture, without a colour transform.
func (r *Renderer) UploadColorTexture(t *gfx.TextureData, from RGBSpace) (gfx.TextureID, error) {
	if t == nil {
		return 0, fmt.Errorf("render: missing colour texture")
	}
	to := r.cfg.WorkingSpace
	m, err := colorTransform(from, to)
	if err != nil {
		return 0, err
	}
	if from == to {
		return r.UploadTexture(t)
	}
	if t.Width == 0 || t.Height == 0 || len(t.Mips) > int(gfx.MipCount(t.Width, t.Height)) {
		return 0, fmt.Errorf("render: invalid colour texture dimensions")
	}
	out := *t
	out.Format = gfx.FormatRGBA16Float
	out.Mips = make([][]byte, len(t.Mips))
	for i, src := range t.Mips {
		w, h := gfx.MipSize(t.Width, t.Height, uint32(i))
		f := t.Format
		if f == gfx.FormatUndefined || f >= gfx.NumTextureFormats || uint64(len(src)) != gfx.LevelBytes(f, w, h, 0) {
			return 0, fmt.Errorf("render: invalid colour mip %d", i)
		}
		if f.IsCompressed() {
			src, err = bc.Decode(f, w, h, src)
			if err != nil {
				return 0, err
			}
			f = bc.DecodedFormat(f)
		}
		if f != gfx.FormatRGBA8Unorm && f != gfx.FormatRGBA8UnormSRGB && f != gfx.FormatRGBA16Float {
			return 0, fmt.Errorf("render: colour texture %s: %w", f, gfx.ErrUnsupported)
		}
		n := len(src) / f.BytesPerPixel()
		dst := make([]byte, n*8)
		for j := range n {
			var c mgl32.Vec4
			for channel := range 4 {
				k := 4*j + channel
				switch {
				case f == gfx.FormatRGBA16Float:
					c[channel] = halfValue(src[2*k:])
					if !(c[channel] >= -65504 && c[channel] <= 65504) {
						return 0, fmt.Errorf("render: nonfinite colour in mip %d", i)
					}
				case f.IsSRGB() && channel != 3:
					c[channel] = linear16(uint32(src[k]) * 257)
				default:
					c[channel] = float32(src[k]) / 255
				}
			}
			rgb := m.Mul3x1(c.Vec3())
			for k, value := range rgb.Vec4(c[3]) {
				binary.LittleEndian.PutUint16(dst[8*j+2*k:], halfBits(value))
			}
		}
		out.Mips[i] = dst
	}
	return r.UploadTexture(&out)
}
