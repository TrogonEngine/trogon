package render

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

const packedShader = "trogon.packed_splats"

func quadSlots(p *gfx.FramePacket) int {
	n := len(p.Billboards)
	packed := 0
	for i := range p.Billboards {
		if p.Billboards[i].PackedCloud != 0 {
			packed++
		}
	}
	return n - packed + (packed*4+instanceStride-1)/instanceStride
}

func (r *Renderer) packedKey() gfx.PipelineKey {
	k := particleKey(packedShader, false, gfx.ParticleAlpha)
	k.Features = 1
	return r.sceneKey(k, false)
}

// AppendCompressedPLY adds an immutable compressed PlayCanvas cloud to p.
// Keep the packet's billboards across frames. Call DestroyTexture with the
// returned handle after the last use. Only sorted uint32 indices are uploaded
// per view. CPU bounds serve culling and sorting; SH stays in the PLY payload.
func (r *Renderer) AppendCompressedPLY(p *gfx.FramePacket, data []byte) (gfx.TextureID, error) {
	if p == nil {
		return 0, fmt.Errorf("render: nil splat packet")
	}
	if err := r.optionAllowed("packed Gaussians"); err != nil {
		return 0, err
	}
	h, body, err := gaussianHeader(data)
	if err != nil {
		return 0, err
	}
	if h.chunks == 0 {
		return 0, fmt.Errorf("render: expected compressed PLY")
	}
	if uint64(len(body))+16 > math.MaxUint32 {
		return 0, gfx.ErrUnsupported
	}
	start := len(p.Billboards)
	committed := false
	defer func() {
		if !committed {
			p.Billboards = p.Billboards[:start]
		}
	}()
	if _, err = h.readPacked(body, func(i int, b gfx.Billboard) {
		if b.Color[3] > 0 {
			b.PackedIndex = uint32(i)
			p.Billboards = append(p.Billboards, b)
		}
	}); err != nil {
		return 0, err
	}
	if err := r.registerPacked(); err != nil {
		return 0, err
	}
	k := r.packedKey()
	add := k
	add.Blend = gfx.BlendAdditive
	if err = r.cache.Prewarm(k, add); err != nil {
		return 0, err
	}
	var header [16]byte
	putU32(header[:], uint32(h.bounds))
	putU32(header[4:], uint32(4+h.bounds*h.chunks))
	putU32(header[8:], uint32(h.shBytes))
	putU32(header[12:], uint32(h.count))
	id, err := r.wordTexture("splats.ply", header[:], body)
	if err != nil {
		return 0, err
	}
	for i := start; i < len(p.Billboards); i++ {
		p.Billboards[i].PackedCloud = id
	}
	committed = true
	return id, nil
}

func (r *Renderer) registerPacked() error {
	if r.cache.has(packedShader) {
		return nil
	}
	disc, _ := builtinFile("particle_disc.wgsl")
	prog := r.particleProgram(packedShader, disc)
	prog.Features = []string{"PLY_PACKED"}
	prog.VertexLayouts = [][]gfx.VertexBufferLayout{{{Stride: 4, Instance: true, Attributes: []gfx.VertexAttribute{{Format: gfx.VertexUint32, Location: 0}}}}}
	return r.cache.registerBuiltin(prog)
}
