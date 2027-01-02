package render

import (
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

type neuralMember struct{ slot, offset int }

// The members of a bundle share a physical range and can be destroyed in
// any order. The last member releases the range, including shared features.
func (r *Renderer) neuralBundle(label string, data []byte, members []neuralMember, channel func(int) ([]byte, error)) ([]gfx.TextureID, error) {
	if err := r.optionAllowed("neural bundle"); err != nil {
		return nil, err
	}
	if !r.dev.Caps().Backend.DesktopCompute() || uint64(len(data)) > r.cullLimit() || uint64(len(data)) > 0xffffffff {
		return nil, gfx.ErrUnsupported
	}
	if err := r.registerNeuralMaterial(); err != nil {
		return nil, err
	}
	n := &r.neural
	if n.resident == nil {
		n.resident = make(map[gfx.TextureID]residentNeural)
	}
	set := &neuralSet{bundled: true}
	ids := make([]gfx.TextureID, 0, len(members))
	installed := false
	defer func() {
		if installed {
			return
		}
		for _, id := range ids {
			_ = r.DestroyTexture(id)
		}
	}()
	for i, m := range members {
		id, err := r.wordTexture(label+".slot", []byte{byte(m.slot), 0, 0, 0})
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
		set.remaining++
		n.resident[id] = residentNeural{slot: m.slot, shared: set, alpha: m.slot == 0}
		if r.autoGI.src.Textures != nil && (m.slot == 0 || m.slot == 1 || m.slot == 4) {
			payload, e := channel(i)
			if e != nil {
				return nil, e
			}
			d, e := neuraltexture.Open(payload)
			if e != nil {
				return nil, e
			}
			if e = r.neuralGI(id, neuralChannel{d: d}); e != nil {
				return nil, e
			}
		}
	}
	size := uint32(len(data) / 4)
	place, start := n.gap(size)
	if err := r.writeNeuralAtlas(start, data); err != nil {
		return nil, err
	}
	set.start = start
	words := slices.Clone(data)
	n.used = slices.Insert(n.used, place, neuralRange{start, start + size, words})
	for i, id := range ids {
		entry := n.resident[id]
		offset := members[i].offset
		entry.base = start + uint32(offset/4)
		entry.words = words[offset : offset+20 : offset+20]
		n.resident[id] = entry
	}
	installed = true
	return ids, nil
}

// UploadNeuralJoint keeps all four aligned maps from neuraltexture.CompressJoint
// in one range. Destroy each returned texture after its last material.
func (r *Renderer) UploadNeuralJoint(label string, data []byte) (gfx.MaterialTextures, error) {
	j, err := neuraltexture.OpenJoint(data)
	if err != nil {
		return gfx.MaterialTextures{}, err
	}
	var members []neuralMember
	for slot, offset := range j.Headers() {
		members = append(members, neuralMember{slot, offset})
	}
	ids, err := r.neuralBundle(label, data, members, j.Channel)
	if err != nil {
		return gfx.MaterialTextures{}, err
	}
	return gfx.MaterialTextures{BaseColor: ids[0], MetallicRoughness: ids[1], Normal: ids[2], Occlusion: ids[3]}, nil
}

// UploadNeuralShared loads one decoder and many base colour maps created
// by neuraltexture.CompressShared. Release handles in any order.
func (r *Renderer) UploadNeuralShared(label string, data []byte) ([]gfx.TextureID, error) {
	s, err := neuraltexture.OpenShared(data)
	if err != nil {
		return nil, err
	}
	packed, offsets := s.Packed()
	members := make([]neuralMember, len(offsets))
	for i, offset := range offsets {
		members[i].offset = offset
	}
	return r.neuralBundle(label, packed, members, s.Channel)
}
