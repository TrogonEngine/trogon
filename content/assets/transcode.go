package assets

import (
	"github.com/trogonengine/trogon/content/assets/bake/bc"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/texcodec"
)

// decompressTexture expands a block-compressed texture (BC, ETC2, EAC or
// ASTC) to RGBA8, keeping its colour space, for a device without its
// compression (decision 0003's fallback). It costs two to sixteen times
// the VRAM.
func decompressTexture(t *assets.Texture) (*assets.Texture, error) {
	out := *t
	out.Format = t.Format.Uncompressed()
	out.Mips = make([][]byte, len(t.Mips))
	for i, m := range t.Mips {
		w, h := t.MipSize(i)
		var d []byte
		var err error
		if t.Format.BC() {
			d, err = bc.Decode(t.Format, m, int(w), int(h))
		} else {
			d, err = texcodec.Decode(t.Format.GFX(), int(w), int(h), m)
		}
		if err != nil {
			return nil, err
		}
		out.Mips[i] = d
	}
	return &out, nil
}
