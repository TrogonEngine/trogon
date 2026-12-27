package render

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// ReferenceCaustics configures the photon map built once per reference
// capture. Its samples depend on the capture seed, never on frame history.
type ReferenceCaustics struct {
	Emissive, Sky bool    // include luminous surfaces and the sky
	Photons       uint32  // zero disables it, otherwise 256 to 1<<20 in groups of 64
	Radius        float32 // gather radius in metres, zero uses 5 cm
	Progressive   bool    // shrink the gather radius across independent passes
	Elliptical    bool    // orient narrow footprints along local photon filaments
	Beams         bool    // gather post-interface segments in smoke and haze
}

func (c ReferenceCaustics) radius() float32 {
	if c.Radius == 0 {
		return .05
	}
	return c.Radius
}

// Each independent pass rebuilds a normalized density estimate. A
// bandwidth proportional to n^(-1/6) decreases squared smoothing bias
// while the expected number of photons in the footprint keeps growing.
func (c ReferenceCaustics) forPass(pass int) ReferenceCaustics {
	if c.Progressive && pass > 0 {
		c.Radius = max(.0001, c.radius()*float32(math.Pow(float64(pass+1), -1.0/6)))
	}
	return c
}

func (c ReferenceCaustics) validate() error {
	if c.Progressive && c.Photons == 0 {
		return fmt.Errorf("render: progressive gathering requires photons")
	}
	if c.Photons != 0 && (c.Photons < 4*causticGroup || c.Photons > causticMaxPhotons || c.Photons%causticGroup != 0) {
		return fmt.Errorf("render: caustics need 256–%d photons in groups of %d", causticMaxPhotons, causticGroup)
	}
	if c.Radius != 0 && !(c.Radius >= .0001 && c.Radius <= 1000) {
		return fmt.Errorf("render: caustic radius must be 0.0001–1000 metres")
	}
	return nil
}

// The radiometric integrator indexes resident lights in the order used by
// the view buffers. Scene references instead address the packet directly.
func (r *Renderer) referenceSlots(t *viewTargets, limit int) []int {
	var slots []int
	for _, picked := range []bool{true, false} {
		for _, index := range r.lightSel.order {
			if len(slots) >= min(limit, int(r.frame.RayLightCount)) {
				return slots
			}
			if (t.picked[index] == t.frames) == picked {
				slots = append(slots, int(index))
			}
		}
	}
	return slots
}

// Trace with the view's exact scene and light bindings. Read back just the
// photon records to bin them stably, then reuse the bins across all strips.
// No extra storage binding, raster pass or temporal history is needed.
func (r *Renderer) referencePhotons(ctx context.Context, reader gfx.BufferReader, p *gfx.FramePacket, c ReferenceSettings, b rtComputeBindings, spectra []byte) ([]byte, error) {
	if c.Caustics.Photons == 0 {
		return nil, nil
	}
	t := &r.views[0]
	packet := *p
	if c.Scene {
		packet.Lights = append([]gfx.Light(nil), p.Lights[:min(len(p.Lights), pathMaxLights)]...)
	} else {
		slots := r.referenceSlots(t, pathMaxLights)
		packet.Lights = make([]gfx.Light, len(slots))
		for i, k := range slots {
			packet.Lights[i] = p.Lights[k]
			// A negative color_shadow.w also covers shadow atlas overflow.
			if math.Float32frombits(binary.LittleEndian.Uint32(t.lb.lightData[i*gpuLightSize+44:])) < 0 {
				packet.Lights[i].Shadows = false
			}
		}
	}
	for i := range packet.Lights {
		if !packet.Lights[i].Shadows || r.opts.noShadows {
			packet.Lights[i].Intensity = 0
		}
	}
	if !r.pickCaustics(&packet, &p.Views[0], c.Panorama, ReferenceSources{Emissive: c.Caustics.Emissive, Sky: c.Caustics.Sky}) {
		return nil, nil
	}
	g := causticTargets{budget: c.Caustics.Photons}
	g.allocatePairs(&r.caustics, &packet, c.Spectral)
	if g.photons == 0 {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	offset := causticBytes(0, 0, g.photons)
	beamOffset := offset
	if c.Caustics.Beams && len(r.plumes.drawn) > 0 {
		putU32(g.head[4:], uint32(offset/4))
		offset += uint64(g.photons) * beamRecordBytes
	}
	size := offset + uint64(len(g.sources)+len(spectra))
	if c.Caustics.Sky {
		b.RtIrradiance = r.shared.envSpec
	}
	if size > r.cullLimit() || uint64(g.photons/causticGroup) > r.limits.MaxComputeWorkgroupsPerDimension {
		return nil, fmt.Errorf("render: reference photon pass exceeds device limits: %w", gfx.ErrUnsupported)
	}
	if err := r.buildCaustics(); err != nil {
		return nil, err
	}
	mode := uint32(2)
	if c.Spectral {
		mode = 3
		putU32(g.head, g.bandOffset(c.Seed))
	}
	putU32(g.head[4*4:], c.Seed)
	putU32(g.head[7*4:], g.photons)
	putU32(g.head[8*4:], uint32(g.pairs))
	putU32(g.head[14*4:], mode)
	if c.Scene {
		putU32(g.head[15*4:], 1)
	}
	buf, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "reference.photons", Size: size, Usage: gfx.BufferStorage | gfx.BufferCopyDst | gfx.BufferCopySrc, Tag: gfx.MemRenderTarget})
	if err != nil {
		return nil, err
	}
	defer r.Defer(buf.Resource())
	if err := g.uploadSources(r, buf, offset); err != nil {
		return nil, err
	}
	if len(spectra) > 0 {
		at := size - uint64(len(spectra))
		if err := r.dev.WriteBuffer(buf, at, spectra); err != nil {
			return nil, err
		}
		putU32(g.head[8:], uint32(at/4))
	}
	if err := r.dev.WriteBuffer(buf, 0, g.head); err != nil {
		return nil, err
	}
	b.RtOut = buf
	group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "reference.photons", Layout: r.lay.rtCompute, Entries: b.entries()})
	if err != nil {
		return nil, err
	}
	defer r.Defer(group.Resource())
	pipe := r.caustics.trace[0]
	if r.rt.native.active {
		pipe = r.caustics.trace[1]
	}
	if err := r.dispatchReference(pipe, group, g.photons/causticGroup, 1, false); err != nil {
		return nil, err
	}
	records := make([]byte, int(g.photons)*causticPhotonWords*4)
	if err := reader.ReadBuffer(buf, causticPhotonsAt*4, records); err != nil {
		return nil, err
	}
	grid, err := g.photonGrid(ctx, records, c, r.cullLimit())
	if err != nil || beamOffset == offset {
		return grid, err
	}
	data := make([]byte, offset-beamOffset)
	if err := reader.ReadBuffer(buf, beamOffset, data); err != nil {
		return nil, err
	}
	return r.plumes.appendBeams(ctx, grid, data, c.Scene, r.cullLimit())
}

// Each bin is a cube two radii wide. A gather overlaps at most two
// neighbours per axis. Give all eight different low bits, even when the
// hash collides. Keep bands disjoint too. See reference_caustics.wgsl.
func photonBucket(x, y, z, band, bands, mask uint32) uint32 {
	h := x*73856093 ^ y*19349663 ^ z*83492791
	parity := x&1 | (y&1)<<1 | (z&1)<<2
	return ((h*bands+band)*8 + parity) & mask
}

func (g *causticTargets) photonGrid(ctx context.Context, records []byte, c ReferenceSettings, limit uint64) ([]byte, error) {
	const stride = causticPhotonWords * 4
	scale := float32(.5) / c.Caustics.radius()
	bands := uint32(1)
	if c.Spectral {
		bands = 16
	}
	// Header, actual light/caster pairs, bucket offsets, packed records.
	// Keep the pairs even when all photons escaped. Their straight shadows
	// must still be suppressed. Empty records never consume a grid slot.
	buckets := uint32(1) << bits.Len32(g.photons-1)
	first := 4 + 2*g.pairs
	data := first + int(buckets) + 1
	offsets := make([]uint32, buckets+1)
	keys := make([]uint32, g.photons)
	phase := g.bandOffset(c.Seed)
	for i := range g.photons {
		if i%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		p := records[i*stride:]
		if binary.LittleEndian.Uint32(p[28:]) == 0 {
			continue
		}
		coord := func(k int) uint32 {
			v := math.Float32frombits(binary.LittleEndian.Uint32(p[k*4:]))
			return uint32(int32(math.Floor(float64(v * scale))))
		}
		key := photonBucket(coord(0), coord(1), coord(2), (i+phase)%bands, bands, buckets-1)
		keys[i] = key + 1
		offsets[key+1]++
	}
	words := uint32(causticPhotonWords)
	if c.Caustics.Elliptical {
		words += 2
	}
	offsets[0] = uint32(data)
	for i := range buckets {
		offsets[i+1] = offsets[i] + offsets[i+1]*words
	}
	size := uint64(offsets[buckets]) * 4
	if size > limit {
		return nil, fmt.Errorf("render: photon map needs %d bytes: %w", size, gfx.ErrUnsupported)
	}
	grid := make([]byte, size)
	putU32(grid, uint32(g.pairs))
	// A negative scale marks records with two extra footprint words.
	if c.Caustics.Elliptical {
		putF32(grid[4:], -scale)
	} else {
		putF32(grid[4:], scale)
	}
	putU32(grid[8:], buckets-1)
	putU32(grid[12:], uint32(first))
	for i := range g.pairs {
		at := (causticPairsAt + i*causticPairWords + 2) * 4
		copy(grid[16+i*8:], g.head[at:at+8])
	}
	for i, offset := range offsets {
		putU32(grid[4*(first+i):], offset)
	}
	for i, key := range keys {
		if key == 0 {
			continue
		}
		at := offsets[key-1] * 4
		copy(grid[at:at+stride], records[i*stride:(i+1)*stride])
		offsets[key-1] += words
	}
	if c.Caustics.Elliptical {
		if err := photonFootprints(ctx, grid, first, scale, bands, buckets); err != nil {
			return nil, err
		}
	}
	return grid, nil
}

func (r *Renderer) dispatchReference(pipe gfx.PipelineID, group gfx.BindGroupID, x, y uint32, volumes bool) error {
	var cmds gfx.CommandList
	cmds.BeginCompute()
	cmds.SetPipeline(pipe)
	cmds.SetBindGroup(0, r.views[0].frameGroup)
	cmds.SetBindGroup(1, group)
	r.rayExtraGroups(&cmds, volumes)
	cmds.Dispatch(x, y, 1)
	cmds.EndPass()
	seq, err := r.dev.Submit(&cmds)
	if err != nil {
		return err
	}
	return r.dev.Wait(seq)
}
