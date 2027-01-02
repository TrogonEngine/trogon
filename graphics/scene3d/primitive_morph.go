package scene3d

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// Expanding a heavily reused point or segment can amplify a tiny indexed
// source many times. Bound the expanded channels across the entire mesh.
func (g *Geometry) expandTargets() bool {
	if g.primitive == TriangleList {
		return false
	}
	for _, mt := range g.morphs {
		if len(mt.Vertices) != len(g.vertices)/stride {
			return false
		}
	}
	planes := 0
	for i, mt := range g.morphs {
		if len(mt.Position) > 0 {
			planes++
			if g.primitive != PointList {
				planes++
			}
		}
		if len(g.attributes) > 0 {
			a := &g.attributes[i]
			if a.uv[0] != nil || a.uv[1] != nil {
				planes++
			}
			if a.color != nil {
				planes++
			}
		}
	}
	if planes == 0 {
		return len(g.influences) > 0
	}
	return g.Lines()+g.Points() <= maxDeformTexels/4/planes
}

func (g *Geometry) pairedSkin() bool {
	return g.primitive != TriangleList && g.primitive != PointList && len(g.influences) > 0
}

// Expand the skin in drawBuffers order. The native renderer packs joint
// pairs during upload. WebGL sends its Uint16 attributes directly.
func (g *Geometry) uploadSkin(packPairs bool) []gfx.Influence {
	if g.primitive == TriangleList || len(g.influences) == 0 {
		return g.influences
	}
	count := g.Points() + g.Lines()
	skin := make([]gfx.Influence, 4*count)
	for i := range count {
		ids := g.corners(i)
		for j, id := range ids {
			inf := g.influences[id]
			if packPairs && g.pairedSkin() {
				inf.Joints = gfx.LineJointPairs(inf.Joints, g.influences[ids[j^1]].Joints, j&1 != 0)
			}
			skin[4*i+j] = inf
		}
	}
	return skin
}

// Match drawBuffers' corner order. Only the upload needs these arrays.
// The normal slot tracks the other endpoint for skinned lines and the
// endpoint difference for rigid lines. Screen-space corners stay fixed.
func (g *Geometry) uploadTargets() ([]gfx.MorphTarget, []attributeMorph) {
	if g.primitive == TriangleList || len(g.morphs) == 0 {
		return g.morphs, g.attributes
	}
	count := 4 * (g.Lines() + g.Points())
	vertices := make([]uint32, count)
	for i := range vertices {
		vertices[i] = uint32(i)
	}
	targets := make([]gfx.MorphTarget, len(g.morphs))
	attrs := make([]attributeMorph, len(g.attributes))
	for k, src := range g.morphs {
		dst := &targets[k]
		dst.Vertices = vertices
		if len(src.Position) != 0 {
			dst.Position = make([][3]float32, count)
			if g.primitive != PointList {
				dst.Normal = make([][3]float32, count)
			}
		}
		if len(attrs) > 0 {
			for set, uv := range g.attributes[k].uv {
				if uv != nil {
					attrs[k].uv[set] = make([][2]float32, count)
				}
			}
			if g.attributes[k].color != nil {
				attrs[k].color = make([][4]float32, count)
			}
		}
		for i := range count / 4 {
			ids := g.corners(i)
			for j, id := range ids {
				v := 4*i + j
				if dst.Position != nil {
					dst.Position[v] = src.Position[id]
				}
				if dst.Normal != nil {
					if g.pairedSkin() {
						dst.Normal[v] = src.Position[ids[j^1]]
					} else {
						dst.Normal[v] = Vec3(src.Position[ids[1]]).Sub(Vec3(src.Position[ids[0]]))
					}
				}
				if len(attrs) > 0 {
					for set, uv := range attrs[k].uv {
						if uv != nil {
							uv[v] = g.attributes[k].uv[set][id]
						}
					}
					if attrs[k].color != nil {
						attrs[k].color[v] = g.attributes[k].color[id]
					}
				}
			}
		}
	}
	return targets, attrs
}
