package render

import (
	"fmt"
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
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
// returned handle after the last use. Large standalone clouds sort directly
// on the GPU. CPU bounds support mixed transparency and smaller clouds.
func (r *Renderer) AppendCompressedPLY(p *gfx.FramePacket, data []byte) (gfx.TextureID, error) {
	if p == nil {
		return 0, fmt.Errorf("render: nil splat packet")
	}
	if err := r.optionAllowed("packed Gaussians"); err != nil {
		return 0, err
	}
	start := len(p.Billboards)
	payload, err := packedPayload(data, p.Billboards)
	if err != nil {
		return 0, err
	}
	if err = r.warmPacked(); err != nil {
		return 0, err
	}
	id, err := r.wordTexture("splats.ply", payload.header[:], payload.body)
	if err != nil {
		return 0, err
	}
	p.Billboards = payload.records
	for i := start; i < len(p.Billboards); i++ {
		p.Billboards[i].PackedCloud = id
	}
	r.keepPacked(id, payload, len(p.Billboards)-start)
	return id, nil
}

func (r *Renderer) keepPacked(id gfx.TextureID, payload packedCloudData, live int) {
	if r.splatSort.clouds == nil {
		r.splatSort.clouds = make(map[gfx.TextureID]splatCount)
	}
	r.splatSort.clouds[id] = splatCount{payload.count, live, 4 + uint32((uint64(len(payload.body))+3)/4), r.splatSort.clouds[id].revision + 1}
}

func (r *Renderer) warmPacked() error {
	if err := r.registerPacked(); err != nil {
		return err
	}
	k := r.packedKey()
	add := k
	add.Blend = gfx.BlendAdditive
	return r.cache.Prewarm(k, add, fullscreenKey(particleDepthShader, 0, hdrFormat))
}

type packedCloudData struct {
	header  [16]byte
	body    []byte
	records []gfx.Billboard
	count   int
}

// Validation and construction of CPU bounds can run on a page reader.
func packedPayload(data []byte, records []gfx.Billboard) (packedCloudData, error) {
	var result packedCloudData
	h, body, err := gaussianHeader(data)
	if err != nil {
		return result, err
	}
	if h.chunks == 0 {
		return result, fmt.Errorf("render: expected compressed PLY")
	}
	if uint64(len(body))+16 > math.MaxUint32 {
		return result, gfx.ErrUnsupported
	}
	if _, err = h.readPacked(body, func(i int, b gfx.Billboard) {
		if i == 0 {
			records = slices.Grow(records, h.count)
		}
		if b.Color[3] > 0 {
			b.PackedIndex = uint32(i)
			records = append(records, b)
		}
	}); err != nil {
		return result, err
	}
	result.body, result.records, result.count = body, records, h.count
	putU32(result.header[:], uint32(h.bounds))
	putU32(result.header[4:], uint32(4+h.bounds*h.chunks))
	putU32(result.header[8:], uint32(h.shBytes))
	putU32(result.header[12:], uint32(h.count))
	return result, nil
}

func (r *Renderer) registerPacked() error {
	if r.cache.has(packedShader) {
		return nil
	}
	disc, _ := builtinFile("particle_disc.wgsl")
	prog := r.particleProgram(packedShader, disc)
	prog.Features = []string{"PLY_PACKED", "PLY_TILE", "PARTICLE_MEASURE"}
	prog.VertexLayouts = [][]gfx.VertexBufferLayout{
		{{Stride: 4, Instance: true, Attributes: []gfx.VertexAttribute{{Format: gfx.VertexUint32, Location: 0}}}},
		{{Stride: 16, Instance: true, Attributes: []gfx.VertexAttribute{{Format: gfx.VertexUint32, Location: 0}, {Format: gfx.VertexFloat32x3, Offset: 4, Location: 1}}}},
	}
	return r.cache.registerBuiltin(prog)
}
