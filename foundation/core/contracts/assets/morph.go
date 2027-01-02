package assets

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// ChunkMorphs holds the morph targets of a mesh, and a model's target names,
// default weights and weight tracks. Assets without any have no such chunk.
var ChunkMorphs = TagOf("MRPH")

// morphSteps is the largest quantised delta component.
const morphSteps = 32767

// MorphDeltas are the changes of one vertex attribute, one per moving vertex
// of a [MorphTarget]. A component is Q * Scale / 32767, where Scale is the
// largest component of any of them, so each is within Scale/65534 of its
// source. No Q means the attribute does not change.
type MorphDeltas struct {
	Scale float32
	Q     [][3]int16
}

// At returns delta i.
func (d *MorphDeltas) At(i int) (v [3]float32) {
	for j, q := range d.Q[i] {
		v[j] = float32(float64(q) * float64(d.Scale) / morphSteps)
	}
	return v
}

// MorphTarget is one shape a mesh can be blended towards: at weight w every
// vertex moves by w times its delta. Only vertices that move are stored.
type MorphTarget struct {
	Name     string
	Weight   float32  // what the mesh has unless something sets another
	Vertices []uint32 // the vertices that move, ascending
	// Position, Normal and Tangent have one delta per entry of Vertices, or
	// none. The tangent's w, its bitangent sign, never changes.
	Position, Normal, Tangent MorphDeltas
}

func (t *MorphTarget) deltas() [3]*MorphDeltas {
	return [3]*MorphDeltas{&t.Position, &t.Normal, &t.Tangent}
}

// NewMorphTarget quantises deltas given per mesh vertex; nil slices mean no
// change. Vertices whose deltas all round to zero are left out. The slices
// that are not nil must have the same length and finite values.
func NewMorphTarget(name string, weight float32, position, normal, tangent [][3]float32) (MorphTarget, error) {
	t := MorphTarget{Name: name, Weight: weight}
	if !finiteMotion(weight) {
		return t, fmt.Errorf("%w: morph target %q has weight %v", ErrCorrupt, name, weight)
	}
	src, dst := [3][][3]float32{position, normal, tangent}, t.deltas()
	n := 0
	for a, values := range src {
		n = max(n, len(values))
		for v, d := range values {
			if !finiteMotion(d[:]...) {
				return t, fmt.Errorf("%w: morph target %q: vertex %d moves by %v", ErrCorrupt, name, v, d)
			}
			for _, x := range d {
				dst[a].Scale = max(dst[a].Scale, x, -x)
			}
		}
	}
	for a, values := range src {
		if len(values) != 0 && len(values) != n {
			return t, fmt.Errorf("%w: morph target %q has deltas for %d and for %d vertices", ErrCorrupt, name, len(values), n)
		}
		if dst[a].Scale == 0 {
			src[a] = nil
		}
	}
	for v := range n {
		var q [3][3]int16
		for a, values := range src {
			if values != nil {
				q[a] = quantise(values[v], dst[a].Scale)
			}
		}
		if q == ([3][3]int16{}) {
			continue
		}
		t.Vertices = append(t.Vertices, uint32(v))
		for a, values := range src {
			if values != nil {
				dst[a].Q = append(dst[a].Q, q[a])
			}
		}
	}
	return t, nil
}

func quantise(v [3]float32, scale float32) (q [3]int16) {
	for j, x := range v {
		q[j] = int16(math.Round(float64(x) / float64(scale) * morphSteps))
	}
	return q
}

// MorphIndex returns the index of the named target, or -1.
func (m *Mesh) MorphIndex(name string) int {
	return slices.IndexFunc(m.Morphs, func(t MorphTarget) bool { return t.Name == name })
}

func (m *Mesh) validateMorphs(lim Limits) error {
	if len(m.Morphs) > lim.MaxMorphTargets {
		return fmt.Errorf("%w: mesh %q has %d morph targets (limit %d)", ErrLimit, m.Name, len(m.Morphs), lim.MaxMorphTargets)
	}
	names, total := make(map[string]bool, len(m.Morphs)), 0
	for i := range m.Morphs {
		t := &m.Morphs[i]
		bad := func(format string, args ...any) error {
			return fmt.Errorf("%w: mesh %q morph target %d %q: %s", ErrCorrupt, m.Name, i, t.Name, fmt.Sprintf(format, args...))
		}
		switch {
		case t.Name == "":
			return bad("no name")
		case names[t.Name]:
			return bad("the name is used twice")
		case !finiteMotion(t.Weight):
			return bad("weight %v", t.Weight)
		}
		names[t.Name] = true
		if total += len(t.Vertices); total > lim.MaxMorphDeltas {
			return fmt.Errorf("%w: mesh %q has over %d morph deltas", ErrLimit, m.Name, lim.MaxMorphDeltas)
		}
		for j, v := range t.Vertices {
			if v >= m.VertexCount || j > 0 && v <= t.Vertices[j-1] {
				return bad("delta %d is for vertex %d of %d, out of range or order", j, v, m.VertexCount)
			}
		}
		for a, d := range t.deltas() {
			attr := [...]string{"position", "normal", "tangent"}[a]
			switch {
			case len(d.Q) != 0 && len(d.Q) != len(t.Vertices):
				return bad("%d %s deltas for %d vertices", len(d.Q), attr, len(t.Vertices))
			case !finiteMotion(d.Scale) || d.Scale < 0 || d.Scale == 0 != (len(d.Q) == 0):
				return bad("%s scale %v for %d deltas", attr, d.Scale, len(d.Q))
			}
			for j, q := range d.Q {
				if min(q[0], q[1], q[2]) < -morphSteps {
					return bad("%s delta %d is %v", attr, j, q)
				}
			}
		}
	}
	return nil
}

// morphBytes is the least a target takes: name, weight, count, three scales.
const morphBytes = 4 + 4 + 4 + 3*4

func (m *Mesh) encodeMorphs() []byte {
	index := 2
	if m.VertexCount > 1<<16 {
		index = 4
	}
	size := 4
	for i := range m.Morphs {
		t := &m.Morphs[i]
		size += morphBytes + len(t.Name) + index*len(t.Vertices)
		for _, a := range t.deltas() {
			size += 6 * len(a.Q)
		}
	}
	e := enc{b: make([]byte, 0, size)}
	e.u32(uint32(len(m.Morphs)))
	for i := range m.Morphs {
		t := &m.Morphs[i]
		e.str(t.Name)
		e.f32(t.Weight)
		for _, d := range t.deltas() {
			e.f32(d.Scale)
		}
		e.u32(uint32(len(t.Vertices)))
		if index == 2 {
			for _, v := range t.Vertices {
				e.u16(uint16(v))
			}
		} else if nativeBlocks() {
			e.b = append(e.b, blockBytes(t.Vertices)...)
		} else {
			for _, v := range t.Vertices {
				e.u32(v)
			}
		}
		for _, d := range t.deltas() {
			if nativeBlocks() {
				e.b = append(e.b, blockBytes(d.Q)...)
				continue
			}
			for _, q := range d.Q {
				e.u16(uint16(q[0]))
				e.u16(uint16(q[1]))
				e.u16(uint16(q[2]))
			}
		}
	}
	return e.b
}

func (m *Mesh) decodeMorphs(b []byte, lim Limits) error {
	d := dec{b: b, maxStr: lim.MaxStringBytes}
	wide := m.VertexCount > 1<<16
	index := 2
	if wide {
		index = 4
	}
	if n := d.count("morph targets", lim.MaxMorphTargets, morphBytes); n > 0 {
		m.Morphs = make([]MorphTarget, n)
	}
	for i := range m.Morphs {
		t := &m.Morphs[i]
		t.Name, t.Weight = d.str(), d.f32()
		size := index
		for _, a := range t.deltas() {
			if a.Scale = d.f32(); a.Scale != 0 {
				size += 6
			}
		}
		n := d.count("morph deltas", lim.MaxMorphDeltas, size)
		if n == 0 {
			continue
		}
		t.Vertices = make([]uint32, n)
		// count checked the full index and delta payload before allocation.
		buf := d.take(index * n)
		if !wide {
			for j := range t.Vertices {
				t.Vertices[j] = uint32(binary.LittleEndian.Uint16(buf[2*j:]))
			}
		} else if nativeBlocks() {
			copy(blockBytes(t.Vertices), buf)
		} else {
			for j := range t.Vertices {
				t.Vertices[j] = binary.LittleEndian.Uint32(buf[4*j:])
			}
		}
		for _, a := range t.deltas() {
			if a.Scale == 0 {
				continue
			}
			a.Q = make([][3]int16, n)
			if nativeBlocks() {
				copy(blockBytes(a.Q), d.take(6*n))
				continue
			}
			for j := range a.Q {
				a.Q[j] = [3]int16{int16(d.u16()), int16(d.u16()), int16(d.u16())}
			}
		}
	}
	d.end()
	return d.err
}

// gfxMorphs converts the targets for the renderer.
func (m *Mesh) gfxMorphs() []gfx.MorphTarget {
	if len(m.Morphs) == 0 {
		return nil
	}
	out := make([]gfx.MorphTarget, len(m.Morphs))
	for i := range m.Morphs {
		t := &m.Morphs[i]
		g := &out[i]
		g.Vertices = slices.Clone(t.Vertices)
		for a, dst := range []*[][3]float32{&g.Position, &g.Normal, &g.Tangent} {
			src := t.deltas()[a]
			if len(src.Q) == 0 {
				continue
			}
			*dst = make([][3]float32, len(src.Q))
			for j := range src.Q {
				(*dst)[j] = src.At(j)
			}
		}
	}
	return out
}

// NodeMorph is a morph target of a node's mesh: its name there, and the
// weight the node gives it at rest.
type NodeMorph struct {
	Name   string
	Weight float32
}

// MorphKey is the weight of a morph target at a tick (60 Hz, like
// [Keyframe]).
type MorphKey struct{ Tick, Weight float32 }

// MorphTrack animates the weight of one morph target. Target indexes the
// node's Morphs. Between keys the weight is linear, or held if Step.
type MorphTrack struct {
	Node, Target uint32
	Step         bool
	Keys         []MorphKey
}

func (m *Model) validateMorphs() error {
	for i, n := range m.Nodes {
		names := make(map[string]bool, len(n.Morphs))
		for j, t := range n.Morphs {
			if t.Name == "" || names[t.Name] || !finiteMotion(t.Weight) || n.Mesh.IsZero() {
				return fmt.Errorf("%w: model %q node %d: invalid morph target %d %q", ErrCorrupt, m.Name, i, j, t.Name)
			}
			names[t.Name] = true
		}
	}
	for _, a := range m.Animations {
		seen := make(map[[2]uint32]bool, len(a.Morphs))
		for i, t := range a.Morphs {
			bad := func(what string) error {
				return fmt.Errorf("%w: model %q animation %q: morph track %d (node %d, target %d) %s", ErrCorrupt, m.Name, a.Name, i, t.Node, t.Target, what)
			}
			id := [2]uint32{t.Node, t.Target}
			switch {
			case int64(t.Node) >= int64(len(m.Nodes)) || int64(t.Target) >= int64(len(m.Nodes[t.Node].Morphs)):
				return bad("names no target")
			case seen[id]:
				return bad("is there twice")
			case len(t.Keys) == 0:
				return bad("has no keys")
			}
			seen[id] = true
			prev := float32(-1)
			for j, k := range t.Keys {
				if !(k.Tick >= 0 && k.Tick > prev && k.Tick <= float32(a.Duration)) || !finiteMotion(k.Weight) {
					return bad(fmt.Sprintf("has key %d at tick %v with weight %v", j, k.Tick, k.Weight))
				}
				prev = k.Tick
			}
		}
	}
	return nil
}

func (m *Model) hasMorphs() bool {
	return slices.ContainsFunc(m.Nodes, func(n ModelNode) bool { return len(n.Morphs) > 0 })
}

func (m *Model) encodeMorphs() []byte {
	var e enc
	count := uint32(0)
	for _, n := range m.Nodes {
		if len(n.Morphs) > 0 {
			count++
		}
	}
	e.u32(count)
	for i, n := range m.Nodes {
		if len(n.Morphs) == 0 {
			continue
		}
		e.u32(uint32(i))
		e.u32(uint32(len(n.Morphs)))
		for _, t := range n.Morphs {
			e.str(t.Name)
			e.f32(t.Weight)
		}
	}
	for _, a := range m.Animations {
		e.u32(uint32(len(a.Morphs)))
		for _, t := range a.Morphs {
			e.u32(t.Node)
			e.u32(t.Target)
			e.bool(t.Step)
			e.u32(uint32(len(t.Keys)))
			for _, k := range t.Keys {
				e.f32(k.Tick)
				e.f32(k.Weight)
			}
		}
	}
	return e.b
}

func (m *Model) decodeMorphs(b []byte, lim Limits) error {
	d := dec{b: b, maxStr: lim.MaxStringBytes}
	prev := -1
	for range d.count("nodes with morph targets", len(m.Nodes), 8) {
		i := int(d.u32())
		if d.err == nil && (i <= prev || i >= len(m.Nodes)) {
			d.fail("morph targets of node %d of %d, out of range or order", i, len(m.Nodes))
		}
		n := d.count("morph targets", lim.MaxMorphTargets, 8)
		if n == 0 {
			d.fail("node %d has no morph targets", i)
			return d.err
		}
		prev = i
		morphs := make([]NodeMorph, n)
		for j := range morphs {
			morphs[j] = NodeMorph{Name: d.str(), Weight: d.f32()}
		}
		m.Nodes[i].Morphs = morphs
	}
	for i := range m.Animations {
		n := d.count("morph tracks", lim.MaxGLTFElements, 13)
		for range n {
			t := MorphTrack{Node: d.u32(), Target: d.u32(), Step: d.bool()}
			t.Keys = make([]MorphKey, d.count("morph keys", lim.MaxVertices, 8))
			for j := range t.Keys {
				t.Keys[j] = MorphKey{Tick: d.f32(), Weight: d.f32()}
			}
			m.Animations[i].Morphs = append(m.Animations[i].Morphs, t)
		}
	}
	d.end()
	return d.err
}
