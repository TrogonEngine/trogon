package scene3d

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// Even with both extra attributes, an expanded vertex buffer stays at or
// below 18 MiB. Indices refer to the same source arrays in every chunk.
// This limits temporary upload memory for dense scans, especially on Wasm.
const primitivesPerUpload = 65536

func (g *Geometry) splitPrimitives() {
	end := g.Lines() + g.Points()
	indices, mode := g.indices, g.primitive
	if mode == LineLoop {
		indices = append(indices[:len(indices):len(indices)], indices[0])
		mode = LineStrip
	}
	for start := 0; start < end; start += primitivesPerUpload {
		stop := min(start+primitivesPerUpload, end)
		a, b := start, stop
		switch mode {
		case LineList:
			a, b = a*2, b*2
		case LineStrip:
			b++
		}
		chunk := &Geometry{
			primitive: mode, indices: indices[a:b], vertices: g.vertices, colors: g.colors, uv1: g.uv1, continuation: start > 0,
		}
		if g.expandTargets() {
			chunk.morphs, chunk.attributes, chunk.influences = g.morphs, g.attributes, g.influences
		}
		g.chunks = append(g.chunks, chunk)
	}
}

func (g *Geometry) overflow(weights []float32) bool {
	if len(g.morphs) <= gfx.MaxActiveMorphs {
		return false
	}
	count := 0
	for _, w := range weights[:min(len(weights), len(g.morphs))] {
		if w != 0 && finite(w) {
			count++
			if count > gfx.MaxActiveMorphs {
				return true
			}
		}
	}
	return false
}

// Keep source geometry intact for picking and export. Deform each source
// vertex once before expanding strokes or regenerating a tangent basis.
func (s *Scene) renderItems(fn func(drawItem, *Geometry)) {
	s.renderVertexItems(nil, fn)
}

func (s *Scene) renderVertexItems(supports func(drawItem) bool, fn func(drawItem, *Geometry)) {
	s.animatedShaders = false
	s.drawables(func(d drawItem) {
		if !s.animatedShaders && (d.mat.Graph.Animated() || d.geometry.program != nil && d.geometry.program.animated) {
			s.animatedShaders = true
		}
		g := d.geometry
		// A glTF mesh can be used by both a skinned and a rigid node.
		// Keep a distinct upload for each layout, sharing the source arrays.
		if len(g.influences) > 0 && d.object.skin == nil {
			g.rigidOnce.Do(func() {
				g.rigid = &Geometry{primitive: g.primitive, vertices: g.vertices, indices: g.indices, uv1: g.uv1, colors: g.colors,
					authoredTangents: g.authoredTangents, morphs: g.morphs, attributes: g.attributes, morphBasis: g.morphBasis, program: g.program}
			})
			g = g.rigid
			d.geometry = g
		}
		// A dense blend must keep every target. Keep the fallback upload
		// separate from the immutable GPU base, including when another
		// instance of the same mesh still uses its GPU morph targets.
		overflow := g.subdivision != nil || g.overflow(d.object.Weights)
		if p := g.program; p != nil && p.direct {
			overflow = overflow || g.primitive != TriangleList || g.cpuTriangles() || p.graph.Margin == 0 || supports == nil || !supports(d) || d.object.skin != nil && d.object.skin.dual != nil
		}
		if sk := d.object.skin; !overflow && sk != nil && sk.dual != nil {
			if upload := sk.prepareDual(); upload != nil {
				g = upload
				d.geometry = g
			} else {
				overflow = true
			}
		}
		if overflow {
			g.staticOnce.Do(func() {
				g.staticMesh = &Geometry{primitive: g.primitive, vertices: g.vertices, indices: g.indices, uv1: g.uv1, colors: g.colors, authoredTangents: g.authoredTangents}
			})
			g = g.staticMesh
			d.geometry = g
		}
		if !overflow && g.primitive == TriangleList && !g.cpuTriangles() {
			fn(d, nil)
			return
		}
		var posed *Geometry
		if d.object.deformable() && !g.expandTargets() {
			posed = s.cpuPose(d.object)
		}
		if g.Points()+g.Lines() <= primitivesPerUpload {
			fn(d, posed)
			return
		}
		g.chunkOnce.Do(g.splitPrimitives)
		if posed != nil {
			posed.chunkOnce.Do(posed.splitPrimitives)
		}
		for i, chunk := range g.chunks {
			d.geometry = chunk
			var pose *Geometry
			if posed != nil {
				pose = posed.chunks[i]
			}
			fn(d, pose)
		}
	})
	_ = s.poses.sweep(func(*Geometry) error { return nil })
}
