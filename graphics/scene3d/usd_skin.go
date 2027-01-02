package scene3d

import (
	"errors"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/scene3d/internal/usd"
)

type usdInfluences struct {
	indices, weights usdAttr
	remap            []int
}

func (job *usdSkinJob) influenceSource(rig *usdRig) (usdInfluences, error) {
	var src usdInfluences
	for _, field := range []struct {
		prim *usd.Prim
		key  string
		attr *usdAttr
	}{
		{job.indices, "primvars:skel:jointIndices", &src.indices},
		{job.weights, "primvars:skel:jointWeights", &src.weights},
	} {
		v := field.prim.Fields[field.key]
		size := max(1, v.ElementSize)
		row := usdAttribute(field.prim, field.key, size)
		count := usdPointCount(job.prim)
		switch row.interp {
		case "constant", "":
			count = 1
			row.interp = "constant"
		case "vertex", "varying":
		default:
			return src, errors.New("expected constant or vertex skin influences")
		}
		if size > gfx.MaxPaletteJoints || len(v.Samples) > 0 || len(field.prim.Fields[field.key+":indices"].Samples) > 0 ||
			len(row.values) == 0 || len(row.values)%size != 0 || len(row.indices) == 0 && len(row.values)/size != count || len(row.indices) > 0 && len(row.indices) != count {
			return src, errors.New("invalid or time-varying skin influences")
		}
		*field.attr = row
	}
	if src.indices.width != src.weights.width || src.indices.interp != src.weights.interp {
		return src, errors.New("joint indices and weights have different layouts")
	}
	if job.order != nil {
		names := job.order.Fields["skel:joints"].Strings
		if len(names) == 0 || len(names) > gfx.MaxPaletteJoints {
			return src, errors.New("invalid skel:joints count")
		}
		if _, err := usdTokenOrder(names); err != nil {
			return src, err
		}
		for _, name := range names {
			joint, ok := rig.index[name]
			if !ok {
				return src, errors.New("unknown skel:joints entry")
			}
			src.remap = append(src.remap, joint)
		}
	} else {
		src.remap = make([]int, len(rig.joints))
		for i := range src.remap {
			src.remap[i] = i
		}
	}
	return src, nil
}

// Sum repeated indices before selecting the four strongest joints.
// Keep author order to break ties and normalize after truncation.
func (s *usdInfluences) at(point int) (gfx.Influence, error) {
	var out gfx.Influence
	i, err := s.indices.at(point, 0, 0)
	if err != nil {
		return out, err
	}
	j, err := s.weights.at(point, 0, 0)
	if err != nil {
		return out, err
	}
	n := s.indices.width
	var sums [gfx.MaxPaletteJoints]float32
	var order [gfx.MaxPaletteJoints]int
	count := 0
	for k := range n {
		index, err := usdIndex(s.indices.values[i*n+k], len(s.remap))
		if err != nil {
			return out, errors.New("skin joint index out of range")
		}
		w := float32(s.weights.values[j*n+k])
		if w < 0 {
			return out, errors.New("negative skin weight")
		}
		if w == 0 {
			continue
		}
		joint := s.remap[index]
		if sums[joint] == 0 {
			order[count] = joint
			count++
		}
		sums[joint] += w
	}
	for _, joint := range order[:count] {
		w, id := sums[joint], uint16(joint)
		for k := range out.Weights {
			if w > out.Weights[k] {
				copy(out.Weights[k+1:], out.Weights[k:])
				copy(out.Joints[k+1:], out.Joints[k:])
				out.Weights[k], out.Joints[k] = w, id
				break
			}
		}
	}
	sum := out.Weights[0] + out.Weights[1] + out.Weights[2] + out.Weights[3]
	if !finite(sum) || sum <= 0 {
		return out, errors.New("invalid skin weight sum")
	}
	for k := range out.Weights {
		out.Weights[k] /= sum
	}
	return out, nil
}

func (d *usdReader) deformParts(job usdSkinJob, rig *usdRig, shapes []usdShape) ([]*Geometry, error) {
	var influences usdInfluences
	if rig != nil {
		var err error
		influences, err = job.influenceSource(rig)
		if err != nil {
			return nil, err
		}
	}
	var result []*Geometry
	var controls *Geometry
	for _, part := range job.parts {
		src := part.g
		n := len(src.vertices) / stride
		d.skeletons.vertices += n
		if d.skeletons.vertices > 2000000 {
			return nil, errors.New("too many skinned vertices")
		}
		// Keep undeformed geometry independent of its bindings. The
		// slices of rest vertices and their attributes stay immutable.
		g := &Geometry{primitive: src.primitive, vertices: src.vertices, indices: src.indices, uv1: src.uv1, colors: src.colors, authoredTangents: src.authoredTangents}
		if part.surface != nil {
			if controls == nil {
				var source *usdInfluences
				if rig != nil {
					source = &influences
				}
				var err error
				controls, err = d.controlGeometry(part, source, shapes)
				if err != nil {
					return nil, err
				}
			}
			d.skeletons.work += part.surface.plan.Vertices
			if d.skeletons.work > 2000000 {
				return nil, errors.New("excessive skinned subdivision work")
			}
			g.subdivision = &subdivisionPose{part.surface, controls, part.points, part.normalIDs}
			g.attributes, g.morphBasis = src.attributes, src.morphBasis
			result = append(result, g)
			continue
		}
		if rig != nil {
			g.influences = make([]gfx.Influence, n)
			for i := range n {
				if i%4096 == 0 && d.ctx.Err() != nil {
					return nil, d.ctx.Err()
				}
				point := 0
				if len(part.points) > 0 {
					point = int(part.points[i])
				}
				influence, err := influences.at(point)
				if err != nil {
					return nil, err
				}
				g.influences[i] = influence
			}
		}
		if len(src.morphs)+len(shapes) > maxStoredMorphs {
			return nil, errors.New("too many combined shape and cache targets")
		}
		if src.attributes != nil {
			g.attributes = make([]attributeMorph, len(src.morphs)+len(shapes))
			copy(g.attributes, src.attributes)
		}
		g.morphs = append(g.morphs, src.morphs...)
		for _, shape := range shapes {
			d.skeletons.deltas += n
			if d.skeletons.deltas > 2000000 {
				return nil, errors.New("too many USD blend shape deltas")
			}
			target := shape.target(part.points)
			// Keep the same channels on all targets in a combined mesh.
			if len(src.morphs) > 0 {
				if src.morphs[0].Normal != nil && target.Normal == nil {
					target.Normal = make([][3]float32, n)
				}
				if src.morphs[0].Tangent != nil {
					target.Tangent = make([][3]float32, n)
				}
			}
			g.morphs = append(g.morphs, target)
		}
		result = append(result, g)
	}
	return result, nil
}
