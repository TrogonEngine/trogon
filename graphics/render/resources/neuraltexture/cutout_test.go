package neuraltexture

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Filtering at the edge of a leaf reads the clear texels beside it, so the
// generated mips keep the colour that the source has there.
func TestCutoutMipsKeepClearColour(t *testing.T) {
	const side = 32
	leaf := [3]byte{46, 160, 72}
	for _, format := range []gfx.TextureFormat{gfx.FormatRGBA8Unorm, gfx.FormatRGBA8UnormSRGB} {
		level := make([]byte, 0, side*side*4)
		for i := range side * side {
			alpha := byte(0)
			if i%side < 9 {
				alpha = 255
			}
			level = append(level, leaf[0], leaf[1], leaf[2], alpha)
		}
		got, err := CutoutMips(&gfx.TextureData{Width: side, Height: side, Format: format, Mips: [][]byte{level}}, .5)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Mips) != 6 {
			t.Fatalf("%d mips", len(got.Mips))
		}
		for l, mip := range got.Mips {
			for i := 0; i < len(mip); i += 4 {
				for c, want := range leaf {
					if d := int(mip[i+c]) - int(want); d < -1 || d > 1 {
						t.Fatalf("%v mip %d texel %d: %v, want %v", format, l, i/4, mip[i:i+4], leaf)
					}
				}
			}
		}
	}
}
