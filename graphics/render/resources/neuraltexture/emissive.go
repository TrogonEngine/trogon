package neuraltexture

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
)

// CompressEmissive fits a TNTC model to nonnegative scene-linear RGBA16F
// radiance. A single power-of-two range spans all mips. The square-root
// transform preserves more precision in the dim parts of bright signs.
func CompressEmissive(t *gfx.TextureData) ([]byte, error) {
	if t == nil || t.Format != gfx.FormatRGBA16Float {
		return nil, fmt.Errorf("neuraltexture: emission requires RGBA16F")
	}
	if _, err := size(t.Width, t.Height, uint32(len(t.Mips))); err != nil {
		return nil, err
	}
	peak := uint16(0)
	for i, m := range t.Mips {
		if uint64(len(m)) != gfx.LevelBytes(t.Format, t.Width, t.Height, uint32(i)) {
			return nil, fmt.Errorf("neuraltexture: invalid emission mip %d", i)
		}
		for j := 0; j < len(m); j += 2 {
			h := binary.LittleEndian.Uint16(m[j:])
			if h == 0x8000 {
				continue
			}
			if h >= 0x7c00 || j%8 == 6 && h > 0x3c00 {
				return nil, fmt.Errorf("neuraltexture: invalid radiance or alpha in mip %d", i)
			}
			if j%8 != 6 {
				peak = max(peak, h)
			}
		}
	}
	stops := byte(1)
	for float32(uint32(1)<<stops) < positiveHalf(peak) {
		stops++
	}
	mapped := *t
	mapped.Format = gfx.FormatRGBA8Unorm
	mapped.Mips = make([][]byte, len(t.Mips))
	for i, m := range t.Mips {
		dst := make([]byte, len(m)/2)
		for j := range dst {
			v := positiveHalf(binary.LittleEndian.Uint16(m[2*j:]) & 0x7fff)
			if j%4 != 3 {
				v = float32(math.Sqrt(float64(v) / float64(uint32(1)<<stops)))
			}
			dst[j] = byte(255*v + .5)
		}
		mapped.Mips[i] = dst
	}
	data, err := Compress(&mapped)
	if err != nil {
		return nil, err
	}
	data[19] = stops
	return data, nil
}

func positiveHalf(h uint16) float32 {
	exp := int(h >> 10)
	if exp == 0 {
		return float32(h) * (1.0 / 16777216)
	}
	return math.Float32frombits(uint32(exp+112)<<23 | uint32(h&1023)<<13)
}

// EmissiveRange is zero for ordinary RGBA8 textures. For HDR, multiply
// squared normalized RGB codes by the returned radiance scale.
func (d *Decoder) EmissiveRange() float32 {
	if d.Format() != gfx.FormatRGBA16Float {
		return 0
	}
	return float32(uint32(1) << d.encoded[19])
}

func (d *Decoder) emissivePixels(codes []byte) []byte {
	out := make([]byte, len(codes)*2)
	scale := d.EmissiveRange()
	for i, b := range codes {
		value := float32(b) / 255
		if i%4 != 3 {
			value = min(65504, value*value*scale)
		}
		ibl.PutF16(out[i*2:], value)
	}
	return out
}
