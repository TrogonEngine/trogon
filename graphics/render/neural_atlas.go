package render

import (
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Ranges and shader addresses are in words. Growth never changes a live
// address. Raster materials keep their logical IDs for validation and
// release, and substitute the physical texture only at bind-group creation.
type neuralRange struct {
	start, end uint32
	words      []byte
}

type neuralAtlas struct {
	atlas         gfx.TextureID
	width, height uint32
	used          []neuralRange // sorted, disjoint
}

func (a *neuralAtlas) gap(words uint32) (int, uint32) {
	var start uint32
	for i, span := range a.used {
		if span.start-start >= words {
			return i, start
		}
		start = span.end
	}
	return len(a.used), start
}

func (n *neuralPipelines) bindings(b materialBindings, atlas gfx.TextureID) materialBindings {
	if atlas != 0 {
		for _, slot := range []*gfx.TextureID{&b.BaseColorTex, &b.MetalRoughTex, &b.NormalTex, &b.OcclusionTex, &b.EmissiveTex} {
			if n.resident[*slot].words != nil {
				*slot = atlas
			}
		}
	}
	return b
}

// Rebuild all affected groups before publishing the replacement. If a
// driver allocation fails the old bindings and all addresses still work.
func (r *Renderer) bindNeuralAtlas(id gfx.TextureID) error {
	n := &r.neural
	next := make(map[*material]gfx.BindGroupID)
	for _, m := range r.materials.All() {
		if m.lit.Shader != neuralShader {
			continue
		}
		b := n.bindings(m.maps, id)
		group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "neural.material", Layout: r.lay.material, Entries: b.entries()})
		if err != nil {
			for _, g := range next {
				_ = r.dev.Release(g.Resource())
			}
			return err
		}
		next[m] = group
	}
	for m, g := range next {
		r.decals.surface.drop(r, m.uniform)
		r.Defer(m.group.Resource())
		m.group = g
	}
	r.Defer(n.atlas.Resource())
	n.atlas = id
	r.rt.gen++
	r.invalidateResident()
	return nil
}

type neuralRegionWriter interface {
	WriteTextureRegion(gfx.TextureID, uint32, uint32, uint32, uint32, []byte) error
}

// An arbitrary contiguous word span takes at most three rectangles.
func writeNeuralRange(d neuralRegionWriter, id gfx.TextureID, width, start uint32, data []byte) error {
	for len(data) > 0 {
		x, y := start%width, start/width
		w, h := min(width-x, uint32(len(data)/4)), uint32(1)
		if w == width {
			h = uint32(len(data)/4) / width
		}
		size := 4 * w * h
		if err := d.WriteTextureRegion(id, x, y, w, h, data[:size]); err != nil {
			return err
		}
		start += w * h
		data = data[size:]
	}
	return nil
}

func (r *Renderer) writeNeuralAtlas(start uint32, data []byte) error {
	n := &r.neural
	end := uint64(start) + uint64(len(data)/4)
	capacity := uint64(n.width) * uint64(n.height)
	w, h := uint64(n.width), uint64(n.height)
	if end <= capacity {
		if writer, ok := r.dev.(neuralRegionWriter); ok {
			return writeNeuralRange(writer, n.atlas, n.width, start, data)
		}
	} else {
		// Try geometric growth first. Under memory pressure only reserve
		// the requested words, including padding in the final row.
		for _, size := range []uint64{max(end, capacity+capacity/2), end} {
			w, h = wordExtent(size*4, r.limits.MaxTextureDimension2D)
			if w > 0 && 4*w*h <= r.StreamingHeadroom() {
				break
			}
			w = 0
		}
		if w == 0 || end > math.MaxUint32/4 {
			return gfx.ErrUnsupported
		}
	}
	buf := make([]byte, 4*w*h)
	for _, m := range n.used {
		copy(buf[4*m.start:], m.words)
	}
	copy(buf[4*start:], data)
	if end <= capacity {
		return r.dev.WriteTexture(n.atlas, 0, 0, buf)
	}
	id, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "neural.atlas", Width: uint32(w), Height: uint32(h), MipLevels: 1, Format: gfx.FormatRGBA8Unorm, Usage: gfx.TextureSampled | gfx.TextureCopyDst | gfx.TextureCopySrc, Tag: gfx.MemTexture})
	if err != nil {
		return err
	}
	if err = r.dev.WriteTexture(id, 0, 0, buf); err == nil {
		err = r.bindNeuralAtlas(id)
	}
	if err != nil {
		r.Defer(id.Resource())
		return err
	}
	n.width, n.height = uint32(w), uint32(h)
	return nil
}

// Install the set in one upload, then track the slots independently so
// destroying one channel makes its space reusable immediately.
func (r *Renderer) installNeuralSet(slots []*gfx.TextureID, maps [5]neuralChannel) error {
	n := &r.neural
	var payload []byte
	var ends [5]int
	for i, m := range maps {
		payload = append(payload, m.tail.prefix...)
		payload = append(payload, m.tail.blocks...)
		ends[i] = len(payload)
	}
	place, start := n.gap(uint32(len(payload) / 4))
	if err := r.writeNeuralAtlas(start, payload); err != nil {
		return err
	}
	var ranges []neuralRange
	first := 0
	for i, ptr := range slots {
		if *ptr == 0 {
			continue
		}
		m := n.resident[*ptr]
		m.base = start + uint32(first/4)
		m.words = payload[first:ends[i]:ends[i]]
		n.resident[*ptr] = m
		first = ends[i]
		ranges = append(ranges, neuralRange{m.base, start + uint32(first/4), m.words})
	}
	n.used = slices.Insert(n.used, place, ranges...)
	return nil
}

func (r *Renderer) releaseNeural(m residentNeural) {
	if len(m.words) == 0 {
		return
	}
	if m.shared.bundled {
		if m.shared.remaining != 0 {
			return
		}
		m.base = m.shared.start
	}
	n := &r.neural
	i, _ := slices.BinarySearchFunc(n.used, m.base, func(span neuralRange, base uint32) int { return int(span.start) - int(base) })
	n.used = slices.Delete(n.used, i, i+1)
	if len(n.used) == 0 {
		r.Defer(n.atlas.Resource())
		n.neuralAtlas = neuralAtlas{}
		r.rt.gen++
	}
}
