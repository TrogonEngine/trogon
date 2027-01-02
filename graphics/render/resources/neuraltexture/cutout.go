package neuraltexture

import (
	"fmt"
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func alphaThreshold(cutoff float32) int {
	v := int(cutoff * 255)
	if float32(v)/255 < cutoff {
		v++
	}
	return v
}

// CutoutMips builds a full mip pyramid without modifying the source.
// Retain supplied RGB levels, fill missing ones using alpha-weighted
// linear colours, and derive alpha coverage from level zero at each mip.
// A clear texel gets the plain average, because filtering at an edge reads it.
func CutoutMips(t *gfx.TextureData, cutoff float32) (*gfx.TextureData, error) {
	if t == nil || !(cutoff > 0 && cutoff < 1) || t.Format != gfx.FormatRGBA8Unorm && t.Format != gfx.FormatRGBA8UnormSRGB {
		return nil, fmt.Errorf("neuraltexture: expected RGBA8 and a cutoff between zero and one")
	}
	if _, err := size(t.Width, t.Height, uint32(len(t.Mips))); err != nil {
		return nil, err
	}
	for i, b := range t.Mips {
		if uint64(len(b)) != gfx.LevelBytes(t.Format, t.Width, t.Height, uint32(i)) {
			return nil, fmt.Errorf("neuraltexture: invalid cutout mip %d", i)
		}
	}
	result := *t
	result.Mips = [][]byte{slices.Clone(t.Mips[0])}
	threshold := alphaThreshold(cutoff)
	base := t.Mips[0]
	var visible int
	for i := 3; i < len(base); i += 4 {
		if int(base[i]) >= threshold {
			visible++
		}
	}
	var linear [256]float64
	for i := range linear {
		v := float64(i) / 255
		if t.Format.IsSRGB() {
			if v <= .04045 {
				v /= 12.92
			} else {
				v = math.Pow((v+.055)/1.055, 2.4)
			}
		}
		linear[i] = v
	}
	// Retain unadjusted alpha for the next average. Coverage adjustments
	// must not accumulate over the pyramid.
	prev := base
	pw, ph := int(t.Width), int(t.Height)
	for l := 1; pw > 1 || ph > 1; l++ {
		w, h := max(1, pw/2), max(1, ph/2)
		raw := make([]byte, w*h*4)
		if l < len(t.Mips) {
			copy(raw, t.Mips[l])
		}
		for j := range w * h {
			x, y := j%w, j/w
			var color, clear [3]float64
			sum, count := 0, 0
			for v := y * ph / h; v < (y+1)*ph/h; v++ {
				for u := x * pw / w; u < (x+1)*pw/w; u++ {
					p := prev[(v*pw+u)*4:]
					count++
					sum += int(p[3])
					if l >= len(t.Mips) {
						for c := range 3 {
							color[c] += float64(p[3]) * linear[p[c]]
							clear[c] += linear[p[c]]
						}
					}
				}
			}
			raw[4*j+3] = byte((sum + count/2) / count)
			if l >= len(t.Mips) {
				weight := sum
				if sum == 0 {
					color, weight = clear, count
				}
				for c, v := range color {
					v /= float64(weight)
					if t.Format.IsSRGB() {
						if v <= .0031308 {
							v *= 12.92
						} else {
							v = 1.055*math.Pow(v, 1/2.4) - .055
						}
					}
					raw[4*j+c] = byte(min(255, v*255+.5))
				}
			}
		}
		mip := slices.Clone(raw)
		target := int(math.Round(float64(visible) * float64(len(mip)) / float64(len(base))))
		matchCoverage(mip, threshold, target)
		result.Mips = append(result.Mips, mip)
		prev, pw, ph = raw, w, h
	}
	return &result, nil
}

// Rank positive alphas by coverage. Spread ties deterministically over
// the image instead of filling an entire scanline first.
func matchCoverage(pixels []byte, threshold, target int) {
	var hist [256]int
	for j := 3; j < len(pixels); j += 4 {
		hist[pixels[j]]++
	}
	edge := 255
	for edge > 1 && target > hist[edge] {
		target -= hist[edge]
		edge--
	}
	target = min(target, hist[edge])
	acc := hist[edge] / 2
	for i := 3; i < len(pixels); i += 4 {
		a := int(pixels[i])
		if a == 0 {
			continue
		}
		keep := a > edge
		if a == edge {
			acc += target
			keep = acc >= hist[edge]
			if keep {
				acc -= hist[edge]
			}
		}
		if keep {
			pixels[i] = byte(max(threshold, a))
		} else {
			pixels[i] = byte(min(threshold-1, a))
		}
	}
}

// CompressCutout increases the loss for opacity errors crossing the
// material cutoff. Preserve hard cases with literal records when rounding
// would change the silhouette or move an interpolated edge.
func CompressCutout(t *gfx.TextureData, cutoff float32) ([]byte, error) {
	src, err := CutoutMips(t, cutoff)
	if err != nil {
		return nil, err
	}
	threshold := alphaThreshold(cutoff)
	packed, err := compress(src, func(residual, target *patch, stats *[8]byte) {
		scale := float32(stats[7])
		if scale == 0 {
			return
		}
		for j := 3; j < inputs; j += 4 {
			a := float32(stats[3]) + scale*target[j] - float32(threshold) + .5
			b := a + scale*residual[j]
			weight := float32(1)
			if a*b <= 0 {
				weight = 3
			} else if a*a < 256 {
				weight = 2
			}
			residual[j] = min(2, max(-2, residual[j]*weight))
		}
	})
	if err != nil {
		return nil, err
	}
	d, err := Open(packed)
	if err != nil {
		return nil, err
	}
	modes := make([]byte, (len(packed)-jointHeader)/blockBytes)
	used := jointHeader + len(modes)*4
	d.visitBlocks(src, func(i int, record, raw []byte) {
		mode := latentBlock
		if record[4]|record[5]|record[6]|record[7] == 0 {
			mode = meanBlock
		}
		for j := 3; j < inputs; j += 4 {
			if d.value(record, j) != raw[j] {
				mode = literalBlock
				break
			}
		}
		modes[i] = byte(mode)
		used += recordBytes[mode]
	})
	return d.packRecords(src, modes, used), nil
}
