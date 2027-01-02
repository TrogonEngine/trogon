package render

import (
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

// UploadNeuralTexture decodes a neuraltexture.Compress payload before
// applying the same mip residency and device limits as UploadTexture.
func (r *Renderer) UploadNeuralTexture(label string, payload []byte) (gfx.TextureID, error) {
	if r.closed {
		return 0, gfx.ErrClosed
	}
	tex, err := neuraltexture.Decode(payload)
	if err != nil {
		return 0, err
	}
	tex.Label = label
	id, levels, err := r.UploadTextureLevels(tex, 0)
	if err == nil && tex.Format == gfx.FormatRGBA16Float && r.autoGI.src.Textures != nil {
		d, e := neuraltexture.Open(payload)
		if e == nil {
			e = r.neuralGI(id, neuralChannel{d: d, tail: neuralTail{first: len(tex.Mips) - levels}})
		}
		if e != nil {
			_ = r.DestroyTexture(id)
			return 0, e
		}
	}
	return id, err
}
