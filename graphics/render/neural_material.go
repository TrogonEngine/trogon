package render

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

// NeuralMaterial contains independent neuraltexture.Compress payloads.
// Omit any slot to use a conventional texture or the material default.
type NeuralMaterial struct {
	BaseColor, MetallicRoughness, Normal, Occlusion, Emissive []byte
}

// Bits 5–9 select the slots containing compressed model words.
func (n *neuralPipelines) maps(t gfx.MaterialTextures) (uint32, error) {
	var active *neuralSet
	var flags uint32
	for slot, id := range []gfx.TextureID{t.BaseColor, t.MetallicRoughness, t.Normal, t.Occlusion, t.Emissive} {
		m, ok := n.resident[id]
		if !ok {
			continue
		}
		if slot != m.slot || active != nil && active != m.shared {
			return 0, fmt.Errorf("render: use one neural material set with matching texture slots")
		}
		active = m.shared
		flags |= 32 << slot
	}
	return flags, nil
}

type neuralChannel struct {
	d    *neuraltexture.Decoder
	tail neuralTail
}

// Choose a common mip drop while allowing different source dimensions
// and chain lengths. A free region inside an existing atlas costs only
// the new handle. Check the actual allocation after choosing all tails.
func (r *Renderer) planNeuralMaterial(data NeuralMaterial) ([5]neuralChannel, int, error) {
	var maps [5]neuralChannel
	levels, count := 0, 0
	for i, p := range [][]byte{data.BaseColor, data.MetallicRoughness, data.Normal, data.Occlusion, data.Emissive} {
		if p == nil {
			continue
		}
		d, err := neuraltexture.Open(p)
		if err != nil {
			return maps, 0, fmt.Errorf("render: neural channel %d: %w", i, err)
		}
		if d.Format() == gfx.FormatRGBA16Float && i != 4 {
			return maps, 0, fmt.Errorf("render: HDR neural maps require the emissive slot")
		}
		if i >= 1 && i <= 3 && d.Format().IsSRGB() {
			return maps, 0, fmt.Errorf("render: neural channel %d requires linear data", i)
		}
		maps[i].d = d
		count++
		levels = max(levels, d.Levels())
	}
	if levels == 0 {
		return maps, 0, fmt.Errorf("render: empty neural material")
	}
	limit := r.StreamingHeadroom()
	if !r.cfg.DisableRayTracing {
		limit = math.MaxUint64
	}
	for drop := 0; drop < levels; drop++ {
		var bytes, logical uint64
		for i, c := range maps {
			if c.d == nil {
				continue
			}
			t, err := r.neuralTailWithin(c.d, min(drop, c.d.Levels()-1), limit)
			if err != nil {
				return maps, 0, err
			}
			maps[i].tail = t
			bytes += t.bytes
			logical += uint64(len(t.prefix) + len(t.blocks))
		}
		if logical > r.cullLimit() || logical > math.MaxUint32 {
			continue
		}
		if !r.cfg.DisableRayTracing {
			_, base := r.neural.gap(uint32(logical / 4))
			need := uint64(base)*4 + logical
			bytes = uint64(count) * 4 // per-slot resource identities
			if need > uint64(r.neural.width)*uint64(r.neural.height)*4 {
				w, h := wordExtent(need, r.limits.MaxTextureDimension2D)
				if w == 0 {
					continue
				}
				bytes += w * h * 4
			}
		}
		if bytes <= uint64(math.MaxInt) && bytes/4 <= math.MaxUint32 && bytes <= r.StreamingHeadroom() {
			return maps, int(bytes), nil
		}
	}
	return maps, 0, fmt.Errorf("render: neural material exceeds memory or binding limits: %w", gfx.ErrUnsupported)
}

// UploadNeuralMaterial keeps up to five models as packed word textures.
// Destroy each returned nonzero texture after its last material.
// A material can mix any subset of this set with ordinary texture handles.
func (r *Renderer) UploadNeuralMaterial(label string, data NeuralMaterial) (gfx.MaterialTextures, error) {
	var textures gfx.MaterialTextures
	if err := r.optionAllowed("resident neural materials"); err != nil {
		return textures, err
	}
	if !r.dev.Caps().Backend.DesktopCompute() {
		return textures, gfx.ErrUnsupported
	}
	maps, _, err := r.planNeuralMaterial(data)
	if err != nil {
		return textures, err
	}
	if err = r.registerNeuralMaterial(); err != nil {
		return textures, err
	}
	shared := &neuralSet{}
	slots := []*gfx.TextureID{&textures.BaseColor, &textures.MetallicRoughness, &textures.Normal, &textures.Occlusion, &textures.Emissive}
	if r.neural.resident == nil {
		r.neural.resident = make(map[gfx.TextureID]residentNeural)
	}
	var dropped uint64
	for i, m := range maps {
		if m.d == nil {
			continue
		}
		t := m.tail
		var id gfx.TextureID
		var e error
		if r.cfg.DisableRayTracing {
			id, e = r.wordTexture(label, t.prefix, t.blocks)
		} else {
			// Keep a real generational device handle for each logical
			// map without allocating a second copy of its payload.
			id, e = r.wordTexture(label+".slot", []byte{byte(i), 0, 0, 0})
		}
		if e != nil {
			err = e
			break
		}
		*slots[i] = id
		shared.remaining++
		entry := residentNeural{slot: i, shared: shared, alpha: i == 0 && t.first <= m.d.LastAlphaLevel()}
		r.neural.resident[id] = entry
		if i == 0 || i == 1 || i == 4 {
			if err = r.neuralGI(id, m); err != nil {
				break
			}
		}
		dropped += uint64(t.first) + uint64(m.d.OmittedMips())
	}
	if err == nil && !r.cfg.DisableRayTracing {
		err = r.installNeuralSet(slots, maps)
	}
	if err != nil {
		for _, id := range slots {
			if *id != 0 {
				_ = r.DestroyTexture(*id)
			}
		}
		return gfx.MaterialTextures{}, err
	}
	r.stats.Memory.DroppedMips += dropped
	return textures, nil
}
