package surfaces

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// FilterNormalMips rewrites the smaller mips of a linear RGBA8 normal and
// metallic-roughness pair before compression. Only normal RGB and packed
// roughness G change. Set xy to reconstruct positive Z from tangent XY.
// Scale is the material's normal strength (zero defaults to one).
func FilterNormalMips(normal, packed *gfx.TextureData, xy bool, scale float32) error {
	if normal == nil || packed == nil || normal == packed || normal.Width != packed.Width || normal.Height != packed.Height ||
		normal.Format != gfx.FormatRGBA8Unorm || packed.Format != gfx.FormatRGBA8Unorm || len(normal.Mips) != len(packed.Mips) ||
		len(normal.Mips) == 0 || normal.OmittedMips != 0 || packed.OmittedMips != 0 ||
		math.IsInf(float64(scale), 0) || math.IsNaN(float64(scale)) {
		return fmt.Errorf("normal filtering needs matching full-resolution linear RGBA8 maps and finite strength")
	}
	for i, mip := range normal.Mips {
		w, h := max(1, normal.Width>>i), max(1, normal.Height>>i)
		if normal.Width == 0 || normal.Height == 0 || (i > 0 && max(normal.Width, normal.Height)>>i == 0) ||
			uint64(w)*uint64(h) != uint64(len(mip)/4) || len(mip)%4 != 0 || len(mip) != len(packed.Mips[i]) {
			return fmt.Errorf("invalid normal or roughness mip %d", i)
		}
	}
	if scale == 0 {
		scale = 1
	}
	slopeFilter{normal, packed, xy, float64(scale) * float64(scale)}.run()
	return nil
}

func (s Set) foldSlopes() {
	slopeFilter{&s.Normal, &s.Packed, false, 1}.run()
}

type slopeFilter struct {
	normal, packed *gfx.TextureData
	xy             bool
	strength2      float64
}

type slopeSum struct{ x, y, z, width2, weight float64 }

func (s slopeFilter) run() {
	level := len(s.normal.Mips) - 1
	if level <= 0 {
		return
	}
	for y := range max(1, int(s.normal.Height)>>level) {
		for x := range max(1, int(s.normal.Width)>>level) {
			s.reduce(level, x, y)
		}
	}
}

// Accumulate from the original samples, including the last row and column
// of odd dimensions. Each child returns unquantized sums. The next level
// cannot count folded variance twice or lose it to renormalization.
func (s slopeFilter) reduce(level, x, y int) slopeSum {
	w, h := max(1, int(s.normal.Width)>>level), max(1, int(s.normal.Height)>>level)
	at := 4 * (y*w + x)
	n := s.normal.Mips[level][at:]
	packed := s.packed.Mips[level][at:]
	if level == 0 {
		a, b, c := float64(n[0])/127.5-1, float64(n[1])/127.5-1, float64(n[2])/127.5-1
		if s.xy {
			c = math.Sqrt(max(0, 1-a*a-b*b))
		}
		l := math.Sqrt(a*a + b*b + c*c)
		if l < .01 {
			a, b, c, l = 0, 0, 1, 1
		}
		rough := float64(packed[1]) / 255
		alpha := rough * rough
		return slopeSum{a / l, b / l, c / l, alpha * alpha, 1}
	}
	pw, ph := max(1, int(s.normal.Width)>>(level-1)), max(1, int(s.normal.Height)>>(level-1))
	var sum slopeSum
	for j := y * ph / h; j < (y+1)*ph/h; j++ {
		for i := x * pw / w; i < (x+1)*pw/w; i++ {
			p := s.reduce(level-1, i, j)
			sum.x += p.x
			sum.y += p.y
			sum.z += p.z
			sum.width2 += p.width2
			sum.weight += p.weight
		}
	}
	// A unit vector has total variance 1-|mean|². Divide between
	// the two tangent axes and add to mean squared GGX width.
	len2 := sum.x*sum.x + sum.y*sum.y + sum.z*sum.z
	variance := max(0, 1-len2/(sum.weight*sum.weight))
	packed[1] = byteOf(math.Sqrt(math.Sqrt(sum.width2/sum.weight + min(.18, .5*s.strength2*variance))))
	if len2 < 1e-12 {
		n[0], n[1], n[2] = 128, 128, 255
	} else {
		k := .5 / math.Sqrt(len2)
		n[0], n[1], n[2] = byteOf(.5+k*sum.x), byteOf(.5+k*sum.y), byteOf(.5+k*sum.z)
	}
	return sum
}
