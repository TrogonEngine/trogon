package assets

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// The renderer refuses compressed textures that are not whole blocks.
func TestFitTextureKeepsWholeBlocks(t *testing.T) {
	for _, c := range []struct {
		format     assets.TextureFormat
		edge, want uint32
	}{
		{assets.TexBC7SRGB, 1024, 128}, {assets.TexBC7SRGB, 1000, 500}, {assets.TexBC7SRGB, 260, 260},
		{assets.TexASTC6x6, 768, 192}, {assets.TexRGBA8, 1000, 125},
	} {
		tx := &assets.Texture{Format: c.format, Width: c.edge, Height: c.edge}
		for i := range assets.MaxMips(c.edge, c.edge) {
			w, h := tx.MipSize(i)
			tx.Mips = append(tx.Mips, make([]byte, c.format.MipBytes(w, h)))
		}
		var v VRAMAccount
		v.SetBudget(tx.GPUBytes() / 50)
		out := v.fitTexture(tx, 100)
		if out.Width != c.want || out.Height != c.want || int(v.Stats().MipsDropped) != len(tx.Mips)-len(out.Mips) {
			t.Errorf("%s of %d: got %dx%d, %d mips dropped, want %d", c.format, c.edge, out.Width, out.Height, v.Stats().MipsDropped, c.want)
		}
	}
}
