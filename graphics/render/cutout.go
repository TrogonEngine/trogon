package render

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// PreserveAlphaCoverage adjusts the alpha of RGBA8 mip levels in place
// before upload, so that leaves neither thin out nor swell with distance. Use
// the same cutoff in the depth, colour and shadow passes.
// Keep level zero and RGB untouched. The last few levels can only approximate
// the fraction of texels surviving the alpha test.
func PreserveAlphaCoverage(t *gfx.TextureData, cutoff float32) error {
	if t == nil || len(t.Mips) == 0 || t.Width == 0 || t.Height == 0 || (t.Format != gfx.FormatRGBA8Unorm && t.Format != gfx.FormatRGBA8UnormSRGB) || !(cutoff > 0 && cutoff < 1) || len(t.Mips) > int(gfx.MipCount(t.Width, t.Height)) {
		return fmt.Errorf("render: expected RGBA8 cutout texture and cutoff between zero and one")
	}
	for i, m := range t.Mips {
		if uint64(len(m)) != gfx.LevelBytes(t.Format, t.Width, t.Height, uint32(i)) {
			return fmt.Errorf("render: invalid cutout level %d", i)
		}
	}
	threshold := int(math.Ceil(float64(cutoff) * 255))
	visible := 0
	for i := 3; i < len(t.Mips[0]); i += 4 {
		if int(t.Mips[0][i]) >= threshold {
			visible++
		}
	}
	if visible == 0 {
		return nil
	}
	for _, m := range t.Mips[1:] {
		var bins [256]int
		for i := 3; i < len(m); i += 4 {
			bins[m[i]]++
		}
		target := max(1, int(math.Round(float64(visible)*float64(len(m))/float64(len(t.Mips[0])))))
		// Find the largest threshold retaining enough covered texels.
		// Never turn fully transparent texels into geometry.
		edge, above := 255, 0
		for edge > 1 && bins[edge] < target {
			if bins[edge] > 0 {
				above = edge
			}
			target -= bins[edge]
			edge--
		}
		if edge < threshold {
			for i := 3; i < len(m); i += 4 {
				m[i] = byte(min(255, (int(m[i])*threshold+edge/2)/edge))
			}
			continue
		}
		// Many texels share a value: leave them out where that is nearer.
		if above > 0 && target < bins[edge]-target {
			edge = above
		}
		if edge == threshold {
			continue
		}
		// Averages above the cutoff would let the leaves swell. Move the
		// edge down to the cutoff, and keep opaque texels opaque.
		for i := 3; i < len(m); i += 4 {
			if a := int(m[i]); a < edge {
				m[i] = byte(a * threshold / edge)
			} else if a < 255 {
				m[i] = byte(threshold + (a-edge)*(255-threshold)/(255-edge))
			}
		}
	}
	return nil
}
