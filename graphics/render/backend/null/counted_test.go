package null

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestCountedDraws(t *testing.T) {
	const supported = gfx.FeatureMultiDrawIndirectCount | gfx.FeatureMultiDrawIndirect
	for _, tc := range []struct {
		features       gfx.Features
		offset         uint64
		max            uint32
		compute, valid bool
	}{
		{supported, 4, 2, false, true}, // Exactly 48 bytes.
		{supported, 8, 2, false, false},
		{supported, 1, 1, false, false},
		{supported, 0, 0, false, false},
		{supported, ^uint64(3), 1, false, false},
		{supported, 0, ^uint32(0), false, false},
		{gfx.FeatureMultiDrawIndirect, 0, 1, false, false},
		{gfx.FeatureMultiDrawIndirectCount, 0, 1, false, false},
		{supported, 4, 1, true, false},
	} {
		d := New(Config{Features: tc.features})
		tex, err := d.CreateTexture(&gfx.TextureDesc{Width: 4, Height: 4, Format: gfx.FormatRGBA8Unorm, Usage: gfx.TextureRenderTarget})
		if err != nil {
			t.Fatal(err)
		}
		args, err := d.CreateBuffer(&gfx.BufferDesc{Size: 48, Usage: gfx.BufferIndirect})
		if err != nil {
			t.Fatal(err)
		}
		var list gfx.CommandList
		if tc.compute {
			list.BeginCompute()
		} else {
			list.BeginPass(gfx.RenderPassDesc{Color: gfx.ColorAttachment{Target: tex}, Width: 4, Height: 4})
		}
		list.MultiDrawIndexedIndirectCount(args, tc.offset, tc.max)
		list.EndPass()
		if _, err := d.Submit(&list); (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc, err)
		}
		if tc.valid && d.Stats().Draws != 1 {
			t.Error("expected one counted command")
		}
		_ = d.Close()
	}
}
