package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// Keep material-dependent shadow draws on the original full vertex
// layout. Each counted list uses one material and one pipeline.
type sharedShadowKey struct {
	material gfx.MaterialID
	extra    bool
}

type sharedShadowList struct {
	group   gfx.BindGroupID
	batches []int
	count   uint32
}

func (s *shadowPack) collect(i int, b batch, mat *material, m *mesh) bool {
	if m.shared.size == 0 || b.casterSlot != 0 || b.count >= casterLanes || mat.glass != nil || mat.blend || mat.customVertex || mat.opacity != "" || (!mat.mask && mat.margin == 0) {
		return false
	}
	key := sharedShadowKey{b.material, m.extra}
	if s.byMaterial == nil {
		s.byMaterial = make(map[sharedShadowKey]int)
	}
	j, ok := s.byMaterial[key]
	if !ok {
		j = len(s.lists)
		s.byMaterial[key] = j
		if j == cap(s.lists) {
			s.lists = append(s.lists, sharedShadowList{})
		} else {
			s.lists = s.lists[:j+1]
		}
		list := &s.lists[j]
		*list = sharedShadowList{batches: list.batches[:0]}
		list.group = mat.group
	}
	list := &s.lists[j]
	if list.count+b.count > packedLanes {
		return false
	}
	list.count += b.count
	list.batches = append(list.batches, i)
	return true
}

func (s *shadowPack) materialLists(r *Renderer, room uint32) {
	s.bindings = s.bindings[:0]
	for _, list := range s.lists {
		b := r.depthBatches[list.batches[0]]
		mat, m, _ := r.batchObjects(b)
		// Keep sparse materials on the CPU to avoid an empty draw per light.
		if len(list.batches) >= 4 && uint32(len(s.headers)+len(s.records))+1+list.count <= room && uint64(r.gpuCasters.active)+uint64(len(s.headers)) < r.limits.MaxComputeWorkgroupsPerDimension {
			key := r.meshKey(m, mat.casterKey(false), b)
			if pipe, ok, _ := r.ready(key); ok {
				offset := uint32(len(s.records))
				for _, i := range list.batches {
					part := r.depthBatches[i]
					_, mesh, _ := r.batchObjects(part)
					index := batchRange(part, mesh)
					s.appendRecords(r, part, index.Count+part.extraIndices, index.First+mesh.shared.firstIndex, mesh.sharedBase())
				}
				arg := r.gpuCasters.active + offset + uint32(len(s.headers))
				s.headers = append(s.headers, gpuCasterBlock{Span: [4]uint32{offset, list.count, arg, 0}})
				s.bindings = append(s.bindings, casterBinding{pipe: pipe, group: list.group})
				continue
			}
		}
		for _, i := range list.batches {
			s.keep(i, r.depthBatches[i])
		}
	}
}
