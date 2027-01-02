package gfx_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestCompressedFormats(t *testing.T) {
	for _, c := range []struct {
		f       gfx.TextureFormat
		feature gfx.Features
		block   uint32
		bytes   int
		srgb    bool
	}{
		{gfx.FormatBC1RGBAUnorm, gfx.FeatureTextureCompressionBC, 4, 8, false},
		{gfx.FormatBC7RGBAUnormSRGB, gfx.FeatureTextureCompressionBC, 4, 16, true},
		{gfx.FormatETC2RGB8Unorm, gfx.FeatureTextureCompressionETC2, 4, 8, false},
		{gfx.FormatETC2RGB8UnormSRGB, gfx.FeatureTextureCompressionETC2, 4, 8, true},
		{gfx.FormatETC2RGBA8Unorm, gfx.FeatureTextureCompressionETC2, 4, 16, false},
		{gfx.FormatETC2RGBA8UnormSRGB, gfx.FeatureTextureCompressionETC2, 4, 16, true},
		{gfx.FormatEACR11Unorm, gfx.FeatureTextureCompressionETC2, 4, 8, false},
		{gfx.FormatEACRG11Unorm, gfx.FeatureTextureCompressionETC2, 4, 16, false},
		{gfx.FormatASTC4x4Unorm, gfx.FeatureTextureCompressionASTC, 4, 16, false},
		{gfx.FormatASTC4x4UnormSRGB, gfx.FeatureTextureCompressionASTC, 4, 16, true},
		{gfx.FormatASTC6x6Unorm, gfx.FeatureTextureCompressionASTC, 6, 16, false},
		{gfx.FormatASTC6x6UnormSRGB, gfx.FeatureTextureCompressionASTC, 6, 16, true},
		{gfx.FormatASTC8x8Unorm, gfx.FeatureTextureCompressionASTC, 8, 16, false},
		{gfx.FormatASTC8x8UnormSRGB, gfx.FeatureTextureCompressionASTC, 8, 16, true},
		{gfx.FormatRGBA8UnormSRGB, 0, 1, 4, true},
	} {
		f := c.f
		if f.Feature() != c.feature || f.IsCompressed() != (c.feature != 0) || f.BlockSize() != c.block || f.BlockBytes() != c.bytes || f.IsSRGB() != c.srgb {
			t.Errorf("%s: feature %v block %d bytes %d srgb %v", f, f.Feature(), f.BlockSize(), f.BlockBytes(), f.IsSRGB())
		}
		if f.String() == "undefined" {
			t.Errorf("format %d has no name", f)
		}
		want := gfx.FormatRGBA8Unorm
		if c.srgb {
			want = gfx.FormatRGBA8UnormSRGB
		}
		if f.Decompressed() != want {
			t.Errorf("%s decompresses to %s", f, f.Decompressed())
		}
		if c.feature == 0 && !gfx.Features(0).Samples(f) {
			t.Errorf("%s needs no feature but is not sampled without one", f)
		}
		if c.feature != 0 && (gfx.Features(0).Samples(f) || !c.feature.Samples(f)) {
			t.Errorf("%s: Samples ignores %v", f, c.feature)
		}
	}
	// ASTC 8x8: a 20x12 level is 3x2 blocks; mip 2 (5x3) is one block.
	if n := gfx.LevelBytes(gfx.FormatASTC8x8Unorm, 20, 12, 0); n != 6*16 {
		t.Errorf("ASTC 8x8 20x12 = %d bytes", n)
	}
	if n := gfx.LevelBytes(gfx.FormatASTC8x8Unorm, 20, 12, 2); n != 16 {
		t.Errorf("ASTC 8x8 mip 2 = %d bytes", n)
	}
	if n := gfx.LevelBytes(gfx.FormatASTC6x6Unorm, 12, 12, 0); n != 4*16 {
		t.Errorf("ASTC 6x6 12x12 = %d bytes", n)
	}
	if gfx.FeatureTextureCompressionETC2 == gfx.FeatureTextureCompressionASTC || gfx.FeatureTextureCompressionETC2&gfx.FeatureMultiDrawIndirect != 0 {
		t.Error("feature bits overlap")
	}
}
