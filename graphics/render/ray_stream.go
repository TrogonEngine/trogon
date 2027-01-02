package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// A live mesh keeps its index topology. The simulation owns the packed
// vertex data, which is immutable from a successful update to the next one.
type rayStream struct {
	*liveGeometry
	decoded  uint64
	cloth    gfx.BufferID
	vertices []byte
}
type rayStreamInstance struct {
	index    int
	revision uint64
}

func (s *rtScene) registerStream(id gfx.MeshID, source *gfx.MeshData, live *liveGeometry, r *Renderer) {
	if s.streams == nil {
		s.streams = make(map[gfx.MeshID]*rayStream)
	}
	s.streams[id] = &rayStream{liveGeometry: live}
	// The initial geometry is immutable and already owned by the renderer.
	s.bvh.add(bvhJob{id: id, m: source, live: true}, r.log)
}

func (v *rayStream) pose(r *Renderer, d *rtDeform, gpu bool) (uint64, error) {
	if v == nil {
		return 0, nil
	}
	if !gpu && v.decoded != v.revision {
		packed := v.host()
		// A compute cloth has no CPU simulation. Read its submitted draw
		// buffer once per changed pose, only on the portable ray path.
		if v.cloth != 0 {
			reader, ok := r.dev.(gfx.BufferReader)
			if !ok {
				return 0, gfx.ErrUnsupported
			}
			if len(v.vertices) != len(packed) {
				v.vertices = make([]byte, len(packed))
			}
			if err := reader.ReadBuffer(v.cloth, 0, v.vertices); err != nil {
				return 0, err
			}
			packed = v.vertices
		}
		for i := range d.vertices {
			data := packed[i*meshVertexStride:]
			d.vertices[i] = rtVertex{pos: readStreamVec(data), normal: readStreamVec(data[12:])}
		}
		v.decoded = v.revision
	}
	return v.revision, nil
}
