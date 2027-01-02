package scene3d

import (
	"errors"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type vertexWeights = [gfx.MaxActiveMorphs]float32

// WithVertexGraph builds a new geometry. Its rest attributes are shared
// with g. Existing skinning and morph animation keep their own inputs.
func (g *Geometry) WithVertexGraph(graph VertexGraph) (*Geometry, error) {
	if g == nil || len(g.vertices) == 0 || g.program != nil || g.subdivision != nil {
		return nil, errors.New("scene3d: vertex graphs require a mesh without subdivision or another graph")
	}
	if len(g.influences) > 0 || len(g.morphs) > 0 {
		graph.Direct = true
	}
	p, err := compileVertexGraph(graph)
	if err != nil {
		return nil, err
	}
	if p.direct {
		return &Geometry{vertices: g.vertices, indices: g.indices, primitive: g.primitive, colors: g.colors, uv1: g.uv1,
			authoredTangents: g.authoredTangents, program: p, morphs: g.morphs, attributes: g.attributes,
			influences: g.influences, morphBasis: g.morphBasis}, nil
	}
	count := len(g.vertices) / stride
	if count > 2_000_000/len(graph.Targets) {
		return nil, errors.New("scene3d: too many vertex graph deltas")
	}
	out := &Geometry{vertices: g.vertices, indices: g.indices, primitive: g.primitive, colors: g.colors, uv1: g.uv1,
		authoredTangents: g.primitive == TriangleList, program: p, morphs: make([]gfx.MorphTarget, len(graph.Targets))}
	ids := make([]uint32, count)
	for i := range out.morphs {
		out.morphs[i] = gfx.MorphTarget{Vertices: ids, Position: make([][3]float32, count)}
	}
	var values vertexValues
	for i := range count {
		ids[i] = uint32(i)
		if !p.evaluate(p.vertex, g.vertices[i*stride:], nil, &values) {
			return nil, errors.New("scene3d: non-finite vertex graph result")
		}
		for k, t := range graph.Targets {
			out.morphs[k].Position[i] = values[t.Offset].Vec3()
		}
	}
	if g.primitive == TriangleList {
		if err := out.vertexBasis(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Subtract the rest basis generated with the same topology. This preserves
// the authored normals at zero weight, including across UV seams.
func (g *Geometry) vertexBasis() error {
	count := len(g.vertices) / stride
	positions, baseNormals, uv := make([]Vec3, count), make([]Vec3, count), make([]Vec2, count)
	for i := range positions {
		positions[i] = g.point(uint32(i))
		uv[i] = Vec2(g.vertices[i*stride+6 : i*stride+8])
	}
	baseT, baseB := generateBasis(positions, baseNormals, uv, g.indices, true)
	for i := range positions {
		baseNormals[i], baseT[i], _ = orthogonalBasis(baseNormals[i], baseT[i], baseB[i])
	}
	normals := make([]Vec3, count)
	for k := range g.morphs {
		mt := &g.morphs[k]
		mt.Normal, mt.Tangent = make([][3]float32, count), make([][3]float32, count)
		for i := range positions {
			positions[i] = g.point(uint32(i)).Add(mt.Position[i])
			if !finite(positions[i].LenSqr()) {
				return errors.New("scene3d: vertex displacement exceeds range")
			}
		}
		clear(normals)
		tan, bitan := generateBasis(positions, normals, uv, g.indices, true)
		for i := range positions {
			n, t, _ := orthogonalBasis(normals[i], tan[i], bitan[i])
			if !finite(n.LenSqr() + t.LenSqr()) {
				return errors.New("scene3d: non-finite vertex basis")
			}
			mt.Normal[i], mt.Tangent[i] = n.Sub(baseNormals[i]), t.Sub(baseT[i])
		}
	}
	return nil
}
