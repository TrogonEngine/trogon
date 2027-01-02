package scene3d

import (
	"fmt"
	"image"
	"math/bits"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const ShaderTextureCount = gfx.ShaderTextureCount

// ShaderTexture is an immutable, top-down RGBA image. SRGB decodes RGB
// before filtering. Alpha and data textures use linear values.
type ShaderTexture struct {
	Pixels    *image.NRGBA
	SRGB      bool
	Sampler   Sampler
	Transform *TextureTransform
}

type ShaderTextures [ShaderTextureCount]ShaderTexture

// A sample's Value is a descriptor number. 0..16 address Material maps,
// MapCount+i addresses Textures[i]. Include only referenced images.
func (m *Material) graphBindings(atlas *atlasKey) error {
	maps := m.maps()
	for mask := m.Graph.TextureMask(); mask != 0; mask &= mask - 1 {
		i := bits.TrailingZeros32(mask)
		var k textureKey
		if i < MapCount {
			k = maps[i]
			k.transform = m.Transforms[i]
		} else if m.Textures != nil {
			t := m.Textures[i-MapCount]
			k = textureKey{pixels: t.Pixels, srgb: t.SRGB, sampler: t.Sampler, transform: t.Transform}
		}
		if k.pixels == nil || !k.validImage() || k.pixels.Rect.Dx() > 8192 || k.pixels.Rect.Dy() > 8192 {
			return fmt.Errorf("scene3d: missing or invalid shader texture at descriptor %d", i)
		}
		if k.transform != nil {
			for _, v := range k.transform.rows() {
				if !finite(v) {
					return fmt.Errorf("scene3d: invalid shader texture transform at descriptor %d", i)
				}
			}
		}
		atlas[i] = k
	}
	return nil
}

// SetMap binds an image to one of the 17 material roles (MapBase through
// MapSpecularColor). The role determines the color space. A nil image
// clears the binding. Assign the material before its first upload.
func (m *Material) SetMap(slot int, texture ShaderTexture) error {
	if slot < 0 || slot >= MapCount {
		return fmt.Errorf("scene3d: invalid material map slot %d", slot)
	}
	*m.mapSlots()[slot] = texture.Pixels
	m.Samplers[slot] = texture.Sampler
	m.Transforms[slot] = texture.Transform
	return nil
}
