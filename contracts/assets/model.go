package assets

import (
	"fmt"
	"slices"
)

// ModelFormatVersion is the version of the baked model format.
const ModelFormatVersion = 1

// ChunkModelNodes holds a model's nodes.
var ChunkModelNodes = TagOf("NODE")

// ModelNode is one node of a [Model]: a transform relative to its parent,
// and optionally a mesh with one material per submesh.
type ModelNode struct {
	Name        string
	Parent      int32 // index of the parent node, or -1 for a root
	Translation [3]float32
	Rotation    [4]float32 // unit quaternion x, y, z, w
	Scale       [3]float32
	Mesh        GUID   // zero: no mesh
	Materials   []GUID // one per submesh of Mesh; zero entries use the mesh's default
}

// Model is a node hierarchy baked from an imported scene, such as the
// default scene of a .glb. Parents come before their children, so one pass
// in order computes world transforms. The world plugin instantiates a model
// as entities; the asset itself holds no entity state.
//
// Coordinates are the engine's (right-handed, Y up, metres, §3), which are
// also glTF's.
type Model struct {
	Name       string
	Nodes      []ModelNode
	Bindings   []Binding
	Animations []Animation
}

// Kind returns [KindModel].
func (*Model) Kind() Kind { return KindModel }

// Dependencies returns the meshes and materials the model uses, in node
// order, without repeats.
func (m *Model) Dependencies() []GUID {
	var out []GUID
	add := func(g GUID) {
		if !g.IsZero() && !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	for _, n := range m.Nodes {
		add(n.Mesh)
		for _, g := range n.Materials {
			add(g)
		}
	}
	return out
}

// Validate checks parent order.
func (m *Model) Validate() error {
	for i, n := range m.Nodes {
		if n.Parent < -1 || int(n.Parent) >= i {
			return fmt.Errorf("%w: model %q node %d has parent %d", ErrCorrupt, m.Name, i, n.Parent)
		}
	}
	return m.validateMotion()
}

// EncodeModel returns the bake container of m under guid.
func EncodeModel(guid GUID, m *Model) []byte {
	var e enc
	e.str(m.Name)
	e.u32(uint32(len(m.Nodes)))
	for _, n := range m.Nodes {
		e.str(n.Name)
		e.u32(uint32(n.Parent))
		for _, v := range n.Translation {
			e.f32(v)
		}
		for _, v := range n.Rotation {
			e.f32(v)
		}
		for _, v := range n.Scale {
			e.f32(v)
		}
		e.guid(n.Mesh)
		e.u32(uint32(len(n.Materials)))
		for _, g := range n.Materials {
			e.guid(g)
		}
	}
	c := &Container{Kind: KindModel, FormatVersion: ModelFormatVersion, GUID: guid}
	c.Add(ChunkModelNodes, e.b)
	if len(m.Bindings)+len(m.Animations) > 0 {
		c.Add(ChunkMotion, m.encodeMotion())
	}
	return c.Encode()
}

// DecodeModel decodes a model container.
func DecodeModel(b []byte, lim Limits) (GUID, *Model, error) {
	c, err := decodeKind(b, lim, KindModel, ModelFormatVersion)
	if err != nil {
		return GUID{}, nil, err
	}
	m, err := modelFromContainer(c, lim)
	return c.GUID, m, err
}

func modelFromContainer(c *Container, lim Limits) (*Model, error) {
	data, err := c.MustChunk(ChunkModelNodes)
	if err != nil {
		return nil, err
	}
	d := dec{b: data, maxStr: lim.MaxStringBytes}
	m := &Model{Name: d.str()}
	n := d.count("nodes", lim.MaxNodes, 4+4+40+16+4)
	m.Nodes = make([]ModelNode, n)
	for i := range m.Nodes {
		nd := &m.Nodes[i]
		nd.Name = d.str()
		nd.Parent = int32(d.u32())
		for j := range nd.Translation {
			nd.Translation[j] = d.f32()
		}
		for j := range nd.Rotation {
			nd.Rotation[j] = d.f32()
		}
		for j := range nd.Scale {
			nd.Scale[j] = d.f32()
		}
		nd.Mesh = d.guid()
		k := d.count("node materials", lim.MaxSubmeshes, 16)
		if k > 0 {
			nd.Materials = make([]GUID, k)
			for j := range nd.Materials {
				nd.Materials[j] = d.guid()
			}
		}
	}
	d.end()
	if d.err != nil {
		return nil, d.err
	}
	if raw, ok := c.Chunk(ChunkMotion); ok {
		if err := m.decodeMotion(raw, lim); err != nil {
			return nil, err
		}
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return m, nil
}
