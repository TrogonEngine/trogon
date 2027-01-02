package assets

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// MeshFormatVersion is the version of the baked mesh format. Version 2
// added LODs and meshlets (decision 0018); version 1 meshes still decode.
const MeshFormatVersion = 2

// oldestMeshFormatVersion is the oldest mesh format this binary reads.
const oldestMeshFormatVersion = 1

// Mesh chunk tags.
var (
	ChunkMeshHeader    = TagOf("MESH")
	ChunkMeshSubmeshes = TagOf("SUBM")
	ChunkMeshMaterials = TagOf("MATS")
	ChunkMeshVertices  = TagOf("VTX0")
	ChunkMeshIndices   = TagOf("IDX0")
	ChunkMeshLODs      = TagOf("LODS") // version 2: the LODs' errors and indices
	ChunkMeshMeshlets  = TagOf("MLET") // version 2: each level's meshlets
)

// VertexLayout is the set of attributes a mesh's vertices carry. Vertices
// are interleaved in one buffer, attributes in the order of the constants
// below, each at a fixed shader location, so a shader can rely on
// @location(n) whatever mesh it draws.
type VertexLayout uint16

// Vertex attributes, with their format and shader location.
const (
	AttrPosition VertexLayout = 1 << iota // float32x3, @location(0)
	AttrNormal                            // float32x3, @location(1)
	AttrUV0                               // float32x2, @location(2)
	AttrTangent                           // float32x4, @location(3); w is the bitangent sign
	AttrUV1                               // float32x2, @location(4)
	AttrColor                             // float32x4, @location(5); linear RGBA
	attrEnd
)

// StandardLayout is what the glTF importer bakes: position, normal, one
// UV set and tangent, 48 bytes a vertex, plus [AttrUV1] and [AttrColor]
// when the file has TEXCOORD_1 and COLOR_0. Its vertices are exactly the 12
// floats of gfx.MeshPosNormalUVTangent, and with both extras the 18 of
// gfx.MeshPosNormalUVTangentUV1Color, so [Mesh.MeshData] hands them to the
// renderer without reordering.
const StandardLayout = AttrPosition | AttrNormal | AttrTangent | AttrUV0

func (a VertexLayout) format() gfx.VertexFormat {
	switch a {
	case AttrPosition, AttrNormal:
		return gfx.VertexFloat32x3
	case AttrTangent, AttrColor:
		return gfx.VertexFloat32x4
	case AttrUV0, AttrUV1:
		return gfx.VertexFloat32x2
	}
	return 0
}

// Valid reports whether l has a position and no unknown bit.
func (l VertexLayout) Valid() bool { return l&AttrPosition != 0 && l < attrEnd }

// Has reports whether l holds every attribute of a.
func (l VertexLayout) Has(a VertexLayout) bool { return l&a == a }

// Stride returns the size of one vertex in bytes.
func (l VertexLayout) Stride() uint32 {
	var s uint32
	for a := AttrPosition; a < attrEnd; a <<= 1 {
		if l&a != 0 {
			s += a.format().Size()
		}
	}
	return s
}

// Offset returns the byte offset of attribute a in a vertex, and false if
// l does not hold a.
func (l VertexLayout) Offset(a VertexLayout) (uint32, bool) {
	var off uint32
	for b := AttrPosition; b < attrEnd; b <<= 1 {
		if l&b == 0 {
			continue
		}
		if b == a {
			return off, true
		}
		off += b.format().Size()
	}
	return 0, false
}

// Location returns the shader location of attribute a.
func Location(a VertexLayout) uint32 {
	var n uint32
	for b := AttrPosition; b < a; b <<= 1 {
		n++
	}
	return n
}

// GFX returns the vertex buffer layout the renderer binds for l.
func (l VertexLayout) GFX() gfx.VertexBufferLayout {
	var out gfx.VertexBufferLayout
	for a := AttrPosition; a < attrEnd; a <<= 1 {
		if l&a == 0 {
			continue
		}
		off, _ := l.Offset(a)
		out.Attributes = append(out.Attributes, gfx.VertexAttribute{Format: a.format(), Offset: off, Location: Location(a)})
	}
	out.Stride = l.Stride()
	return out
}

// IndexFormat is the width of a mesh's indices. Meshes of up to 65535
// vertices use 16-bit indices; larger ones use the 32-bit path (§15.12).
type IndexFormat uint8

// Index formats.
const (
	Index16 IndexFormat = 1
	Index32 IndexFormat = 2
)

// Size returns the size of one index in bytes.
func (f IndexFormat) Size() int {
	switch f {
	case Index16:
		return 2
	case Index32:
		return 4
	}
	return 0
}

// AABB is an axis-aligned bounding box.
type AABB struct{ Min, Max [3]float32 }

// Submesh is a range of a mesh's indices drawn with one material.
type Submesh struct {
	FirstIndex uint32
	IndexCount uint32
	// Material indexes [Mesh.Materials], the default material of this
	// submesh. A model node or a scene may override it.
	Material uint32
	Bounds   AABB
}

// Mesh is a baked triangle mesh: one interleaved vertex buffer, one index
// buffer, and submeshes over the index buffer. The topology is always a
// triangle list with counter-clockwise front faces.
//
// LODs and Meshlets (decision 0018, format version 2) are optional; a mesh
// with either has at most one submesh.
type Mesh struct {
	Name        string
	Layout      VertexLayout
	VertexCount uint32
	Vertices    []byte // VertexCount * Layout.Stride() bytes, little-endian
	IndexFormat IndexFormat
	Indices     []byte // little-endian
	Submeshes   []Submesh
	Materials   []GUID
	Bounds      AABB
	// Meshlets cluster Indices, for the renderer's GPU culling.
	Meshlets []gfx.Meshlet
	// LODs are simplified versions of the mesh, coarser in turn.
	LODs []MeshLOD
	// Morphs are the shapes the mesh can be blended towards. Bounds, the
	// submeshes' bounds and the meshlets are of the mesh without them.
	Morphs []MorphTarget
	// Baked is where the vertices are at each step of some clips, for
	// crowds, props and caches of other programs. Bounds is of the rest pose.
	Baked *gfx.BakedMotion
}

// MeshLOD is a simplified version of a mesh: indices (in the mesh's
// IndexFormat) over its vertices, the most it strays from the full mesh,
// and optionally meshlets of its indices.
type MeshLOD struct {
	Indices  []byte
	Error    float32
	Meshlets []gfx.Meshlet
}

// maxMeshLODs is the most LODs a baked mesh holds (the renderer's limit).
const maxMeshLODs = gfx.MaxMeshLODs

// meshletBytes is the encoded size of one meshlet.
const meshletBytes = 13 * 4

// Kind returns [KindMesh].
func (*Mesh) Kind() Kind { return KindMesh }

// IndexCount returns the number of indices.
func (m *Mesh) IndexCount() int {
	if s := m.IndexFormat.Size(); s > 0 {
		return len(m.Indices) / s
	}
	return 0
}

// Index returns index i.
func (m *Mesh) Index(i int) uint32 {
	if m.IndexFormat == Index16 {
		return uint32(binary.LittleEndian.Uint16(m.Indices[2*i:]))
	}
	return binary.LittleEndian.Uint32(m.Indices[4*i:])
}

// Position returns the position of vertex v.
func (m *Mesh) Position(v int) [3]float32 {
	p := m.Vertices[v*int(m.Layout.Stride()):]
	le := binary.LittleEndian
	return [3]float32{
		math.Float32frombits(le.Uint32(p)),
		math.Float32frombits(le.Uint32(p[4:])),
		math.Float32frombits(le.Uint32(p[8:])),
	}
}

// GPUBytes returns the size of the mesh's vertices, indices and morph
// deltas, what it costs in VRAM.
func (m *Mesh) GPUBytes() int64 {
	n := int64(len(m.Vertices)) + int64(len(m.Indices))
	for i := range m.Morphs {
		for _, d := range m.Morphs[i].deltas() {
			n += 6 * int64(len(d.Q))
		}
	}
	if m.Baked != nil {
		n += 4 * int64(len(m.Baked.Data))
	}
	return n
}

// Validate checks the mesh's sizes, ranges and indices against lim.
func (m *Mesh) Validate(lim Limits) error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: mesh %q: %s", ErrCorrupt, m.Name, fmt.Sprintf(format, args...))
	}
	switch {
	case !m.Layout.Valid():
		return bad("vertex layout %#x", uint16(m.Layout))
	case int64(m.VertexCount) > int64(lim.MaxVertices):
		return fmt.Errorf("%w: mesh %q has %d vertices (limit %d)", ErrLimit, m.Name, m.VertexCount, lim.MaxVertices)
	case uint64(len(m.Vertices)) != uint64(m.VertexCount)*uint64(m.Layout.Stride()):
		return bad("%d vertex bytes for %d vertices of %d bytes", len(m.Vertices), m.VertexCount, m.Layout.Stride())
	case m.IndexFormat.Size() == 0:
		return bad("index format %d", m.IndexFormat)
	case len(m.Indices)%m.IndexFormat.Size() != 0:
		return bad("%d index bytes", len(m.Indices))
	case m.IndexCount() > lim.MaxIndices:
		return fmt.Errorf("%w: mesh %q has %d indices (limit %d)", ErrLimit, m.Name, m.IndexCount(), lim.MaxIndices)
	case m.IndexCount()%3 != 0:
		return bad("%d indices is not whole triangles", m.IndexCount())
	case len(m.Submeshes) > lim.MaxSubmeshes:
		return fmt.Errorf("%w: mesh %q has %d submeshes (limit %d)", ErrLimit, m.Name, len(m.Submeshes), lim.MaxSubmeshes)
	}
	for i, s := range m.Submeshes {
		if uint64(s.FirstIndex)+uint64(s.IndexCount) > uint64(m.IndexCount()) || s.IndexCount%3 != 0 {
			return bad("submesh %d covers indices %d+%d of %d", i, s.FirstIndex, s.IndexCount, m.IndexCount())
		}
		if int(s.Material) >= len(m.Materials) {
			return bad("submesh %d uses material slot %d of %d", i, s.Material, len(m.Materials))
		}
	}
	for i := range m.IndexCount() {
		if m.Index(i) >= m.VertexCount {
			return bad("index %d is %d, past %d vertices", i, m.Index(i), m.VertexCount)
		}
	}
	if err := m.validateMorphs(lim); err != nil {
		return err
	}
	if err := m.validateBaked(lim); err != nil {
		return err
	}
	if len(m.LODs) == 0 && len(m.Meshlets) == 0 {
		return nil
	}
	if len(m.Submeshes) > 1 {
		return bad("LODs or meshlets with %d submeshes", len(m.Submeshes))
	}
	if len(m.LODs) > maxMeshLODs {
		return bad("%d LODs (at most %d)", len(m.LODs), maxMeshLODs)
	}
	if err := checkMeshlets(m.Meshlets, m.IndexCount()); err != nil {
		return bad("level 0: %v", err)
	}
	size := m.IndexFormat.Size()
	for k, l := range m.LODs {
		n := len(l.Indices) / size
		switch {
		case len(l.Indices)%size != 0 || n == 0 || n%3 != 0:
			return bad("LOD %d has %d index bytes", k+1, len(l.Indices))
		case n > lim.MaxIndices:
			return fmt.Errorf("%w: mesh %q LOD %d has %d indices (limit %d)", ErrLimit, m.Name, k+1, n, lim.MaxIndices)
		}
		for i := range n {
			if v := indexAt(l.Indices, m.IndexFormat, i); v >= m.VertexCount {
				return bad("LOD %d: index %d is %d, past %d vertices", k+1, i, v, m.VertexCount)
			}
		}
		if err := checkMeshlets(l.Meshlets, n); err != nil {
			return bad("LOD %d: %v", k+1, err)
		}
	}
	return nil
}

func checkMeshlets(ml []gfx.Meshlet, indices int) error {
	for i, c := range ml {
		if c.IndexCount == 0 || c.IndexCount%3 != 0 || uint64(c.FirstIndex)+uint64(c.IndexCount) > uint64(indices) {
			return fmt.Errorf("meshlet %d covers indices %d+%d of %d", i, c.FirstIndex, c.IndexCount, indices)
		}
	}
	return nil
}

// indexAt reads index i of an index list.
func indexAt(b []byte, f IndexFormat, i int) uint32 {
	if f == Index16 {
		return uint32(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return binary.LittleEndian.Uint32(b[4*i:])
}

func putMeshlets(e *enc, ml []gfx.Meshlet) {
	e.u32(uint32(len(ml)))
	for _, c := range ml {
		e.u32(c.FirstIndex)
		e.u32(c.IndexCount)
		for _, v := range []float32{c.Center[0], c.Center[1], c.Center[2], c.Radius,
			c.ConeAxis[0], c.ConeAxis[1], c.ConeAxis[2], c.ConeCutoff, c.ConeApex[0], c.ConeApex[1], c.ConeApex[2]} {
			e.f32(v)
		}
	}
}

func getMeshlets(d *dec, limit int) []gfx.Meshlet {
	n := d.count("meshlets", limit, meshletBytes)
	if n == 0 {
		return nil
	}
	ml := make([]gfx.Meshlet, n)
	for i := range ml {
		c := &ml[i]
		c.FirstIndex, c.IndexCount = d.u32(), d.u32()
		c.Center = mgl32.Vec3{d.f32(), d.f32(), d.f32()}
		c.Radius = d.f32()
		c.ConeAxis = mgl32.Vec3{d.f32(), d.f32(), d.f32()}
		c.ConeCutoff = d.f32()
		c.ConeApex = mgl32.Vec3{d.f32(), d.f32(), d.f32()}
	}
	return ml
}

func putAABB(e *enc, b AABB) {
	for _, v := range b.Min {
		e.f32(v)
	}
	for _, v := range b.Max {
		e.f32(v)
	}
}

func getAABB(d *dec) (b AABB) {
	for i := range b.Min {
		b.Min[i] = d.f32()
	}
	for i := range b.Max {
		b.Max[i] = d.f32()
	}
	return b
}

// EncodeMesh returns the bake container of m under guid.
func EncodeMesh(guid GUID, m *Mesh) []byte {
	c := &Container{Kind: KindMesh, FormatVersion: MeshFormatVersion, GUID: guid}
	var h enc
	h.u16(uint16(m.Layout))
	h.u8(uint8(m.IndexFormat))
	h.u8(0)                      // topology: triangle list
	h.u8(uint8(1 + len(m.LODs))) // levels: the mesh and its LODs
	h.u8(0)
	h.u16(0)
	h.u32(m.VertexCount)
	putAABB(&h, m.Bounds)
	h.str(m.Name)
	c.Add(ChunkMeshHeader, h.b)

	var s enc
	s.u32(uint32(len(m.Submeshes)))
	for _, sm := range m.Submeshes {
		s.u32(sm.FirstIndex)
		s.u32(sm.IndexCount)
		s.u32(sm.Material)
		putAABB(&s, sm.Bounds)
	}
	c.Add(ChunkMeshSubmeshes, s.b)

	var mt enc
	mt.u32(uint32(len(m.Materials)))
	for _, g := range m.Materials {
		mt.guid(g)
	}
	c.Add(ChunkMeshMaterials, mt.b)
	c.Add(ChunkMeshVertices, m.Vertices)
	c.Add(ChunkMeshIndices, m.Indices)
	if len(m.LODs) > 0 {
		var l enc
		for _, lod := range m.LODs {
			l.f32(lod.Error)
			l.u32(uint32(len(lod.Indices)))
			l.b = append(l.b, lod.Indices...)
		}
		c.Add(ChunkMeshLODs, l.b)
	}
	if len(m.Meshlets) > 0 || slices.ContainsFunc(m.LODs, func(l MeshLOD) bool { return len(l.Meshlets) > 0 }) {
		var ml enc
		putMeshlets(&ml, m.Meshlets)
		for _, lod := range m.LODs {
			putMeshlets(&ml, lod.Meshlets)
		}
		c.Add(ChunkMeshMeshlets, ml.b)
	}
	if len(m.Morphs) > 0 {
		c.Add(ChunkMorphs, m.encodeMorphs())
	}
	if m.Baked != nil {
		c.Add(ChunkBaked, m.encodeBaked())
	}
	return c.Encode()
}

// DecodeMesh decodes a mesh container and validates the mesh. The mesh's
// Vertices and Indices alias b.
func DecodeMesh(b []byte, lim Limits) (GUID, *Mesh, error) {
	c, err := decodeKindVersions(b, lim, KindMesh, oldestMeshFormatVersion, MeshFormatVersion)
	if err != nil {
		return GUID{}, nil, err
	}
	m, err := meshFromContainer(c, lim)
	return c.GUID, m, err
}

func meshFromContainer(c *Container, lim Limits) (*Mesh, error) {
	var chunks [5][]byte
	for i, t := range []Tag{ChunkMeshHeader, ChunkMeshSubmeshes, ChunkMeshMaterials, ChunkMeshVertices, ChunkMeshIndices} {
		var err error
		if chunks[i], err = c.MustChunk(t); err != nil {
			return nil, err
		}
	}
	m := &Mesh{Vertices: chunks[3], Indices: chunks[4]}
	h := dec{b: chunks[0], maxStr: lim.MaxStringBytes}
	m.Layout = VertexLayout(h.u16())
	m.IndexFormat = IndexFormat(h.u8())
	topo, levels := h.u8(), h.u8()
	if h.err == nil && (topo != 0 || levels < 1 || int(levels) > 1+maxMeshLODs || c.FormatVersion < 2 && levels != 1) {
		h.fail("topology %d with %d levels", topo, levels)
	}
	h.u8()
	h.u16()
	m.VertexCount = h.u32()
	m.Bounds = getAABB(&h)
	m.Name = h.str()
	h.end()
	if h.err != nil {
		return nil, h.err
	}

	s := dec{b: chunks[1], maxStr: lim.MaxStringBytes}
	n := s.count("submeshes", lim.MaxSubmeshes, 36)
	m.Submeshes = make([]Submesh, n)
	for i := range m.Submeshes {
		m.Submeshes[i] = Submesh{FirstIndex: s.u32(), IndexCount: s.u32(), Material: s.u32(), Bounds: getAABB(&s)}
	}
	s.end()
	if s.err != nil {
		return nil, s.err
	}

	mt := dec{b: chunks[2]}
	n = mt.count("materials", lim.MaxSubmeshes, 16)
	m.Materials = make([]GUID, n)
	for i := range m.Materials {
		m.Materials[i] = mt.guid()
	}
	mt.end()
	if mt.err != nil {
		return nil, mt.err
	}
	if levels > 1 {
		b, err := c.MustChunk(ChunkMeshLODs)
		if err != nil {
			return nil, err
		}
		l := dec{b: b}
		m.LODs = make([]MeshLOD, levels-1)
		for k := range m.LODs {
			m.LODs[k].Error = l.f32()
			n := int(l.u32())
			if l.err == nil && n > lim.MaxIndices*m.IndexFormat.Size() {
				l.fail("LOD %d has %d index bytes", k+1, n)
			}
			m.LODs[k].Indices = l.take(n)
		}
		l.end()
		if l.err != nil {
			return nil, l.err
		}
	}
	if b, ok := c.Chunk(ChunkMeshMeshlets); ok {
		d := dec{b: b}
		limit := lim.MaxIndices / 3
		m.Meshlets = getMeshlets(&d, limit)
		for k := range m.LODs {
			m.LODs[k].Meshlets = getMeshlets(&d, limit)
		}
		d.end()
		if d.err != nil {
			return nil, d.err
		}
	}
	if b, ok := c.Chunk(ChunkMorphs); ok {
		if err := m.decodeMorphs(b, lim); err != nil {
			return nil, fmt.Errorf("mesh %q: %w", m.Name, err)
		}
	}
	if b, ok := c.Chunk(ChunkBaked); ok {
		if err := m.decodeBaked(b, lim); err != nil {
			return nil, fmt.Errorf("mesh %q: %w", m.Name, err)
		}
	}
	if err := m.Validate(lim); err != nil {
		return nil, err
	}
	return m, nil
}

// decodeKindVersions decodes a container and checks its kind and that its
// format version is from oldest to newest.
func decodeKindVersions(b []byte, lim Limits, kind Kind, oldest, newest uint32) (*Container, error) {
	c, err := DecodeContainer(b, lim)
	if err != nil {
		return nil, err
	}
	if c.Kind != kind {
		return nil, fmt.Errorf("%w: a %s, not a %s", ErrKind, c.Kind, kind)
	}
	if c.FormatVersion < oldest || c.FormatVersion > newest {
		return nil, fmt.Errorf("%w: %s format version %d (this binary reads %d to %d)", ErrVersion, kind, c.FormatVersion, oldest, newest)
	}
	return c, nil
}

// decodeKind decodes a container and checks its kind and format version.
func decodeKind(b []byte, lim Limits, kind Kind, version uint32) (*Container, error) {
	c, err := DecodeContainer(b, lim)
	if err != nil {
		return nil, err
	}
	if c.Kind != kind {
		return nil, fmt.Errorf("%w: a %s, not a %s", ErrKind, c.Kind, kind)
	}
	if c.FormatVersion != version {
		return nil, fmt.Errorf("%w: %s format version %d (this binary reads %d)", ErrVersion, kind, c.FormatVersion, version)
	}
	return c, nil
}
