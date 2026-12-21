package bake

import (
	"fmt"
	"math"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"

	"github.com/trogonengine/core/contracts/assets"
)

func (im *gltfImport) weights(p *gltf.Primitive, verts []vertex) error {
	j, jok := p.Attributes[gltf.JOINTS_0]
	w, wok := p.Attributes[gltf.WEIGHTS_0]
	if jok != wok {
		return corrupt("JOINTS_0 and WEIGHTS_0 must be paired")
	}
	if !jok {
		return nil
	}
	if _, extra := p.Attributes["JOINTS_1"]; extra {
		return fmt.Errorf("%w: over four skin influences", assets.ErrUnsupported)
	}
	ja, err := im.accessor(j, len(verts))
	if err != nil {
		return err
	}
	wa, err := im.accessor(w, len(verts))
	if err != nil {
		return err
	}
	if ja.Count != len(verts) || wa.Count != len(verts) || ja.Normalized {
		return corrupt("invalid skin accessors")
	}
	joints, err := modeler.ReadJoints(im.doc, ja, nil)
	if err != nil {
		return corrupt("JOINTS_0: %v", err)
	}
	weights, err := modeler.ReadWeights(im.doc, wa, nil)
	if err != nil {
		return corrupt("WEIGHTS_0: %v", err)
	}
	for i, v := range weights {
		var sum float64
		for _, f := range v {
			if !finite(f) || f < 0 {
				return corrupt("invalid weight")
			}
			sum += float64(f)
		}
		if sum == 0 {
			return corrupt("zero weight sum")
		}
		for k := range v {
			v[k] = float32(float64(v[k]) / sum)
		}
		verts[i].influence = assets.Influence{Joints: joints[i], Weights: v}
	}
	return nil
}

func (im *gltfImport) motion(m *assets.Model, nodes map[int]uint32) error {
	d := im.doc
	total := 0
	for i, n := range d.Nodes {
		node, ok := nodes[i]
		if !ok || n.Skin == nil {
			continue
		}
		si := *n.Skin
		if si < 0 || si >= len(d.Skins) || d.Skins[si] == nil || n.Mesh == nil {
			return corrupt("node %d invalid skin", i)
		}
		skin := d.Skins[si]
		if len(skin.Joints) == 0 || len(skin.Joints) > min(im.lim.MaxNodes, 65536) {
			return corrupt("invalid joint count")
		}
		b := assets.Binding{Node: node, Vertices: im.influences[*n.Mesh]}
		if len(b.Vertices) == 0 {
			return corrupt("node %d missing skin attributes", i)
		}
		total += len(b.Vertices) + len(skin.Joints)
		if total > im.lim.MaxVertices {
			return fmt.Errorf("%w: skin bindings", assets.ErrLimit)
		}
		var matrices [][4][4]float32
		if skin.InverseBindMatrices != nil {
			a, err := im.accessor(*skin.InverseBindMatrices, len(skin.Joints))
			if err != nil {
				return err
			}
			if a.Count != len(skin.Joints) {
				return corrupt("wrong inverse bind count")
			}
			matrices, err = modeler.ReadInverseBindMatrices(d, a, nil)
			if err != nil {
				return corrupt("inverse bind: %v", err)
			}
		}
		for j, id := range skin.Joints {
			index, ok := nodes[id]
			if !ok {
				return corrupt("unreachable joint %d", id)
			}
			b.Joints = append(b.Joints, index)
			mat := [16]float32{0: 1, 5: 1, 10: 1, 15: 1}
			if matrices != nil {
				// modeler returns row arrays. The renderer consumes column-major matrices.
				for row, v := range matrices[j] {
					for col, x := range v {
						mat[4*col+row] = x
					}
				}
				for k := 12; k < 15; k++ {
					mat[k] = float32(mul(float64(mat[k]), im.s.Scale))
				}
				if mat[3] != 0 || mat[7] != 0 || mat[11] != 0 || mat[15] != 1 {
					return corrupt("non-affine inverse bind %v", mat)
				}
			}
			b.InverseBind = append(b.InverseBind, mat)
		}
		m.Bindings = append(m.Bindings, b)
	}
	for i, a := range d.Animations {
		if err := im.ctx.Err(); err != nil {
			return err
		}
		if a == nil || len(a.Channels) == 0 || len(a.Channels) > im.lim.MaxGLTFElements || len(a.Samplers) > im.lim.MaxGLTFElements {
			return corrupt("animation %d invalid channels", i)
		}
		clip := assets.Animation{Name: a.Name, Duration: 1}
		if clip.Name == "" {
			clip.Name = fmt.Sprintf("clip/%d", i)
		}
		for _, ch := range a.Channels {
			if ch == nil || ch.Target.Node == nil || ch.Sampler < 0 || ch.Sampler >= len(a.Samplers) || a.Samplers[ch.Sampler] == nil {
				return corrupt("animation %d invalid target or sampler", i)
			}
			n, ok := nodes[*ch.Target.Node]
			if !ok {
				return corrupt("unreachable animation node %d", *ch.Target.Node)
			}
			if ch.Target.Path == gltf.TRSWeights {
				targets := len(m.Nodes[n].Morphs)
				if targets == 0 {
					im.warn(fmt.Sprintf("animation %q node %d", clip.Name, *ch.Target.Node), "animation %q: node %d has no morph targets; its weights are not baked", clip.Name, *ch.Target.Node)
					continue
				}
				tracks, last, err := im.weightTracks(a.Samplers[ch.Sampler], n, targets)
				if err != nil {
					return fmt.Errorf("animation %d: %w", i, err)
				}
				clip.Morphs = append(clip.Morphs, tracks...)
				clip.Duration = max(clip.Duration, uint16(math.Ceil(float64(last))))
				continue
			}
			track, err := im.channel(a.Samplers[ch.Sampler], ch.Target.Path, n)
			if err != nil {
				return fmt.Errorf("animation %d: %w", i, err)
			}
			clip.Channels = append(clip.Channels, track)
			clip.Duration = max(clip.Duration, uint16(math.Ceil(float64(track.Keys[len(track.Keys)-1].Tick))))
		}
		if len(clip.Channels)+len(clip.Morphs) > 0 {
			clip.Bounds = im.envelope(m, &clip)
			m.Animations = append(m.Animations, clip)
		}
	}
	return nil
}
