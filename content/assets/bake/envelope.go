package bake

import (
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func meshRadius(box assets.AABB) float64 {
	var sum float64
	for i, x := range box.Min {
		a := max(math.Abs(float64(x)), math.Abs(float64(box.Max[i])))
		sum += a * a
	}
	return math.Sqrt(sum)
}

// Bound every interpolated pose, including extrema between ticks. A rotation
// preserves radius, an interpolated translation cannot exceed the larger
// endpoint norm, and a scale is bounded by its largest absolute component.
// Skin weights are convex, so the joint envelopes also cover the blend.
// Morph targets move a vertex before its joints do, at most by the sum of
// their reaches times their weights.
func (im *gltfImport) envelope(m *assets.Model, a *assets.Animation) assets.AABB {
	type extent struct{ offset, scale float64 }
	local := make([]extent, len(m.Nodes))
	include := func(e *extent, v []float32, position bool) {
		var sum float64
		for _, x := range v {
			f := float64(x)
			if position {
				sum += f * f
			} else {
				e.scale = max(e.scale, math.Abs(f))
			}
		}
		if position {
			e.offset = max(e.offset, math.Sqrt(sum))
		}
	}
	for i, node := range m.Nodes {
		include(&local[i], node.Translation[:], true)
		include(&local[i], node.Scale[:], false)
	}
	for _, ch := range a.Channels {
		if ch.Path == assets.Rotation {
			continue
		}
		for _, k := range ch.Keys {
			include(&local[ch.Node], k.Value[:3], ch.Path == assets.Translation)
		}
	}
	var r float64
	for i, n := range m.Nodes {
		e := &local[i]
		if n.Parent >= 0 {
			p := local[n.Parent]
			e.offset = p.offset + p.scale*e.offset
			e.scale *= p.scale
		}
		if !n.Mesh.IsZero() {
			r = max(r, e.offset+e.scale*(im.radii[n.Mesh]+im.morphRadius(uint32(i), &n, a)))
		}
	}
	for _, b := range m.Bindings {
		radius := im.radii[m.Nodes[b.Node].Mesh] + im.morphRadius(b.Node, &m.Nodes[b.Node], a)
		for j, n := range b.Joints {
			mat := b.InverseBind[j]
			var sum float64
			for row := range 3 {
				length := float64(0)
				for col := range 3 {
					v := float64(mat[4*col+row])
					length += v * v
				}
				v := math.Abs(float64(mat[12+row])) + math.Sqrt(length)*radius
				sum += v * v
			}
			r = max(r, local[n].offset+local[n].scale*math.Sqrt(sum))
		}
	}
	d := float32(r*1.00001 + 1e-5)
	return assets.AABB{Min: [3]float32{-d, -d, -d}, Max: [3]float32{d, d, d}}
}
