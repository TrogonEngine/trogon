package bake

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// weights reads a primitive's skin influences. A vertex keeps at most four
// (assets.Influence): with more sets than JOINTS_0 and WEIGHTS_0, the
// weights of each joint are summed, the four largest kept and renormalised
// to sum to one, and a warning counts the vertices that lost one.
func (im *gltfImport) weights(mesh string, prim int, p *gltf.Primitive, verts []vertex) error {
	n := 0 // sets of JOINTS_n and WEIGHTS_n
	for name := range p.Attributes {
		for _, prefix := range []string{"JOINTS_", "WEIGHTS_"} {
			if s, ok := strings.CutPrefix(name, prefix); ok {
				if k, err := strconv.Atoi(s); err == nil && k >= 0 && k < len(p.Attributes) {
					n = max(n, k+1)
				}
			}
		}
	}
	sets := make([][2]int, n) // JOINTS_n and WEIGHTS_n accessors
	for s := range sets {
		j, jok := p.Attributes[fmt.Sprintf("JOINTS_%d", s)]
		w, wok := p.Attributes[fmt.Sprintf("WEIGHTS_%d", s)]
		if !jok || !wok {
			return corrupt("JOINTS_%d and WEIGHTS_%d must be paired, and sets numbered from 0", s, s)
		}
		sets[s] = [2]int{j, w}
	}
	if len(sets) == 0 {
		return nil
	}
	joints := make([][][4]uint16, len(sets))
	weights := make([][][4]float32, len(sets))
	for s, set := range sets {
		ja, err := im.accessor(set[0], len(verts))
		if err != nil {
			return err
		}
		wa, err := im.accessor(set[1], len(verts))
		if err != nil {
			return err
		}
		if ja.Count != len(verts) || wa.Count != len(verts) || ja.Normalized {
			return corrupt("invalid skin accessors")
		}
		if joints[s], err = modeler.ReadJoints(im.doc, ja, nil); err != nil {
			return corrupt("JOINTS_%d: %v", s, err)
		}
		if weights[s], err = modeler.ReadWeights(im.doc, wa, nil); err != nil {
			return corrupt("WEIGHTS_%d: %v", s, err)
		}
	}
	if len(sets) == 1 {
		for i, v := range weights[0] {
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
			verts[i].influence = assets.Influence{Joints: joints[0][i], Weights: v}
		}
		return nil
	}
	type pair struct {
		joint  uint16
		weight float64
	}
	all := make([]pair, 0, 4*len(sets))
	dropped := 0
	for i := range verts {
		all = all[:0]
		var sum float64
		for s := range sets {
			for k, f := range weights[s][i] {
				if !finite(f) || f < 0 {
					return corrupt("invalid weight")
				}
				sum += float64(f)
				if f == 0 {
					continue
				}
				j := joints[s][i][k]
				if at := slices.IndexFunc(all, func(p pair) bool { return p.joint == j }); at >= 0 {
					all[at].weight += float64(f)
				} else {
					all = append(all, pair{j, float64(f)})
				}
			}
		}
		if sum == 0 {
			return corrupt("zero weight sum")
		}
		// Largest first; equal weights keep the order of the sets.
		slices.SortStableFunc(all, func(a, b pair) int { return cmp.Compare(b.weight, a.weight) })
		if len(all) > 4 {
			all = all[:4]
			dropped++
		}
		var kept float64
		for _, p := range all {
			kept += p.weight
		}
		var in assets.Influence
		for k, p := range all {
			in.Joints[k] = p.joint
			in.Weights[k] = float32(p.weight / kept)
		}
		verts[i].influence = in
	}
	if dropped > 0 {
		im.warn(fmt.Sprintf("mesh %q primitive %d", mesh, prim), "mesh %q primitive %d: %d vertices have over four skin influences; the four largest kept and renormalised", mesh, prim, dropped)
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
			a, err := im.accessor(*skin.InverseBindMatrices, min(im.lim.MaxNodes, 65536))
			if err != nil {
				return err
			}
			if a.Count < len(skin.Joints) { // more are allowed, and unused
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
			if ch == nil || ch.Sampler < 0 || ch.Sampler >= len(a.Samplers) || a.Samplers[ch.Sampler] == nil {
				return corrupt("animation %d invalid target or sampler", i)
			}
			if ch.Target.Node == nil { // left to an extension
				im.warn(fmt.Sprintf("animation %q", clip.Name), "animation %q: a channel targets no node; not baked", clip.Name)
				continue
			}
			n, ok := nodes[*ch.Target.Node]
			if !ok {
				if *ch.Target.Node < 0 || *ch.Target.Node >= len(d.Nodes) {
					return corrupt("animation %d targets node %d of %d", i, *ch.Target.Node, len(d.Nodes))
				}
				im.warn(fmt.Sprintf("animation %q node %d", clip.Name, *ch.Target.Node), "animation %q: node %d is not in the baked scene; its channels are not baked", clip.Name, *ch.Target.Node)
				continue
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
