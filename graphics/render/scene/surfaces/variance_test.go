package surfaces

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestNormalMipMoments(t *testing.T) {
	makeMap := func(r, g, b byte) *gfx.TextureData {
		return &gfx.TextureData{Width: 5, Height: 3, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{bytes.Repeat([]byte{r, g, b, 213}, 15), bytes.Repeat([]byte{r, g, b, 212}, 2), {r, g, b, 211}}}
	}
	normal, mr := makeMap(181, 134, 0), makeMap(37, 32, 91)
	if err := FilterNormalMips(normal, mr, true, 1); err != nil {
		t.Fatal(err)
	}
	if mr.Mips[2][1] != 32 {
		t.Fatal("constant tilt gained roughness", mr.Mips[2])
	}
	normal.Mips[0][14*4] = 74
	mr.Mips[0][14*4+1] = 220
	original := bytes.Clone(normal.Mips[0])
	if err := FilterNormalMips(normal, mr, true, 1); err != nil {
		t.Fatal(err)
	}
	filtered := bytes.Clone(mr.Mips[2])
	if !bytes.Equal(original, normal.Mips[0]) || filtered[0] != 37 || filtered[2] != 91 || filtered[3] != 211 || filtered[1] < 115 || filtered[1] > 140 || mr.Mips[1][1] != 32 {
		t.Fatal("incorrect odd footprint", mr.Mips)
	}
	if err := FilterNormalMips(normal, mr, true, 1); err != nil || !bytes.Equal(filtered, mr.Mips[2]) {
		t.Fatal("double counted variance", err)
	}
	if err := FilterNormalMips(normal, mr, true, .25); err != nil || mr.Mips[2][1] >= filtered[1] {
		t.Fatal("strength ignored", err)
	}
	mr.Mips[2] = nil
	if err := FilterNormalMips(normal, mr, true, 1); err == nil {
		t.Fatal("accepted incomplete map")
	}
}
