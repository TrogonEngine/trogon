package render

import (
	"fmt"
	"math"
	"math/bits"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Attribute targets use a tagged word offset, followed by a channel mask
// and stride. Full floats preserve UV wrapping and color cancellation.
// Geometry-only targets keep the compact snorm16 format.
const attributeAddress uint32 = 1 << 31
const (
	deltaPosition uint32 = 1 << iota
	deltaNormal
	deltaTangent
	deltaUV0
	deltaUV1
	deltaColor
	deltaSparse
)

func attributeLayout(m *gfx.MeshData, k int) (mask, stride uint32, err error) {
	if len(m.MorphAttributes) == 0 {
		return 0, 0, nil
	}
	a, src := &m.MorphAttributes[k], &m.Morphs[k]
	if err := a.Validate(m.Format, len(src.Vertices)); err != nil {
		return 0, 0, fmt.Errorf("render: mesh %q morph target %d: %w", m.Label, k, err)
	}
	for i, count := range [...]int{len(a.UV[0]), len(a.UV[1]), len(a.Color)} {
		if count != 0 {
			mask |= deltaUV0 << i
		}
	}
	if mask == 0 {
		return 0, 0, nil
	}
	for i, count := range [...]int{len(src.Position), len(src.Normal), len(src.Tangent)} {
		if count != 0 {
			mask |= deltaPosition << i
		}
	}
	stride = 3*uint32(bits.OnesCount32(mask&7)) + 2*uint32(bits.OnesCount32(mask&(deltaUV0|deltaUV1)))
	if mask&deltaColor != 0 {
		stride += 4
	}
	return mask, stride, nil
}

func packAttributes(words []uint32, m *gfx.MeshData, k int, stride uint32) []uint32 {
	a, src := &m.MorphAttributes[k], &m.Morphs[k]
	start := len(words)
	words = append(words, make([]uint32, len(src.Vertices)*int(stride))...)
	for i := range src.Vertices {
		at := start + i*int(stride)
		for _, d := range [...][][3]float32{src.Position, src.Normal, src.Tangent} {
			if len(d) != 0 {
				for _, x := range d[i] {
					words[at] = math.Float32bits(x)
					at++
				}
			}
		}
		for _, uv := range a.UV {
			if len(uv) != 0 {
				for _, x := range uv[i] {
					words[at] = math.Float32bits(x)
					at++
				}
			}
		}
		if len(a.Color) != 0 {
			for _, x := range a.Color[i] {
				words[at] = math.Float32bits(x)
				at++
			}
		}
	}
	return words
}

// Find the geometry deltas for the CPU ray tracing mirror of morph.wgsl.
func attributeOffset(deltas []uint32, addr, vertex uint32) (uint32, uint32) {
	base := addr &^ attributeAddress
	flags, stride := deltas[base], deltas[base+1]
	if flags&deltaSparse == 0 {
		return flags, base + 2 + vertex*stride
	}
	block, bit := base+2+(vertex>>5)*2, uint32(1)<<(vertex&31)
	mask := deltas[block]
	if mask&bit == 0 {
		return 0, 0
	}
	return flags, deltas[block+1] + uint32(bits.OnesCount32(mask&(bit-1)))*stride
}
