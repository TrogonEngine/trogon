package scene3d

import (
	"iter"

	"github.com/trogonengine/trogon/content/assets/bake/gi"
	"github.com/trogonengine/trogon/content/assets/bake/meshopt"
)

// AutoLOD generates progressively simpler meshes, switching at firstDistance
// and twice as far for each following level. The returned slice can be shared
// by all objects using this geometry. Deforming meshes keep their full detail.
func (g *Geometry) AutoLOD(firstDistance float32, minTriangles, maxLevels int) []LOD {
	if firstDistance <= 0 || !finite(firstDistance) || maxLevels <= 1 || len(g.influences) > 0 || len(g.morphs) > 0 || g.Triangles() < 2 {
		return nil
	}
	chain := meshopt.LODChain(g.vertices, stride, g.indices, max(1, minTriangles), maxLevels)
	levels := make([]LOD, 0, len(chain)-1)
	for _, l := range chain[1:] {
		next := &Geometry{vertices: g.vertices, indices: l.Indices, colors: g.colors, uv1: g.uv1, authoredTangents: g.authoredTangents}
		levels = append(levels, LOD{firstDistance, next})
		firstDistance *= 2
	}
	return levels
}

func (g *Geometry) buildTree() {
	points := make([][3]float32, len(g.vertices)/stride)
	faces := make([][3]uint32, g.Triangles())
	for i := range points {
		points[i] = g.point(uint32(i))
	}
	for i := range faces {
		faces[i] = [3]uint32(g.indices[3*i:])
	}
	g.tree = gi.BuildBVH(points, faces)
}

// Transform the ray into object space without normalizing. The ray parameter
// remains a world distance even under nonuniform scaling.
func (g *Geometry) candidates(d drawItem, origin, dir Vec3, best *float32) iter.Seq[int] {
	return func(yield func(int) bool) {
		if g.Triangles() < 128 || d.object.deformable() || d.transform.Det() == 0 {
			for i := 0; i < len(g.indices); i += 3 {
				if !yield(i) {
					return
				}
			}
			return
		}
		g.treeOnce.Do(g.buildTree)
		inv := d.transform.Inv()
		o := inv.Mul4x1(origin.Vec4(1)).Vec3()
		v := inv.Mul4x1(dir.Vec4(0)).Vec3()
		var visit func(uint32) bool
		visit = func(i uint32) bool {
			node := g.tree.Nodes[i]
			if !rayBox(o, v, node.Min, node.Max, *best) {
				return true
			}
			j := node.LeftOrFirst
			if node.Count == 0 {
				return visit(j) && visit(j+1)
			}
			for _, f := range g.tree.Order[j : j+node.Count] {
				if !yield(3 * int(f)) {
					return false
				}
			}
			return true
		}
		visit(0)
	}
}
