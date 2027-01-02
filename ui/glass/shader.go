package glass

import (
	_ "embed" // for the shader
	"encoding/binary"
	"math"
)

// Shader draws one [Pane] on the graphics card, as [Draw] does on the
// processor. It is WGSL, with the entry points vs_main and fs_main.
//
// Draw four vertices as a triangle strip, without a vertex buffer. The group 0
// has three bindings:
//
//	0: a uniform buffer with the [Pane.Uniforms]
//	1: a copy of the frame so far, as a pass cannot read what it draws into
//	2: a filtering sampler that clamps to the edge
//
// The result has premultiplied alpha, so the blend factors are One and
// OneMinusSrcAlpha. The frame and its copy must show their sRGB values as they
// are: use a view in a format such as rgba8unorm, without "-srgb". The copy
// needs mipmaps for a blur of more than some pixels, or else it has grains.
//
// Panes that do not cover each other can share one copy.
//
//go:embed glass.wgsl
var Shader string

// UniformSize is the size of the [Pane.Uniforms] in bytes.
const UniformSize = 4 * 36

// Uniforms returns what [Shader] needs to know about a pane in a frame of
// this size in pixels. plain is for [DrawPlain]. Write the numbers into the
// buffer in little-endian order.
func (p Pane) Uniforms(width, height int, plain bool) [UniformSize / 4]float32 {
	m, s, e := &p.Material, newShade(&p), newShape(p.Bounds, p.Radius)
	clip := [4]float32{0, 0, float32(width), float32(height)}
	if !p.Clip.IsEmpty() {
		c := outer(p.Clip)
		clip = [4]float32{
			max(0, float32(c.Min.X)), max(0, float32(c.Min.Y)), min(clip[2], float32(c.Max.X)), min(clip[3], float32(c.Max.Y)),
		}
	}
	part := func(v uint8) float32 { return float32(v) / 255 }
	plate := [4]float32{0, 0, 0, -1}
	if plain {
		plate = [4]float32{part(p.Plate.R), part(p.Plate.G), part(p.Plate.B), part(p.Plate.A)}
	}
	n := m.indices()
	opacity := p.Opacity
	if !p.visible() {
		opacity = 0
	}
	return [UniformSize / 4]float32{
		e.cx, e.cy, e.w, e.h,
		e.r, s.lens.r, s.depth, p.Scale,
		clip[0], clip[1], clip[2], clip[3],
		float32(width), float32(height), opacity, m.Blur * p.Scale,
		s.lx, s.ly, m.Shine, s.rim,
		float32(n[0]), float32(n[1]), float32(n[2]), m.Thickness * p.Scale,
		part(m.Tint.R), part(m.Tint.G), part(m.Tint.B), part(m.Tint.A),
		m.Saturation, m.Darkest, m.Lightest, m.Shadow,
		plate[0], plate[1], plate[2], plate[3],
	}
}

// Bytes returns the numbers of [Pane.Uniforms] for the buffer.
func Bytes(uniforms [UniformSize / 4]float32) []byte {
	b := make([]byte, 0, UniformSize)
	for _, v := range uniforms {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(v))
	}
	return b
}
