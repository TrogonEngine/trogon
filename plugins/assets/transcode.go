package assets

import (
	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/plugins/assets/bake/bc"
)

// decompressTexture expands a block-compressed texture to RGBA8, keeping
// its colour space, for a device without BC support (decision 0003's
// fallback). It costs four to eight times the VRAM.
func decompressTexture(t *assets.Texture) (*assets.Texture, error) {
	out := *t
	out.Format = t.Format.Uncompressed()
	out.Mips = make([][]byte, len(t.Mips))
	for i, m := range t.Mips {
		w, h := t.MipSize(i)
		d, err := bc.Decode(t.Format, m, int(w), int(h))
		if err != nil {
			return nil, err
		}
		out.Mips[i] = d
	}
	return &out, nil
}
