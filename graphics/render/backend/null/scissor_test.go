package null

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestScissorChanges(t *testing.T) {
	d := New(Config{})
	tex, err := d.CreateTexture(&gfx.TextureDesc{Width: 16, Height: 16, Format: gfx.FormatRGBA8Unorm, Usage: gfx.TextureRenderTarget})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		q     gfx.ScissorRect
		valid bool
	}{
		{gfx.ScissorRect{X: 4, Y: 2, Width: 4, Height: 2}, true},
		{gfx.ScissorRect{X: 5, Y: 2, Width: 4, Height: 2}, false},
		{gfx.ScissorRect{Width: 1, Height: 5}, false},
		{gfx.ScissorRect{}, false},
	} {
		var l gfx.CommandList
		l.BeginPass(gfx.RenderPassDesc{Color: gfx.ColorAttachment{Target: tex}, Width: 8, Height: 4})
		l.SetScissor(tc.q)
		l.EndPass()
		if _, err := d.Submit(&l); (err == nil) != tc.valid {
			t.Fatalf("rectangle %+v: %v", tc.q, err)
		}
	}
	var l gfx.CommandList
	l.BeginCompute()
	l.SetScissor(gfx.ScissorRect{Width: 1, Height: 1})
	l.EndPass()
	if _, err := d.Submit(&l); err == nil {
		t.Fatal("scissor in compute pass")
	}
}
