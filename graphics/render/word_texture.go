package render

import (
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"math"
)

func wordExtent(size, limit uint64) (uint64, uint64) {
	if size == 0 || size > math.MaxUint32 || limit == 0 {
		return 0, 0
	}
	words := (size + 3) / 4
	width := min(limit, max(uint64(math.Ceil(math.Sqrt(float64(words)))), min(words, 1024)))
	height := (words + width - 1) / width
	if height > limit || height*width*4 > math.MaxInt {
		return 0, 0
	}
	// Minimize padding for short chains.
	return (words + height - 1) / height, height
}

// wordTexture stores opaque little-endian words in linear, unfiltered RGBA8.
// This keeps compressed data available to vertex and fragment stages without
// consuming storage bindings on devices with a small per-stage limit.
func (r *Renderer) wordTexture(label string, parts ...[]byte) (gfx.TextureID, error) {
	var size uint64
	for _, p := range parts {
		size += uint64(len(p))
	}
	width, height := wordExtent(size, r.limits.MaxTextureDimension2D)
	if width == 0 || height*width*4 > r.StreamingHeadroom() {
		return 0, gfx.ErrUnsupported
	}
	buf := make([]byte, height*width*4)
	off := 0
	for _, p := range parts {
		off += copy(buf[off:], p)
	}
	id, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: label, Width: uint32(width), Height: uint32(height), MipLevels: 1, Format: gfx.FormatRGBA8Unorm, Usage: gfx.TextureSampled | gfx.TextureCopyDst, Tag: gfx.MemTexture})
	if err != nil {
		return 0, err
	}
	if err = r.dev.WriteTexture(id, 0, 0, buf); err != nil {
		r.Defer(id.Resource())
		return 0, err
	}
	r.textures[id] = gfx.FormatRGBA8Unorm
	return id, nil
}
