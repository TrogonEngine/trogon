package render

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/neuraltexture"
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
// and chain lengths. Count the packed row padding in each texture.
func (r *Renderer) planNeuralMaterial(data NeuralMaterial) ([5]neuralChannel, int, error) {
	var maps [5]neuralChannel
	levels := 0
	for i, p := range [][]byte{data.BaseColor, data.MetallicRoughness, data.Normal, data.Occlusion, data.Emissive} {
		if p == nil {
			continue
		}
		d, err := neuraltexture.Open(p)
		if err != nil {
			return maps, 0, fmt.Errorf("render: neural channel %d: %w", i, err)
		}
		if i >= 1 && i <= 3 && d.Format().IsSRGB() {
			return maps, 0, fmt.Errorf("render: neural channel %d requires linear data", i)
		}
		maps[i].d = d
		levels = max(levels, d.Levels())
	}
	if levels == 0 {
		return maps, 0, fmt.Errorf("render: empty neural material")
	}
	for drop := 0; drop < levels; drop++ {
		var bytes, logical uint64
		for i, c := range maps {
			if c.d == nil {
				continue
			}
			t, err := r.chooseNeuralTailFrom(c.d, min(drop, c.d.Levels()-1))
			if err != nil {
				return maps, 0, err
			}
			maps[i].tail = t
			bytes += t.bytes
			logical += uint64(len(t.prefix) + len(t.blocks))
		}
		if logical <= r.cullLimit() && bytes <= uint64(math.MaxInt) && bytes/4 <= math.MaxUint32 && bytes <= r.StreamingHeadroom() {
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
		id, e := r.wordTexture(label, t.prefix, t.blocks)
		if e != nil {
			err = e
			break
		}
		*slots[i] = id
		shared.remaining++
		entry := residentNeural{slot: i, shared: shared, alpha: i == 0 && t.first <= m.d.LastAlphaLevel()}
		if !r.cfg.DisableRayTracing {
			entry.ray = append(append(make([]byte, 0, len(t.prefix)+len(t.blocks)), t.prefix...), t.blocks...)
		}
		r.neural.resident[id] = entry
		if i == 0 || i == 1 || i == 4 {
			if err = r.neuralGI(id, m); err != nil {
				break
			}
		}
		dropped += uint64(t.first) + uint64(m.d.OmittedMips())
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
