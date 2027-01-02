package assets

import (
	"encoding/binary"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// ChunkBaked holds the baked motion of a mesh ([Mesh.Baked]). Meshes without
// one have no such chunk.
var ChunkBaked = TagOf("BVTX")

// bakedClipBytes is the least a clip takes: name, first, steps, rate, loop
// and box.
const bakedClipBytes = 4 + 4 + 4 + 4 + 1 + 6*4

func (m *Mesh) validateBaked(lim Limits) error {
	b := m.Baked
	if b == nil {
		return nil
	}
	if len(b.Data) > lim.MaxBakedWords {
		return fmt.Errorf("%w: mesh %q has %d words of baked motion (limit %d)", ErrLimit, m.Name, len(b.Data), lim.MaxBakedWords)
	}
	if len(m.Morphs) > 0 {
		return fmt.Errorf("%w: mesh %q has a baked motion beside morph targets", ErrCorrupt, m.Name)
	}
	if err := b.Validate(int(m.VertexCount)); err != nil {
		return fmt.Errorf("%w: mesh %q: %w", ErrCorrupt, m.Name, err)
	}
	return nil
}

func (m *Mesh) encodeBaked() []byte {
	b := m.Baked
	e := enc{b: make([]byte, 0, 8+len(b.Clips)*(bakedClipBytes+16)+4*len(b.Data))}
	e.u32(uint32(len(b.Clips)))
	for i := range b.Clips {
		c := &b.Clips[i]
		e.str(c.Name)
		e.u32(c.First)
		e.u32(c.Steps)
		e.f32(c.Rate)
		e.bool(c.Loop)
		for _, v := range [2][3]float32{c.Min, c.Max} {
			for _, x := range v {
				e.f32(x)
			}
		}
	}
	e.u32(uint32(len(b.Data)))
	if nativeBlocks() {
		e.b = append(e.b, blockBytes(b.Data)...)
	} else {
		for _, w := range b.Data {
			e.u32(w)
		}
	}
	return e.b
}

func (m *Mesh) decodeBaked(b []byte, lim Limits) error {
	d := dec{b: b, maxStr: lim.MaxStringBytes}
	out := &gfx.BakedMotion{Vertices: int(m.VertexCount)}
	out.Clips = make([]gfx.BakedClip, d.count("baked clips", lim.MaxGLTFElements, bakedClipBytes))
	for i := range out.Clips {
		c := &out.Clips[i]
		c.Name, c.First, c.Steps, c.Rate, c.Loop = d.str(), d.u32(), d.u32(), d.f32(), d.bool()
		for _, v := range [2]*[3]float32{(*[3]float32)(&c.Min), (*[3]float32)(&c.Max)} {
			for a := range v {
				v[a] = d.f32()
			}
		}
	}
	n := d.count("words of baked motion", lim.MaxBakedWords, 4)
	out.Data = make([]uint32, n)
	raw := d.take(4 * n)
	d.end()
	if d.err != nil {
		return d.err
	}
	if nativeBlocks() {
		copy(blockBytes(out.Data), raw)
	} else {
		for i := range out.Data {
			out.Data[i] = binary.LittleEndian.Uint32(raw[4*i:])
		}
	}
	m.Baked = out
	return nil
}

// ClipIndex returns the index of the named clip of the baked motion, or -1.
func (m *Mesh) ClipIndex(name string) int {
	if m.Baked == nil {
		return -1
	}
	return slices.IndexFunc(m.Baked.Clips, func(c gfx.BakedClip) bool { return c.Name == name })
}
