package bake

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"path"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/content/assets/bake/alembic"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// AlembicImporter bakes an Alembic cache (.abc) of polygon meshes that move
// into one mesh with a baked motion ([assets.Mesh.Baked]). All objects are
// placed by their transforms and joined, so that one instance plays the whole
// cache.
type AlembicImporter struct{}

// AlembicSettings are the settings of a .abc file's .meta.
type AlembicSettings struct {
	// Scale turns the file's units into metres; 0 is 1. A cache in
	// centimetres needs 0.01.
	Scale float64 `json:"scale,omitempty"`
	// Rate is how many steps a second are kept. 0 is that of the file. The
	// steps are blended when they are drawn, so a lower one saves memory.
	Rate float64 `json:"rate,omitempty"`
	// Loop makes a clip of the whole file go round. It is not used with
	// Clips.
	Loop bool `json:"loop,omitempty"`
	// Clips cut the file into named motions. Without them there is one,
	// called "cache".
	Clips []AlembicClip `json:"clips,omitempty"`
	// Materials maps the names of face sets, of mesh objects or of the
	// transforms right above them to the GUIDs of materials.
	Materials map[string]string `json:"materials,omitempty"`
	// NoLOD turns off the levels of detail that a mesh with one material
	// gets.
	NoLOD bool `json:"no_lod,omitempty"`
}

// AlembicClip is a part of a cache, by the file's own time in seconds.
type AlembicClip struct {
	Name  string  `json:"name"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Loop  bool    `json:"loop,omitempty"`
}

// Name implements [Importer].
func (AlembicImporter) Name() string { return "alembic" }

// Version implements [Importer]. Bump it whenever the output changes.
func (AlembicImporter) Version() int { return 2 }

// Extensions implements [Importer].
func (AlembicImporter) Extensions() []string { return []string{".abc"} }

// Import implements [Importer].
func (AlembicImporter) Import(ctx context.Context, in *ImportContext) error {
	im := &alembicImport{ctx: ctx, in: in}
	if err := in.DecodeSettings(&im.s); err != nil {
		return err
	}
	if im.s.Scale == 0 {
		im.s.Scale = 1
	}
	if !(im.s.Scale > 0) || math.IsInf(im.s.Scale, 0) || !(im.s.Rate >= 0 && im.s.Rate <= 1000) {
		return fmt.Errorf("%w: %s: scale %v, rate %v", assets.ErrUnsupported, in.Path, im.s.Scale, im.s.Rate)
	}
	if int64(len(in.Source)) > in.Limits.MaxFileBytes {
		return fmt.Errorf("%w: %s is %d bytes", assets.ErrLimit, in.Path, len(in.Source))
	}
	mesh, err := im.mesh()
	switch {
	case errors.Is(err, alembic.ErrFormat):
		err = fmt.Errorf("%w: %w", assets.ErrCorrupt, err)
	case errors.Is(err, alembic.ErrHDF5):
		err = fmt.Errorf("%w: %w", assets.ErrUnsupported, err)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", in.Path, err)
	}
	in.Emit("", mesh)
	return nil
}

type alembicImport struct {
	ctx   context.Context
	in    *ImportContext
	s     AlembicSettings
	parts []*cachePart
	other map[string]int // objects left out, by schema
	verts int
	idx   [][]uint32 // triangles by material slot
	mats  []assets.GUID
}

// cachePart is one mesh object of the file.
type cachePart struct {
	path  string
	chain []*alembic.Xform // from the outermost
	p     *alembic.Property
	n     *cacheParam // nil: normals follow from the faces

	first  int     // vertex of the baked mesh
	point  []int32 // of each vertex
	normal []int32 // place among the normals of each vertex
	uv     [][2]float32
	tris   []uint32 // over the part's own vertices
	flat   []uint32 // the same over its points

	pos, posNext, dir, dirNext floatSample
}

// cacheParam is an attribute, plain or with a table of indices.
type cacheParam struct {
	vals, index *alembic.Property
	scope       string
}

func readParam(p *alembic.Property) *cacheParam {
	if p == nil {
		return nil
	}
	out := &cacheParam{vals: p, scope: p.Metadata["geoScope"]}
	if p.Set {
		out.vals, out.index = p.Child(".vals"), p.Child(".indices")
	}
	if out.vals == nil || out.vals.Samples == 0 || out.index != nil && out.index.Samples == 0 {
		return nil
	}
	return out
}

// place returns which entry of the attribute a corner uses.
func (c *cacheParam) place(corner, point, face int) int32 {
	switch c.scope {
	case "fvr":
		return int32(corner)
	case "var", "vtx":
		return int32(point)
	case "uni":
		return int32(face)
	}
	return 0
}

// fit checks how many entries the attribute has, and works out its scope
// where the file does not say.
func (c *cacheParam) fit(corners, points, faces int) bool {
	src := c.vals
	if c.index != nil {
		src = c.index
	}
	b, err := src.Bytes(0)
	if err != nil {
		return false
	}
	n := len(b) / 4
	if c.index == nil {
		f, err := c.vals.Floats(nil, 0)
		if err != nil {
			return false
		}
		n = len(f) / c.vals.Extent
	}
	want := map[string]int{"fvr": corners, "var": points, "vtx": points, "uni": faces, "con": 1}
	if m, ok := want[c.scope]; ok && m == n {
		return true
	}
	for _, s := range []string{"fvr", "vtx", "uni", "con"} {
		if want[s] == n {
			c.scope = s
			return true
		}
	}
	return false
}

// floatSample keeps one sample of a property.
type floatSample struct {
	v     []float32
	at    int
	valid bool
}

func (s *floatSample) read(p, index *alembic.Property, i int) ([]float32, error) {
	if s.valid && s.at == i {
		return s.v, nil
	}
	s.valid = false
	var err error
	if s.v, err = p.Floats(s.v[:0], i); err != nil {
		return nil, err
	}
	if index != nil {
		// Spread the table out, since its order may change over time.
		at, err := index.Ints(min(i, index.Samples-1))
		if err != nil {
			return nil, err
		}
		e := p.Extent
		out := make([]float32, 0, len(at)*e)
		for _, k := range at {
			if k < 0 || (int(k)+1)*e > len(s.v) {
				return nil, corrupt("an index of %d in a table of %d", k, len(s.v)/e)
			}
			out = append(out, s.v[int(k)*e:][:e]...)
		}
		s.v = out
	}
	s.at, s.valid = i, true
	return s.v, nil
}

func (im *alembicImport) mesh() (*assets.Mesh, error) {
	a, err := alembic.Open(im.in.Source)
	if err != nil {
		return nil, err
	}
	im.other = map[string]int{}
	if err := im.walk(a.Root, nil, 0); err != nil {
		return nil, err
	}
	for _, schema := range sortedKeys(im.other) {
		im.in.Warn("%d objects of the kind %s are left out", im.other[schema], schema)
	}
	if len(im.parts) == 0 {
		return nil, fmt.Errorf("%w: no polygon mesh", assets.ErrUnsupported)
	}
	clips, err := im.clips()
	if err != nil {
		return nil, err
	}
	lim, n := im.in.Limits, im.verts
	steps := 0
	for _, c := range clips {
		steps += c.Steps
	}
	still := steps == len(clips)
	if !still && int64(steps)*int64(n)*gfx.BakedWords > int64(lim.MaxBakedWords) {
		return nil, fmt.Errorf("%w: %d steps of %d vertices (limit %d words); lower the rate or cut clips", assets.ErrLimit, steps, n, lim.MaxBakedWords)
	}

	// The mesh at rest is the first step.
	rest := gfx.VertexStep{Positions: make([]mgl32.Vec3, n), Normals: make([]mgl32.Vec3, n), Tangents: make([]mgl32.Vec3, n)}
	if err := clips[0].Step(0, &rest); err != nil {
		return nil, err
	}
	verts := make([]vertex, 0, n)
	for _, part := range im.parts {
		for k, uv := range part.uv {
			i := len(verts)
			if !finite(rest.Positions[i][:]...) {
				return nil, corrupt("%s: point %d is not finite", part.path, part.point[k])
			}
			verts = append(verts, vertex{p: rest.Positions[i], n: rest.Normals[i], uv: uv})
		}
	}
	out := &assets.Mesh{Name: strings.TrimSuffix(path.Base(im.in.Path), ".abc"), Layout: assets.StandardLayout, VertexCount: uint32(n)}
	idx := slices.Concat(im.idx...)
	if len(idx) == 0 {
		return nil, fmt.Errorf("%w: no triangles", assets.ErrUnsupported)
	}
	if len(idx) > lim.MaxIndices {
		return nil, fmt.Errorf("%w: %d indices (limit %d)", assets.ErrLimit, len(idx), lim.MaxIndices)
	}
	generateTangents(verts, idx, false)
	first := 0
	for i := len(im.idx) - 1; i >= 0; i-- {
		if len(im.idx[i]) == 0 { // face sets took all of the object's faces
			im.idx, im.mats = slices.Delete(im.idx, i, i+1), slices.Delete(im.mats, i, i+1)
		}
	}
	for slot, tris := range im.idx {
		used := make([]vertex, len(tris))
		for k, i := range tris {
			used[k] = verts[i]
		}
		out.Submeshes = append(out.Submeshes, assets.Submesh{FirstIndex: uint32(first), IndexCount: uint32(len(tris)), Material: uint32(slot), Bounds: bounds(used)})
		first += len(tris)
	}
	out.Materials = im.mats
	out.Bounds = bounds(verts)
	le := binary.LittleEndian
	for _, v := range verts {
		for _, f := range [12]float32{v.p[0], v.p[1], v.p[2], v.n[0], v.n[1], v.n[2], v.uv[0], v.uv[1], v.t[0], v.t[1], v.t[2], v.t[3]} {
			out.Vertices = le.AppendUint32(out.Vertices, canonical(f))
		}
	}
	out.IndexFormat = assets.Index32
	if n <= math.MaxUint16 {
		out.IndexFormat = assets.Index16
	}
	if !im.s.NoLOD && len(out.Submeshes) == 1 && len(idx)/3 >= LODMinTriangles {
		idx = bakeLevels(out, verts, idx)
	}
	out.Indices = indexBytes(out.IndexFormat, idx)
	if !still {
		shape := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Vertices: make([]float32, n*gfx.MeshFullVertexFloats)}
		if out.Baked, err = gfx.BakeVertices(shape, clips); err != nil {
			return nil, err
		}
	}
	return out, out.Validate(lim)
}

// walk gathers the meshes below o.
func (im *alembicImport) walk(o *alembic.Object, chain []*alembic.Xform, depth int) error {
	if err := im.ctx.Err(); err != nil {
		return err
	}
	if o.Hidden() {
		return nil
	}
	x, err := o.Xform()
	if err != nil {
		return err
	}
	if x != nil {
		if !x.Inherits {
			chain = nil
		}
		chain = append(slices.Clone(chain), x)
	}
	switch schema := o.Schema(); schema {
	case "", "AbcGeom_Xform_v3", "AbcGeom_FaceSet_v1":
	case "AbcGeom_PolyMesh_v1", "AbcGeom_SubD_v1":
		if schema == "AbcGeom_SubD_v1" {
			im.in.Warn("%s: a subdivision surface is drawn as its cage", o.Path)
		}
		if err := im.add(o, chain); err != nil {
			return fmt.Errorf("%s: %w", o.Path, err)
		}
	default:
		if x == nil {
			im.other[schema]++
		}
	}
	for _, c := range o.Children {
		if err := im.walk(c, chain, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// slot is the place of the material for a face set or object.
func (im *alembicImport) slot(name string) (int, error) {
	var g assets.GUID
	if text, ok := im.s.Materials[name]; ok {
		var err error
		if g, err = assets.ParseGUID(text); err != nil {
			return 0, fmt.Errorf("%w: the material of %q: %w", assets.ErrUnsupported, name, err)
		}
	}
	i := slices.Index(im.mats, g)
	if i < 0 {
		i = len(im.mats)
		im.mats, im.idx = append(im.mats, g), append(im.idx, nil)
	}
	return i, nil
}

func (im *alembicImport) add(o *alembic.Object, chain []*alembic.Xform) error {
	g := o.Property(".geom")
	if g == nil {
		return corrupt("no geometry")
	}
	part := &cachePart{path: o.Path, chain: chain, p: g.Child("P"), first: im.verts}
	countsOf, indicesOf := g.Child(".faceCounts"), g.Child(".faceIndices")
	if part.p == nil || part.p.Extent != 3 || part.p.Samples == 0 || countsOf == nil || indicesOf == nil {
		return corrupt("no positions or faces")
	}
	if !countsOf.Constant() || !indicesOf.Constant() {
		return fmt.Errorf("%w: the faces change over time, and a baked motion needs the same ones throughout", assets.ErrUnsupported)
	}
	counts, err := countsOf.Ints(0)
	if err != nil {
		return err
	}
	corners, err := indicesOf.Ints(0)
	if err != nil {
		return err
	}
	pos, err := part.pos.read(part.p, nil, 0)
	if err != nil {
		return err
	}
	points, sum := len(pos)/3, 0
	for _, n := range counts {
		if n < 0 || int(n) > len(corners)-sum {
			return corrupt("faces with more corners than there are")
		}
		sum += int(n)
	}
	for _, p := range corners {
		if p < 0 || int(p) >= points {
			return corrupt("a corner at point %d of %d", p, points)
		}
	}
	if points == 0 || sum == 0 {
		im.in.Warn("%s has no faces", o.Path)
		return nil
	}
	if part.n = readParam(g.Child("N")); part.n != nil && (part.n.vals.Extent != 3 || !part.n.fit(len(corners), points, len(counts))) {
		im.in.Warn("%s: its normals do not fit its faces, and are computed", o.Path)
		part.n = nil
	}
	uvs := readParam(g.Child("uv"))
	var uv []float32
	if uvs != nil {
		if uvs.vals.Extent != 2 || !uvs.fit(len(corners), points, len(counts)) {
			im.in.Warn("%s: its texture coordinates do not fit its faces", o.Path)
			uvs = nil
		} else {
			if !uvs.vals.Constant() {
				im.in.Warn("%s: its texture coordinates move; the first ones are kept", o.Path)
			}
			var s floatSample
			if uv, err = s.read(uvs.vals, uvs.index, 0); err != nil {
				return err
			}
		}
	}

	// Which material each face has.
	name := o.Name
	if _, ok := im.s.Materials[name]; !ok {
		name = path.Base(path.Dir(o.Path))
	}
	base, err := im.slot(name)
	if err != nil {
		return err
	}
	slots := make([]int, len(counts))
	for i := range slots {
		slots[i] = base
	}
	for _, c := range o.Children {
		faces := c.Property(".faceset", ".faces")
		if c.Schema() != "AbcGeom_FaceSet_v1" || faces == nil || faces.Samples == 0 {
			continue
		}
		list, err := faces.Ints(0)
		if err != nil {
			return err
		}
		if _, named := im.s.Materials[c.Name]; !named {
			continue
		}
		slot, err := im.slot(c.Name)
		if err != nil {
			return err
		}
		for _, f := range list {
			if f < 0 || int(f) >= len(slots) {
				return corrupt("the face set %q has face %d of %d", c.Name, f, len(slots))
			}
			slots[f] = slot
		}
	}

	turns, err := im.normalKeys(part, corners, counts)
	if err != nil {
		return err
	}
	type key struct {
		point int32
		uv    [2]float32
		turn  uint64
	}
	known := make(map[key]uint32, points)
	at := func(p int32) vec3 { return v64([3]float32(pos[3*p:][:3])) }
	tris := make([][]uint32, len(im.idx))
	corner := 0
	var ring []uint32
	var shape []vec3
	for f, n := range counts {
		ring, shape = ring[:0], shape[:0]
		for range n {
			p := corners[corner]
			k := key{point: p}
			if uvs != nil {
				at := 2 * int(uvs.place(corner, int(p), f))
				k.uv = [2]float32{uv[at], 1 - uv[at+1]} // V runs down in a texture
			}
			if !finite(k.uv[:]...) {
				k.uv = [2]float32{}
			}
			if turns != nil {
				k.turn = turns[corner]
			}
			v, ok := known[k]
			if !ok {
				v = uint32(len(part.point))
				known[k] = v
				part.point, part.uv = append(part.point, p), append(part.uv, k.uv)
				if part.n != nil {
					part.normal = append(part.normal, part.n.place(corner, int(p), f))
				}
			}
			ring, shape = append(ring, v), append(shape, at(p))
			corner++
		}
		for _, t := range triangulate(shape) {
			// The faces of an Alembic file run clockwise.
			tris[slots[f]] = append(tris[slots[f]], ring[t[0]], ring[t[2]], ring[t[1]])
		}
	}
	if im.verts += len(part.point); im.verts > im.in.Limits.MaxVertices {
		return fmt.Errorf("%w: more than %d vertices", assets.ErrLimit, im.in.Limits.MaxVertices)
	}
	for _, t := range tris {
		part.tris = append(part.tris, t...)
	}
	flip, err := part.inverted()
	if err != nil {
		return err
	}
	for s, t := range tris {
		for k := 0; k+2 < len(t); k += 3 {
			if flip {
				t[k+1], t[k+2] = t[k+2], t[k+1]
			}
			for _, v := range t[k : k+3] {
				im.idx[s] = append(im.idx[s], uint32(part.first)+v)
			}
		}
	}
	part.tris = part.tris[:0]
	for _, t := range tris {
		part.tris = append(part.tris, t...)
	}
	for _, v := range part.tris {
		part.flat = append(part.flat, uint32(part.point[v]))
	}
	im.parts = append(im.parts, part)
	return nil
}

// normalKeys gives corners of a point the same number if their normals are
// equal in every sample, so that they can share a vertex.
func (im *alembicImport) normalKeys(part *cachePart, corners, counts []int32) ([]uint64, error) {
	c := part.n
	if c == nil || c.scope != "fvr" && c.scope != "uni" {
		return nil, nil
	}
	face := make([]int32, 0, len(corners))
	for f, n := range counts {
		for range n {
			face = append(face, int32(f))
		}
	}
	keys := make([]uint64, len(face))
	h := fnv.New64a()
	var s floatSample
	var b [20]byte
	samples := c.vals.Samples
	if c.index != nil {
		samples = max(samples, c.index.Samples)
	}
	for i := range samples {
		if i > 0 && c.vals.Same(i, i-1) && (c.index == nil || c.index.Same(min(i, c.index.Samples-1), min(i-1, c.index.Samples-1))) {
			continue
		}
		if err := im.ctx.Err(); err != nil {
			return nil, err
		}
		v, err := s.read(c.vals, c.index, min(i, c.vals.Samples-1))
		if err != nil {
			return nil, err
		}
		for k := range keys {
			at := 3 * int(c.place(k, 0, int(face[k])))
			if at+3 > len(v) {
				return nil, corrupt("sample %d has %d normals", i, len(v)/3)
			}
			binary.LittleEndian.PutUint64(b[:], keys[k])
			for a := range 3 {
				// To about a thousandth, since writers compute them anew.
				binary.LittleEndian.PutUint32(b[8+4*a:], uint32(int32(math.Round(float64(v[at+a])*2048))))
			}
			h.Reset()
			h.Write(b[:])
			keys[k] = h.Sum64()
		}
	}
	return keys, nil
}

// inverted reports whether the triangles face the wrong way in the baked
// mesh: a mirror turns them over, and some writers do not follow the rule.
func (part *cachePart) inverted() (bool, error) {
	m, err := part.matrix(part.p.Sampling.At(0))
	if err != nil {
		return false, err
	}
	mirrored := determinant(&m) < 0
	if part.n == nil {
		return mirrored, nil
	}
	normals, err := part.dir.read(part.n.vals, part.n.index, 0)
	if err != nil {
		return false, err
	}
	pos, sum := part.pos.v, 0.0
	for k := 0; k+2 < len(part.tris); k += 3 {
		var p, n [3]vec3
		for c := range 3 {
			v := part.tris[k+c]
			p[c] = v64([3]float32(pos[3*part.point[v]:][:3]))
			at := 3 * int(part.normal[v])
			if at+3 > len(normals) {
				return false, corrupt("%d normals", len(normals)/3)
			}
			n[c] = v64([3]float32(normals[at:][:3]))
		}
		if d := p[1].sub(p[0]).cross(p[2].sub(p[0])).dot(n[0].add(n[1]).add(n[2])); !math.IsNaN(d) {
			sum += d
		}
	}
	return (sum < 0) != mirrored, nil
}

func determinant(m *alembic.Matrix) float64 {
	return vec3{m[0], m[1], m[2]}.cross(vec3{m[4], m[5], m[6]}).dot(vec3{m[8], m[9], m[10]})
}

func (part *cachePart) matrix(seconds float64) (alembic.Matrix, error) {
	m := alembic.Identity
	for _, x := range part.chain {
		next, err := x.At(seconds)
		if err != nil {
			return m, err
		}
		m = m.Mul(&next)
	}
	return m, nil
}

// clips are the motions to bake, with the file's own rate if the settings
// name none.
func (im *alembicImport) clips() ([]gfx.VertexClip, error) {
	first, last, step := math.Inf(1), math.Inf(-1), math.Inf(1)
	see := func(p *alembic.Property) {
		if p == nil || p.Constant() {
			return
		}
		n := p.Samples
		first, last = min(first, p.Sampling.At(0)), max(last, p.Sampling.At(n-1))
		if s := p.Sampling.Step(); s > 0 {
			step = min(step, s)
			return
		}
		for i := 1; i < n; i++ {
			if d := p.Sampling.At(i) - p.Sampling.At(i-1); d > 1e-4 {
				step = min(step, d)
			}
		}
	}
	for _, part := range im.parts {
		see(part.p)
		if part.n != nil {
			see(part.n.vals)
			see(part.n.index)
		}
		for _, x := range part.chain {
			see(x.Times())
		}
	}
	list := im.s.Clips
	if !(last > first) {
		first, last, step = 0, 0, 1
		list = nil // it stands still
	}
	rate := im.s.Rate
	if rate == 0 {
		rate = min(1/step, 240)
		if whole := math.Round(rate); math.Abs(rate-whole) < 1e-3 {
			rate = whole
		}
	}
	if len(list) == 0 {
		list = []AlembicClip{{Name: "cache", Start: first, End: last, Loop: im.s.Loop}}
	}
	var out []gfx.VertexClip
	for _, c := range list {
		if c.Name == "" || !(c.End >= c.Start) || c.End-c.Start > 1e6 || c.End < first || c.Start > last {
			return nil, fmt.Errorf("%w: the clip %q from %v to %v s; the file has %v to %v s", assets.ErrUnsupported, c.Name, c.Start, c.End, first, last)
		}
		clip := gfx.VertexClip{Name: c.Name, Steps: int(math.Round((c.End-c.Start)*rate)) + 1, Rate: float32(rate), Loop: c.Loop,
			Step: func(i int, s *gfx.VertexStep) error { return im.step(c.Start+float64(i)/rate, s) }}
		if c.Loop && clip.Steps > 2 {
			same, err := im.closes(c.Start, c.Start+float64(clip.Steps-1)/rate)
			if err != nil {
				return nil, err
			}
			if same {
				clip.Steps-- // the last step is the first again
			}
		}
		out = append(out, clip)
	}
	return out, nil
}

// closes reports whether the file looks the same at two times.
func (im *alembicImport) closes(a, b float64) (bool, error) {
	var at [2][]mgl32.Vec3
	size := float32(0)
	for k, seconds := range []float64{a, b} {
		s := gfx.VertexStep{Positions: make([]mgl32.Vec3, im.verts), Normals: make([]mgl32.Vec3, im.verts), Tangents: make([]mgl32.Vec3, im.verts)}
		if err := im.step(seconds, &s); err != nil {
			return false, err
		}
		at[k] = s.Positions
	}
	for i, p := range at[0] {
		size = max(size, p.Sub(at[0][0]).Len(), at[1][i].Sub(at[1][0]).Len())
	}
	for i, p := range at[0] {
		if p.Sub(at[1][i]).Len() > size*1e-3 {
			return false, nil
		}
	}
	return true, nil
}

// step fills in where all vertices are at a time.
func (im *alembicImport) step(seconds float64, s *gfx.VertexStep) error {
	if err := im.ctx.Err(); err != nil {
		return err
	}
	s.Tangents = s.Tangents[:im.verts]
	for _, part := range im.parts {
		if err := part.step(seconds, im.s.Scale, s); err != nil {
			return fmt.Errorf("%s: %w", part.path, err)
		}
	}
	return nil
}

func (part *cachePart) step(seconds, scale float64, s *gfx.VertexStep) error {
	m, err := part.matrix(seconds)
	if err != nil {
		return err
	}
	pos, posNext, share, err := blendSamples(part.p, nil, seconds, &part.pos, &part.posNext)
	if err != nil {
		return err
	}
	points := len(pos) / 3
	x, y, z := vec3{m[0], m[1], m[2]}, vec3{m[4], m[5], m[6]}, vec3{m[8], m[9], m[10]}
	move := vec3{m[12], m[13], m[14]}
	placed := make([]vec3, points)
	for p := range placed {
		v := mixed(pos, posNext, p, share)
		placed[p] = x.scale(v[0]).add(y.scale(v[1])).add(z.scale(v[2])).add(move).scale(scale)
	}
	n := len(part.point)
	positions, normals, tangents := s.Positions[part.first:][:n], s.Normals[part.first:][:n], s.Tangents[part.first:][:n]
	for v, p := range part.point {
		if int(p) >= points {
			return corrupt("a sample of %d points for a mesh with more", points)
		}
		positions[v] = v32(placed[p])
	}
	if part.n != nil {
		dir, dirNext, share, err := blendSamples(part.n.vals, part.n.index, seconds, &part.dir, &part.dirNext)
		if err != nil {
			return err
		}
		// The cofactors turn a normal without an inverse.
		yz, zx, xy := y.cross(z), z.cross(x), x.cross(y)
		sign := 1.0
		if x.dot(yz) < 0 {
			sign = -1
		}
		for v, at := range part.normal {
			if 3*int(at)+3 > len(dir) {
				return corrupt("a sample of %d normals for a mesh with more", len(dir)/3)
			}
			d := mixed(dir, dirNext, int(at), share)
			unit, ok := yz.scale(d[0]).add(zx.scale(d[1])).add(xy.scale(d[2])).normalize()
			if !ok {
				unit = vec3{0, 1, 0}
			}
			normals[v] = v32(unit.scale(sign))
		}
	} else {
		sums := make([]vec3, points)
		for k := 0; k+2 < len(part.flat); k += 3 {
			a, b, c := part.flat[k], part.flat[k+1], part.flat[k+2]
			area := placed[b].sub(placed[a]).cross(placed[c].sub(placed[a]))
			for _, p := range [3]uint32{a, b, c} {
				sums[p] = sums[p].add(area)
			}
		}
		for v, p := range part.point {
			unit, ok := sums[p].normalize()
			if !ok {
				unit = vec3{0, 1, 0}
			}
			normals[v] = v32(unit)
		}
	}
	along := make([]vec3, n)
	for k := 0; k+2 < len(part.tris); k += 3 {
		t := part.tris[k : k+3]
		p0 := placed[part.point[t[0]]]
		e1, e2 := placed[part.point[t[1]]].sub(p0), placed[part.point[t[2]]].sub(p0)
		u0, u1, u2 := part.uv[t[0]], part.uv[t[1]], part.uv[t[2]]
		du1, dv1 := float64(u1[0])-float64(u0[0]), float64(u1[1])-float64(u0[1])
		du2, dv2 := float64(u2[0])-float64(u0[0]), float64(u2[1])-float64(u0[1])
		det := mul(du1, dv2) - mul(du2, dv1)
		if math.Abs(det) < 1e-20 {
			continue
		}
		d := e1.scale(dv2).sub(e2.scale(dv1)).scale(1 / det)
		for _, v := range t {
			along[v] = along[v].add(d)
		}
	}
	for v := range along {
		n := v64(normals[v])
		t, ok := along[v].sub(n.scale(n.dot(along[v]))).normalize()
		if !ok {
			t = anyPerpendicular(n)
		}
		tangents[v] = v32(t)
	}
	return nil
}

// blendSamples reads the samples around a time.
func blendSamples(p, index *alembic.Property, seconds float64, a, b *floatSample) (at, next []float32, share float64, err error) {
	i, share := p.Around(seconds)
	if b.valid && b.at == i {
		*a, *b = *b, *a // the time went on by a sample
	}
	if at, err = a.read(p, index, i); err != nil || share == 0 {
		return at, at, 0, err
	}
	if next, err = b.read(p, index, i+1); err == nil && len(next) != len(at) {
		err = corrupt("samples of %d and %d numbers", len(at), len(next))
	}
	return at, next, share, err
}

func mixed(a, b []float32, i int, share float64) vec3 {
	v := v64([3]float32(a[3*i:][:3]))
	if share > 0 {
		v = v.add(v64([3]float32(b[3*i:][:3])).sub(v).scale(share))
	}
	return v
}

// triangulate cuts a polygon into triangles by its corners: ears where it is
// not convex.
func triangulate(p []vec3) [][3]int {
	n := len(p)
	if n < 3 {
		return nil
	}
	if n == 3 {
		return [][3]int{{0, 1, 2}}
	}
	var normal vec3 // Newell's
	for i := range p {
		a, b := p[i], p[(i+1)%n]
		normal = normal.add(vec3{mul(a[1]-b[1], a[2]+b[2]), mul(a[2]-b[2], a[0]+b[0]), mul(a[0]-b[0], a[1]+b[1])})
	}
	left := make([]int, n)
	for i := range left {
		left[i] = i
	}
	turn := func(a, b, c int) float64 { return p[b].sub(p[a]).cross(p[c].sub(p[a])).dot(normal) }
	out := make([][3]int, 0, n-2)
	for len(left) > 3 {
		best, sharp := -1, math.Inf(1)
		for i := range left {
			m := len(left)
			a, b, c := left[(i+m-1)%m], left[i], left[(i+1)%m]
			if n <= 1024 && turn(a, b, c) <= 0 {
				continue
			}
			inside := false
			if n <= 1024 {
				for _, q := range left {
					if q != a && q != b && q != c && turn(a, b, q) >= 0 && turn(b, c, q) >= 0 && turn(c, a, q) >= 0 {
						inside = true
						break
					}
				}
			}
			if inside {
				continue
			}
			// The shortest cut makes the best triangles.
			if d := p[a].sub(p[c]); d.dot(d) < sharp*(1-1e-9) {
				best, sharp = i, d.dot(d)
			}
			if n > 64 {
				break
			}
		}
		if best < 0 {
			best = 1 // flat or crossed: any cut will do
		}
		m := len(left)
		out = append(out, [3]int{left[(best+m-1)%m], left[best], left[(best+1)%m]})
		left = slices.Delete(left, best, best+1)
	}
	return append(out, [3]int(left))
}
