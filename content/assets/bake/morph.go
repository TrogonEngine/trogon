package bake

import (
	"fmt"
	"math"
	"slices"
	"unicode/utf8"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// part is a triangle primitive as it went into a mesh.
type part struct {
	p     *gltf.Primitive
	index int
	base  int // of its vertices in the mesh
	verts []vertex
	// source is the primitive's vertex that each of verts is a copy of, or
	// nil if they are in the same order. Flat shading splits vertices.
	source []uint32
}

// morphInfo is what the model needs to know of a mesh's targets.
type morphInfo struct {
	targets []assets.NodeMorph
	reach   []float64 // the furthest a vertex moves at weight 1
}

// morphTargets bakes the targets of glTF mesh i, whose primitives are parts.
// Every primitive has the same targets in the same order (glTF 2.0 §3.7.2.2).
func (im *gltfImport) morphTargets(i int, m *gltf.Mesh, out *assets.Mesh, parts []part) error {
	n := len(parts[0].p.Targets)
	for _, p := range parts {
		if len(p.p.Targets) != n {
			return corrupt("mesh %q: primitive %d has %d morph targets, primitive %d has %d", out.Name, parts[0].index, n, p.index, len(p.p.Targets))
		}
	}
	if n == 0 {
		if len(m.Weights) > 0 {
			im.warn(fmt.Sprintf("mesh %q", out.Name), "mesh %q has morph weights but no morph targets; ignored", out.Name)
		}
		return nil
	}
	if n > im.lim.MaxMorphTargets {
		return fmt.Errorf("%w: mesh %q has %d morph targets (limit %d)", assets.ErrLimit, out.Name, n, im.lim.MaxMorphTargets)
	}
	names := im.targetNames(m, out.Name, n)
	info := morphInfo{reach: make([]float64, n)}
	for _, name := range names {
		info.targets = append(info.targets, assets.NodeMorph{Name: name})
	}
	if err := setWeights(info.targets, m.Weights); err != nil {
		return fmt.Errorf("mesh %q: %w", out.Name, err)
	}
	count := int(out.VertexCount)
	var deltas [3][][3]float32
	for a := range deltas {
		deltas[a] = make([][3]float32, count)
	}
	for k, t := range info.targets {
		if err := im.ctx.Err(); err != nil {
			return err
		}
		for _, d := range deltas {
			clear(d)
		}
		for _, p := range parts {
			if err := im.readTarget(p, k, deltas); err != nil {
				return fmt.Errorf("mesh %q primitive %d morph target %d %q: %w", out.Name, p.index, k, t.Name, err)
			}
		}
		mt, err := assets.NewMorphTarget(t.Name, t.Weight, deltas[0], deltas[1], deltas[2])
		if err != nil {
			return fmt.Errorf("mesh %q: %w", out.Name, err)
		}
		// Targets may share accessors, so this limit also holds for the
		// file as a whole.
		if im.deltas += len(mt.Vertices); im.deltas > im.lim.MaxMorphDeltas {
			return fmt.Errorf("%w: the file's morph targets move over %d vertices", assets.ErrLimit, im.lim.MaxMorphDeltas)
		}
		for _, d := range deltas[0] {
			info.reach[k] = max(info.reach[k], math.Sqrt(v64(d).dot(v64(d))))
		}
		out.Morphs = append(out.Morphs, mt)
	}
	im.morphs[i] = info
	return nil
}

// targetNames returns the names of a mesh's n targets. glTF has no field for
// them; exporters agree on extras.targetNames.
func (im *gltfImport) targetNames(m *gltf.Mesh, mesh string, n int) []string {
	var given []any
	if x, ok := m.Extras.(map[string]any); ok {
		given, _ = x["targetNames"].([]any)
	}
	if len(given) != n {
		im.warn(fmt.Sprintf("mesh %q", mesh), "mesh %q: extras.targetNames names %d of %d morph targets; the others are target/<i>", mesh, min(len(given), n), n)
	}
	names, used := make([]string, n), map[string]bool{}
	for i := range min(n, len(given)) {
		s, ok := given[i].(string)
		if !ok || s == "" || used[s] || len(s) > core.MaxTextLen || !utf8.ValidString(s) {
			im.warn(fmt.Sprintf("mesh %q target %d", mesh, i), "mesh %q: the name of morph target %d is missing, repeated or not valid; it is target/%d", mesh, i, i)
			continue
		}
		names[i], used[s] = s, true
	}
	for i := range names {
		if names[i] != "" {
			continue
		}
		s := fmt.Sprintf("target/%d", i)
		for used[s] {
			s += "'"
		}
		names[i], used[s] = s, true
	}
	return names
}

// setWeights sets the default weights a mesh or node gives its targets. No
// weights leave them as they are.
func setWeights(targets []assets.NodeMorph, weights []float64) error {
	if len(weights) == 0 {
		return nil
	}
	if len(weights) != len(targets) {
		return corrupt("%d weights for %d morph targets", len(weights), len(targets))
	}
	for i, w := range weights {
		if targets[i].Weight = float32(w); !finite(targets[i].Weight) {
			return corrupt("morph target %d %q has weight %v", i, targets[i].Name, w)
		}
	}
	return nil
}

// readTarget adds the position, normal and tangent deltas of target k of p.
func (im *gltfImport) readTarget(p part, k int, deltas [3][][3]float32) error {
	read := func(name string, dst [][3]float32, scale float64) error {
		a, ok := p.p.Targets[k][name]
		if !ok {
			return nil
		}
		n := im.doc.Accessors[p.p.Attributes[gltf.POSITION]].Count
		acr, err := im.accessor(a, n)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if acr.Count != n || acr.Type != gltf.AccessorVec3 {
			return corrupt("%s: want %d VEC3 deltas", name, n)
		}
		// Integer deltas are KHR_mesh_quantization's.
		src, err := im.vec3s(acr, name, func(d *gltf.Document, a *gltf.Accessor, _ [][3]float32) ([][3]float32, error) {
			data, err := modeler.ReadAccessor(d, a, nil)
			if err != nil {
				return nil, err
			}
			return data.([][3]float32), nil
		})
		if err != nil {
			return err
		}
		for i := range p.verts {
			v := i
			if p.source != nil {
				v = int(p.source[i])
			}
			d := src[v]
			for j, x := range d {
				if d[j] = float32(mul(float64(x), scale)); !finite(d[j]) {
					return corrupt("%s of vertex %d is %v", name, v, src[v])
				}
			}
			dst[p.base+i] = d
		}
		return nil
	}
	if err := read(gltf.POSITION, deltas[0], im.s.Scale); err != nil {
		return err
	}
	if p.source != nil {
		flatNormals(p, deltas[0], deltas[1])
		return nil
	}
	if err := read(gltf.NORMAL, deltas[1], 1); err != nil {
		return err
	}
	// Generated tangents follow the normal when the mesh is drawn.
	if _, ok := p.p.Attributes[gltf.TANGENT]; !ok {
		return nil
	}
	return read(gltf.TANGENT, deltas[2], 1)
}

// flatNormals gives a flat shaded primitive the change of each triangle's
// normal, as glTF asks: the file's own normal deltas do not apply to it.
func flatNormals(p part, position, normal [][3]float32) {
	for t := 0; t+2 < len(p.verts); t += 3 {
		var c [3]vec3
		moved := false
		for k := range c {
			d := position[p.base+t+k]
			moved = moved || d != [3]float32{}
			c[k] = v64(p.verts[t+k].p).add(v64(d))
		}
		n, ok := c[1].sub(c[0]).cross(c[2].sub(c[0])).normalize()
		if !moved || !ok {
			continue
		}
		for k := range c {
			normal[p.base+t+k] = v32(n.sub(v64(p.verts[t+k].n)))
		}
	}
}

// weightTracks bakes a weights channel: a track per target of the node, with
// only the keys that are not between two equal ones. It also returns the
// channel's last tick.
func (im *gltfImport) weightTracks(s *gltf.AnimationSampler, node uint32, targets int) ([]assets.MorphTrack, float32, error) {
	times, err := im.keyTimes(s)
	if err != nil {
		return nil, 0, err
	}
	cubic := s.Interpolation == gltf.InterpolationCubicSpline
	per := 1
	if cubic {
		per = 3
	}
	count := len(times) * per * targets
	if im.keys += len(times) * targets; count > im.lim.MaxVertices || im.keys > im.lim.MaxVertices {
		return nil, 0, fmt.Errorf("%w: animation keys", assets.ErrLimit)
	}
	values, err := im.scalars(s.Output, count)
	if err != nil {
		return nil, 0, fmt.Errorf("morph weights: %w", err)
	}
	tracks := make([]assets.MorphTrack, targets)
	for t := range tracks {
		tr := &tracks[t]
		tr.Node, tr.Target, tr.Step = node, uint32(t), s.Interpolation == gltf.InterpolationStep
		push := func(k assets.MorphKey) {
			if n := len(tr.Keys); n > 1 && tr.Keys[n-1].Weight == k.Weight && tr.Keys[n-2].Weight == k.Weight {
				tr.Keys[n-1].Tick = k.Tick
				return
			}
			tr.Keys = append(tr.Keys, k)
		}
		// The channel's values come key by key, and in a spline each key has
		// its incoming tangents, values and outgoing tangents.
		at := func(key, part int) float32 { return values[(key*per+part)*targets+t] }
		for i, secs := range times {
			if !cubic {
				push(assets.MorphKey{Tick: secs * 60, Weight: at(i, 0)})
				continue
			}
			key := assets.Keyframe{Tick: secs * 60, Value: [4]float32{at(i, 1)}}
			if i == 0 {
				push(assets.MorphKey{Tick: key.Tick, Weight: key.Value[0]})
				continue
			}
			prev := assets.Keyframe{Tick: times[i-1] * 60, Value: [4]float32{at(i-1, 1)}}
			curve := spline{a: prev.Value, b: key.Value, out: [4]float32{at(i-1, 2)}, in: [4]float32{at(i, 0)},
				dt: float64(secs) - float64(times[i-1]), start: prev.Tick, end: key.Tick}
			if err := curve.split(prev, key, 0, func(k assets.Keyframe) error {
				if im.keys++; im.keys > im.lim.MaxVertices {
					return fmt.Errorf("%w: animation keys", assets.ErrLimit)
				}
				push(assets.MorphKey{Tick: k.Tick, Weight: k.Value[0]})
				return nil
			}); err != nil {
				return nil, 0, err
			}
		}
		if len(tr.Keys) == 2 && tr.Keys[0].Weight == tr.Keys[1].Weight {
			tr.Keys = tr.Keys[:1]
		}
	}
	return tracks, times[len(times)-1] * 60, nil
}

// scalars reads n numbers, which may be normalised integers.
func (im *gltfImport) scalars(i, n int) ([]float32, error) {
	a, err := im.accessor(i, n)
	if err != nil {
		return nil, err
	}
	if a.Count != n || a.Type != gltf.AccessorScalar || !a.Normalized && a.ComponentType != gltf.ComponentFloat {
		return nil, corrupt("want %d float or normalised numbers, accessor %d has %d", n, i, a.Count)
	}
	data, err := modeler.ReadAccessor(im.doc, a, nil)
	if err != nil {
		return nil, corrupt("accessor %d: %v", i, err)
	}
	out := make([]float32, n)
	for j := range out {
		switch v := data.(type) {
		case []float32:
			out[j] = v[j]
		case []uint8:
			out[j] = float32(v[j]) / math.MaxUint8
		case []int8:
			out[j] = max(float32(v[j])/math.MaxInt8, -1)
		case []uint16:
			out[j] = float32(v[j]) / math.MaxUint16
		case []int16:
			out[j] = max(float32(v[j])/math.MaxInt16, -1)
		default:
			return nil, corrupt("accessor %d cannot hold normalised numbers", i)
		}
		if !finite(out[j]) {
			return nil, corrupt("accessor %d: number %d is not finite", i, j)
		}
	}
	return out, nil
}

// morphRadius is how far the targets can carry a node's mesh past its radius
// while the clip plays. Between keys, and while the clip fades, a weight
// stays within those it has at the keys and at rest.
func (im *gltfImport) morphRadius(node uint32, n *assets.ModelNode, a *assets.Animation) float64 {
	reach := im.reach[n.Mesh]
	if len(reach) == 0 {
		return 0
	}
	most := make([]float64, len(n.Morphs))
	for i, m := range n.Morphs {
		most[i] = math.Abs(float64(m.Weight))
	}
	for _, t := range a.Morphs {
		if t.Node != node {
			continue
		}
		for _, k := range t.Keys {
			most[t.Target] = max(most[t.Target], math.Abs(float64(k.Weight)))
		}
	}
	var r float64
	for i, w := range most {
		r += mul(w, reach[i])
	}
	return r
}

// nodeMorphs returns the targets a node's mesh has, with the node's weights.
func (im *gltfImport) nodeMorphs(node int, n *gltf.Node) ([]assets.NodeMorph, error) {
	t := slices.Clone(im.morphs[*n.Mesh].targets)
	if len(t) == 0 {
		return nil, nil
	}
	if err := setWeights(t, n.Weights); err != nil {
		return nil, fmt.Errorf("node %d: %w", node, err)
	}
	return t, nil
}
