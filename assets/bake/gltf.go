package bake

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"

	"github.com/trogonengine/trogon/assets/bake/meshopt"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// GLTFSettings are a glTF source's import settings, in its .meta "settings"
// object.
type GLTFSettings struct {
	// Scale multiplies positions, translations and light ranges. Zero
	// means 1. glTF and the engine use metres. Set Scale for sources
	// authored at another scale.
	Scale float64 `json:"scale,omitempty"`
	// Compression is the texture compression, as in
	// [TextureSettings]: "auto" (the default), "none", "bc1", "bc7",
	// "etc2" or "astc4x4", "astc6x6", "astc8x8". Normal maps always use
	// BC5 (EAC RG11 on a mobile target) under "auto".
	Compression string `json:"compression,omitempty"`
	// MaxTextureSize halves textures until both edges fit; 0 means the
	// limits table's maximum.
	MaxTextureSize uint32 `json:"max_texture_size,omitempty"`
	// NoLOD turns off the level-of-detail chain and meshlets (decision
	// 0018) that a mesh of one primitive and at least LODMinTriangles
	// triangles is baked with.
	NoLOD bool `json:"no_lod,omitempty"`
}

// LODMinTriangles is the size from which a mesh is baked with a LOD chain
// and meshlets; its coarsest level keeps at least an eighth of it.
const LODMinTriangles = 2048

// GLTFImporter imports glTF 2.0 files (.gltf with external or embedded
// buffers, and .glb). See the package documentation for what it bakes.
type GLTFImporter struct{}

// Name implements [Importer].
func (GLTFImporter) Name() string { return "gltf" }

// Version implements [Importer]. Bump it whenever the output changes.
func (GLTFImporter) Version() int { return 12 }

// Extensions implements [Importer].
func (GLTFImporter) Extensions() []string { return []string{".glb", ".gltf"} }

// Import implements [Importer].
func (GLTFImporter) Import(ctx context.Context, in *ImportContext) error {
	im, err := openGLTF(ctx, in)
	if err != nil {
		return err
	}
	defer im.codec.close()
	if err := im.decompress(); err != nil {
		return im.failed(err)
	}
	if err := im.run(); err != nil {
		return im.failed(err)
	}
	return nil
}

// openGLTF reads the document of in and checks its structure.
func openGLTF(ctx context.Context, in *ImportContext) (*gltfImport, error) {
	s := GLTFSettings{}
	if err := in.DecodeSettings(&s); err != nil {
		return nil, err
	}
	if s.Scale == 0 {
		s.Scale = 1
	}
	if !(s.Scale > 0) || math.IsInf(s.Scale, 0) {
		return nil, fmt.Errorf("%w: %s: scale %v", assets.ErrUnsupported, in.Path, s.Scale)
	}
	if int64(len(in.Source)) > in.Limits.MaxFileBytes {
		return nil, fmt.Errorf("%w: %s is %d bytes", assets.ErrLimit, in.Path, len(in.Source))
	}
	doc := new(gltf.Document)
	if err := decodeGLTF(in, doc); err != nil {
		if bytes.HasPrefix(in.Source, []byte("version https://git-lfs")) {
			return nil, fmt.Errorf("%w: %s is a Git LFS pointer, not glTF data; run git lfs pull", assets.ErrUnsupported, in.Path)
		}
		var ae assets.Error
		if errors.As(err, &ae) || errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s: %w", in.Path, err)
		}
		return nil, fmt.Errorf("%w: %s: %v", assets.ErrCorrupt, in.Path, err)
	}
	im := &gltfImport{ctx: ctx, in: in, doc: doc, s: s, lim: in.Limits, texSeen: map[texKey]bool{}}
	if err := im.check(); err != nil {
		return nil, im.failed(err)
	}
	return im, nil
}

func (im *gltfImport) failed(err error) error { return fmt.Errorf("%s: %w", im.in.Path, err) }

// gltfFS lets the glTF decoder read external buffers through the import
// context, so they are confined to the asset root and recorded as
// dependencies. The decoder only calls ReadFile.
type gltfFS struct{ in *ImportContext }

func (f gltfFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
}

func (f gltfFS) ReadFile(name string) ([]byte, error) {
	if strings.Contains(name, ":") {
		return nil, fmt.Errorf("%w: external URI %q; buffers must be files beside the glTF or embedded", assets.ErrUnsupported, name)
	}
	p, err := f.in.Resolve(name)
	if err != nil {
		return nil, err
	}
	return f.in.ReadFile(p)
}

// texClass is how an image is baked for the slot that uses it.
type texClass uint8

const (
	texSRGB   texClass = iota // base colour, emissive
	texLinear                 // metallic-roughness, occlusion
	texNormal                 // tangent-space normal map
)

func (c texClass) String() string {
	return [...]string{"srgb", "linear", "normal"}[c]
}

type texKey struct {
	image int
	class texClass
}

type gltfImport struct {
	ctx   context.Context
	in    *ImportContext
	doc   *gltf.Document
	s     GLTFSettings
	lim   assets.Limits
	codec codecs
	// listing collects the names of the outputs when only those are wanted.
	listing *Listing

	influences  map[int][]assets.Influence
	cameras     []assets.ModelCamera
	nodeLights  map[int]*assets.ModelLight // by glTF node, before scene selection
	radii       map[assets.GUID]float64
	morphs      map[int]morphInfo         // by glTF mesh
	reach       map[assets.GUID][]float64 // by baked mesh, of each target
	deltas      int                       // vertices moved by morph targets so far
	keys        int
	layers      []layerMaps
	textures    []texKey // in first-use order
	texSeen     map[texKey]bool
	basisImages map[int]bool // KHR_texture_basisu requires a Basis KTX2 container
	defMat      bool         // the default material is used
	vertices    int          // vertices read so far, in all primitives
	indices     int          // indices read so far
	warned      map[string]bool
	// uvByMaterial caches materialUV.
	uvByMaterial map[int][2]uvTransform
	// The part of each mesh's, material's and image's sub-asset name after
	// the kind; see ids.
	meshID, materialID, imageID []string
}

// IDExtra is the glTF extras key that names a mesh, material or image for
// good. Its sub-asset is then "mesh/id/<id>" and not "mesh/<i>", so scenes
// keep their references when the authoring tool reorders or renames things.
const IDExtra = "trogon_id"

// ids returns the name of each of n elements of one kind: "id/<id>" where
// its extras hold an [IDExtra] of 1 to 64 letters, digits, '-' and '_', and
// its index elsewhere.
func (im *gltfImport) ids(kind string, n int, extras func(int) any) []string {
	out, used := make([]string, n), map[string]int{}
	for i := range out {
		out[i] = strconv.Itoa(i)
		x, _ := extras(i).(map[string]any)
		v, ok := x[IDExtra]
		if !ok {
			continue
		}
		id, _ := v.(string)
		if id == "" || len(id) > 64 || strings.Trim(id, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" {
			im.warn(fmt.Sprintf("%s %d", kind, i), "%s %d: %s %q is not 1 to 64 letters, digits, '-' or '_'; ignored", kind, i, IDExtra, fmt.Sprint(v))
			continue
		}
		if j, dup := used[id]; dup {
			im.warn(fmt.Sprintf("%s %d", kind, i), "%s %d: %s %q is also that of %s %d; ignored", kind, i, IDExtra, id, kind, j)
			continue
		}
		used[id] = i
		out[i] = "id/" + id
	}
	return out
}

func (im *gltfImport) warn(element string, format string, args ...any) {
	im.report(GLTFLoss, element, "Adjust this element to the supported glTF subset and re-export.", format, args...)
}

func (im *gltfImport) report(code, element, action, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if im.warned == nil {
		im.warned = map[string]bool{}
	}
	if !im.warned[msg] {
		im.warned[msg] = true
		im.in.warnings = append(im.in.warnings, Warning{Code: code, Element: element, Reason: msg, Action: action})
	}
}

func corrupt(format string, args ...any) error {
	return fmt.Errorf("%w: %s", assets.ErrCorrupt, fmt.Sprintf(format, args...))
}

// check validates what the gltfImport relies on before it reads or
// allocates anything sized by the file (§15.15).
func (im *gltfImport) check() error {
	gltfSupported := []string{
		punctualLights, dracoExt, meshoptExt, basisExt,
		"KHR_materials_clearcoat",
		"KHR_materials_specular",
		"KHR_materials_unlit",
		"KHR_materials_anisotropy",
		"KHR_materials_sheen",
		"KHR_materials_volume",
		"KHR_materials_dispersion",
		"KHR_materials_iridescence",
		"KHR_materials_emissive_strength",
		"KHR_materials_ior",
		"KHR_materials_transmission",
		"KHR_mesh_quantization",
		"KHR_texture_transform",
	}

	d := im.doc
	for _, e := range d.ExtensionsRequired {
		if !slices.Contains(gltfSupported, e) {
			return requiredExtension(e)
		}
	}
	for _, e := range d.ExtensionsUsed {
		if !slices.Contains(gltfSupported, e) && !slices.Contains(d.ExtensionsRequired, e) {
			im.report(OptionalExtension, e, "Provide a glTF core fallback or remove the optional extension.", "extension %s is not supported; ignored", e)
		}
	}
	limit := im.lim.MaxGLTFElements
	for _, c := range []struct {
		name string
		n    int
	}{
		{"skins", len(d.Skins)}, {"animations", len(d.Animations)}, {"accessors", len(d.Accessors)}, {"bufferViews", len(d.BufferViews)}, {"buffers", len(d.Buffers)},
		{"cameras", len(d.Cameras)}, {"images", len(d.Images)}, {"materials", len(d.Materials)}, {"meshes", len(d.Meshes)},
		{"nodes", len(d.Nodes)}, {"samplers", len(d.Samplers)}, {"scenes", len(d.Scenes)}, {"textures", len(d.Textures)},
	} {
		if c.n > limit {
			return fmt.Errorf("%w: %d %s (limit %d)", assets.ErrLimit, c.n, c.name, limit)
		}
	}
	for i, m := range d.Meshes {
		if m == nil {
			return corrupt("mesh %d is null", i)
		}
		if len(m.Primitives) > im.lim.MaxSubmeshes {
			return fmt.Errorf("%w: mesh %d has %d primitives (limit %d)", assets.ErrLimit, i, len(m.Primitives), im.lim.MaxSubmeshes)
		}
		for j, p := range m.Primitives {
			if p == nil {
				return corrupt("mesh %d primitive %d is null", i, j)
			}
			if p.Material != nil && (*p.Material < 0 || *p.Material >= len(d.Materials)) {
				return corrupt("mesh %d primitive %d uses material %d of %d", i, j, *p.Material, len(d.Materials))
			}
		}
	}
	if err := im.readCameras(); err != nil {
		return err
	}
	lights, err := im.readLights()
	if err != nil {
		return err
	}
	if len(lights) > 0 {
		im.nodeLights = make(map[int]*assets.ModelLight)
	}
	for i, n := range d.Nodes {
		if n == nil {
			return corrupt("node %d is null", i)
		}
		if n.Camera != nil && (*n.Camera < 0 || *n.Camera >= len(im.cameras)) {
			return corrupt("node %d uses camera %d of %d", i, *n.Camera, len(im.cameras))
		}
		if ext, ok := n.Extensions[punctualLights]; ok {
			var ref struct {
				Light *int `json:"light"`
			}
			if err := readLightExtension(ext, &ref); err != nil || ref.Light == nil {
				return corrupt("node %d has an invalid %s light reference", i, punctualLights)
			}
			if *ref.Light < 0 || *ref.Light >= len(lights) {
				return corrupt("node %d uses light %d of %d", i, *ref.Light, len(lights))
			}
			im.nodeLights[i] = &lights[*ref.Light]
		}
		if n.Mesh != nil && (*n.Mesh < 0 || *n.Mesh >= len(d.Meshes)) {
			return corrupt("node %d uses mesh %d of %d", i, *n.Mesh, len(d.Meshes))
		}
		for _, c := range n.Children {
			if c < 0 || c >= len(d.Nodes) {
				return corrupt("node %d has child %d of %d", i, c, len(d.Nodes))
			}
		}
	}
	basisOptional := !slices.Contains(d.ExtensionsRequired, basisExt)
	var missingNode bool
	for i, t := range d.Textures {
		if t == nil {
			return corrupt("texture %d is null", i)
		}
		if ext, ok := t.Extensions[basisExt]; ok {
			var ref struct {
				Source *int `json:"source"`
			}
			if readLightExtension(ext, &ref) != nil || ref.Source == nil || *ref.Source < 0 || *ref.Source >= len(d.Images) || d.Images[*ref.Source] == nil {
				return corrupt("invalid Basis source on texture %d", i)
			}
			if im.basisImages == nil {
				im.basisImages = make(map[int]bool)
				if basisOptional {
					_, err := exec.LookPath("node")
					missingNode = err != nil
				}
			}
			if missingNode && t.Source != nil {
				im.warn(basisExt, "%s unavailable, using core fallback", basisExt)
			} else {
				t.Source = ref.Source
				im.basisImages[*t.Source] = true
			}
		}
		if t.Source != nil && (*t.Source < 0 || *t.Source >= len(d.Images) || d.Images[*t.Source] == nil) {
			return corrupt("texture %d uses image %d of %d", i, *t.Source, len(d.Images))
		}
		if t.Sampler != nil && (*t.Sampler < 0 || *t.Sampler >= len(d.Samplers) || d.Samplers[*t.Sampler] == nil) {
			return corrupt("texture %d uses sampler %d of %d", i, *t.Sampler, len(d.Samplers))
		}
	}
	im.layers = make([]layerMaps, len(d.Materials))
	for i, m := range d.Materials {
		if m == nil {
			return corrupt("material %d is null", i)
		}
		if err := im.layers[i].read(m); err != nil {
			return fmt.Errorf("material %d: %w", i, err)
		}
	}
	return im.checkNodeTree()
}

// checkNodeTree rejects node cycles and nodes with two parents: glTF
// nodes form a forest (§15.15).
func (im *gltfImport) checkNodeTree() error {
	parent := make([]int, len(im.doc.Nodes))
	for i := range parent {
		parent[i] = -1
	}
	for i, n := range im.doc.Nodes {
		for _, c := range n.Children {
			if c == i {
				return corrupt("node %d is its own child", i)
			}
			if parent[c] >= 0 {
				return corrupt("node %d has two parents, %d and %d", c, parent[c], i)
			}
			parent[c] = i
		}
	}
	// With one parent each, a cycle is a parent chain that never ends.
	for i := range parent {
		steps := 0
		for p := parent[i]; p >= 0; p = parent[p] {
			if steps++; steps > len(parent) {
				return corrupt("node %d is in a cycle", i)
			}
		}
	}
	return nil
}

// accessor returns accessor i after checking that its count is within
// maxCount and that its data lies inside its buffer views, so the
// modeler's reads cannot over-allocate or run past a buffer.
func (im *gltfImport) accessor(i, maxCount int) (*gltf.Accessor, error) {
	d := im.doc
	if i < 0 || i >= len(d.Accessors) || d.Accessors[i] == nil {
		return nil, corrupt("accessor %d of %d", i, len(d.Accessors))
	}
	a := d.Accessors[i]
	if a.Count < 0 || a.Count > maxCount {
		return nil, fmt.Errorf("%w: accessor %d has %d elements (limit %d)", assets.ErrLimit, i, a.Count, maxCount)
	}
	elem := gltf.SizeOfElement(a.ComponentType, a.Type)
	if elem <= 0 {
		return nil, corrupt("accessor %d has component type %d and type %d", i, a.ComponentType, a.Type)
	}
	if a.BufferView != nil {
		if err := im.checkView(*a.BufferView, a.ByteOffset, a.Count, elem); err != nil {
			return nil, fmt.Errorf("accessor %d: %w", i, err)
		}
	}
	if sp := a.Sparse; sp != nil {
		if sp.Count < 0 || sp.Count > a.Count {
			return nil, corrupt("accessor %d has %d sparse elements of %d", i, sp.Count, a.Count)
		}
		if err := im.checkView(sp.Indices.BufferView, sp.Indices.ByteOffset, sp.Count, sp.Indices.ComponentType.ByteSize()); err != nil {
			return nil, fmt.Errorf("accessor %d sparse indices: %w", i, err)
		}
		if err := im.checkView(sp.Values.BufferView, sp.Values.ByteOffset, sp.Count, elem); err != nil {
			return nil, fmt.Errorf("accessor %d sparse values: %w", i, err)
		}
	}
	return a, nil
}

func (im *gltfImport) checkView(v, off, count, elem int) error {
	d := im.doc
	if v < 0 || v >= len(d.BufferViews) || d.BufferViews[v] == nil {
		return corrupt("buffer view %d of %d", v, len(d.BufferViews))
	}
	bv := d.BufferViews[v]
	if bv.Buffer < 0 || bv.Buffer >= len(d.Buffers) || d.Buffers[bv.Buffer] == nil {
		return corrupt("buffer view %d uses buffer %d of %d", v, bv.Buffer, len(d.Buffers))
	}
	if elem <= 0 || off < 0 || bv.ByteOffset < 0 || bv.ByteLength < 0 || bv.ByteStride < 0 ||
		bv.ByteOffset > len(d.Buffers[bv.Buffer].Data)-bv.ByteLength {
		return corrupt("buffer view %d lies outside its buffer", v)
	}
	if count == 0 {
		return nil
	}
	stride := cmp.Or(bv.ByteStride, elem)
	if off > bv.ByteLength || elem > bv.ByteLength-off || count-1 > (bv.ByteLength-off-elem)/stride {
		return corrupt("buffer view %d is %d bytes, too short for %d elements", v, bv.ByteLength, count)
	}
	return nil
}

// nameParts sets the names of the sub-assets.
func (im *gltfImport) nameParts() {
	im.meshID = im.ids("mesh", len(im.doc.Meshes), func(i int) any { return im.doc.Meshes[i].Extras })
	im.materialID = im.ids("material", len(im.doc.Materials), func(i int) any { return im.doc.Materials[i].Extras })
	im.imageID = im.ids("image", len(im.doc.Images), func(i int) any {
		if im.doc.Images[i] == nil {
			return nil // an error only if something uses it
		}
		return im.doc.Images[i].Extras
	})
}

func (im *gltfImport) run() error {
	im.nameParts()
	im.influences = make(map[int][]assets.Influence)
	im.radii = make(map[assets.GUID]float64)
	im.morphs = make(map[int]morphInfo)
	im.reach = make(map[assets.GUID][]float64)
	im.uvByMaterial = make(map[int][2]uvTransform)
	meshes := make([]assets.GUID, len(im.doc.Meshes))
	for i, m := range im.doc.Meshes {
		if err := im.ctx.Err(); err != nil {
			return err
		}
		mesh, err := im.mesh(i, m)
		if err != nil {
			return err
		}
		if mesh != nil {
			meshes[i] = im.in.Emit("mesh/"+im.meshID[i], mesh)
			im.radii[meshes[i]] = meshRadius(mesh.Bounds)
			im.reach[meshes[i]] = im.morphs[i].reach
		}
	}
	for i, m := range im.doc.Materials {
		mat, err := im.material(i, m)
		if err != nil {
			return materialError(i, err)
		}
		im.in.Emit("material/"+im.materialID[i], mat)
	}
	if im.defMat {
		m := assets.DefaultMaterial()
		m.Name = "default"
		im.in.Emit("material/default", &m)
	}
	for _, k := range im.textures {
		if err := im.ctx.Err(); err != nil {
			return err
		}
		if err := im.texture(k); err != nil {
			return err
		}
	}
	model, err := im.model(meshes)
	if err != nil {
		return err
	}
	im.in.Emit("", model)

	return nil
}

func materialError(i int, err error) error { return fmt.Errorf("material %d: %w", i, err) }

// materialGUID returns the material GUID a primitive draws with.
func (im *gltfImport) materialGUID(p *gltf.Primitive) assets.GUID {
	if p.Material == nil {
		im.defMat = true
		return im.in.GUIDOf(assets.KindMaterial, "material/default")
	}
	return im.in.GUIDOf(assets.KindMaterial, "material/"+im.materialID[*p.Material])
}

type vertex struct {
	influence assets.Influence
	p, n      [3]float32
	uv, uv1   [2]float32
	t         [4]float32
	color     [4]float32 // linear RGBA; white where the file has none
}

// mesh bakes glTF mesh i: one vertex and index buffer, a submesh per
// triangle primitive. It returns nil for a mesh with no triangles.
func (im *gltfImport) mesh(i int, m *gltf.Mesh) (*assets.Mesh, error) {
	name := cmp.Or(m.Name, fmt.Sprintf("mesh/%d", i))
	var (
		verts []vertex
		idx   []uint32
		out   = &assets.Mesh{Name: name, Layout: assets.StandardLayout}
	)
	var parts []part
	for _, p := range m.Primitives {
		if p.Mode != gltf.PrimitiveTriangles && p.Mode != gltf.PrimitiveTriangleStrip && p.Mode != gltf.PrimitiveTriangleFan {
			continue // not baked
		}
		if _, ok := p.Attributes[gltf.TEXCOORD_1]; ok {
			out.Layout |= assets.AttrUV1
		}
		if _, ok := p.Attributes[gltf.COLOR_0]; ok {
			out.Layout |= assets.AttrColor
		}
	}
	for j, p := range m.Primitives {
		pv, pi, source, err := im.primitive(name, j, p)
		if err != nil {
			return nil, fmt.Errorf("mesh %q primitive %d: %w", name, j, err)
		}
		if len(pi) == 0 {
			continue
		}
		if len(verts)+len(pv) > im.lim.MaxVertices || len(idx)+len(pi) > im.lim.MaxIndices {
			return nil, fmt.Errorf("%w: mesh %q is over %d vertices or %d indices", assets.ErrLimit, name, im.lim.MaxVertices, im.lim.MaxIndices)
		}
		mat := im.materialGUID(p)
		slot := slices.Index(out.Materials, mat)
		if slot < 0 {
			slot = len(out.Materials)
			out.Materials = append(out.Materials, mat)
		}
		base := uint32(len(verts))
		sub := assets.Submesh{FirstIndex: uint32(len(idx)), IndexCount: uint32(len(pi)), Material: uint32(slot), Bounds: bounds(pv)}
		if _, ok := p.Attributes[gltf.JOINTS_0]; ok {
			for _, v := range pv {
				im.influences[i] = append(im.influences[i], v.influence)
			}
		}
		parts = append(parts, part{p: p, index: j, base: len(verts), verts: pv, source: source})
		verts = append(verts, pv...)
		for _, x := range pi {
			idx = append(idx, base+x)
		}
		out.Submeshes = append(out.Submeshes, sub)
	}
	if len(idx) == 0 {
		im.warn(fmt.Sprintf("mesh %q", name), "mesh %q has no triangles; not baked", name)
		return nil, nil
	}
	if n := len(im.influences[i]); n != 0 && n != len(verts) {
		return nil, corrupt("partial skin attributes on mesh %d", i)
	}
	out.VertexCount = uint32(len(verts))
	out.Bounds = bounds(verts)
	out.Vertices = make([]byte, 0, len(verts)*int(out.Layout.Stride()))
	le := binary.LittleEndian
	put := func(fs ...float32) {
		for _, f := range fs {
			out.Vertices = le.AppendUint32(out.Vertices, canonical(f))
		}
	}
	for _, v := range verts {
		put(v.p[0], v.p[1], v.p[2], v.n[0], v.n[1], v.n[2], v.uv[0], v.uv[1], v.t[0], v.t[1], v.t[2], v.t[3])
		if out.Layout.Has(assets.AttrUV1) {
			put(v.uv1[0], v.uv1[1])
		}
		if out.Layout.Has(assets.AttrColor) {
			put(v.color[0], v.color[1], v.color[2], v.color[3])
		}
	}
	out.IndexFormat = assets.Index32
	if len(verts) <= math.MaxUint16 {
		out.IndexFormat = assets.Index16
	}
	if !im.s.NoLOD && len(out.Submeshes) == 1 && len(idx)/3 >= LODMinTriangles {
		idx = bakeLevels(out, verts, idx)
	}
	out.Indices = indexBytes(out.IndexFormat, idx)
	if err := im.morphTargets(i, m, out, parts); err != nil {
		return nil, err
	}
	return out, out.Validate(im.lim)
}

// canonical returns f's bits with -0 as +0, so equal values bake to equal
// bytes.
func canonical(f float32) uint32 {
	if f == 0 {
		return 0
	}
	return math.Float32bits(f)
}

func bounds(vs []vertex) assets.AABB {
	if len(vs) == 0 {
		return assets.AABB{}
	}
	b := assets.AABB{Min: vs[0].p, Max: vs[0].p}
	for _, v := range vs[1:] {
		for k := range 3 {
			b.Min[k] = min(b.Min[k], v.p[k])
			b.Max[k] = max(b.Max[k], v.p[k])
		}
	}
	return b
}

// primitive reads one primitive as a triangle list. Strips and fans are
// converted; points and lines are skipped with a warning. The last result is
// the vertex each one is a copy of, or nil if they are the file's.
func (im *gltfImport) primitive(mesh string, j int, p *gltf.Primitive) ([]vertex, []uint32, []uint32, error) {
	switch p.Mode {
	case gltf.PrimitiveTriangles, gltf.PrimitiveTriangleStrip, gltf.PrimitiveTriangleFan:
	default:
		im.warn(fmt.Sprintf("mesh %q primitive %d", mesh, j), "mesh %q primitive %d: %s primitives not baked; only triangles are drawn", mesh, j, p.Mode)
		return nil, nil, nil, nil
	}
	pa, ok := p.Attributes[gltf.POSITION]
	if !ok {
		im.warn(fmt.Sprintf("mesh %q primitive %d", mesh, j), "mesh %q primitive %d has no POSITION; skipped", mesh, j)
		return nil, nil, nil, nil
	}
	acr, err := im.accessor(pa, im.lim.MaxVertices)
	if err != nil {
		return nil, nil, nil, err
	}
	// Primitives may share accessors, so the limit also holds for the
	// file as a whole, checked before reading.
	if im.vertices += acr.Count; im.vertices > im.lim.MaxVertices {
		return nil, nil, nil, fmt.Errorf("%w: the file has over %d vertices", assets.ErrLimit, im.lim.MaxVertices)
	}
	pos, err := im.vec3s(acr, "POSITION", modeler.ReadPosition)
	if err != nil {
		return nil, nil, nil, err
	}
	n := len(pos)
	verts := make([]vertex, n)
	sc := im.s.Scale
	for i, q := range pos {
		if !finite(q[:]...) {
			return nil, nil, nil, corrupt("POSITION %d is not finite", i)
		}
		verts[i].p = [3]float32{float32(mul(float64(q[0]), sc)), float32(mul(float64(q[1]), sc)), float32(mul(float64(q[2]), sc))}
		verts[i].color = [4]float32{1, 1, 1, 1}
	}

	var idx []uint32
	if p.Indices != nil {
		a, err := im.accessor(*p.Indices, im.lim.MaxIndices)
		if err != nil {
			return nil, nil, nil, err
		}
		if im.indices += a.Count; im.indices > im.lim.MaxIndices {
			return nil, nil, nil, fmt.Errorf("%w: the file has over %d indices", assets.ErrLimit, im.lim.MaxIndices)
		}
		if idx, err = modeler.ReadIndices(im.doc, a, nil); err != nil {
			return nil, nil, nil, corrupt("indices: %v", err)
		}
		for k, x := range idx {
			if int64(x) >= int64(n) {
				return nil, nil, nil, corrupt("index %d is %d, past %d vertices", k, x, n)
			}
		}
	} else {
		idx = make([]uint32, n)
		for k := range idx {
			idx[k] = uint32(k)
		}
	}
	if p.Mode != gltf.PrimitiveTriangles && 3*(len(idx)-2) > im.lim.MaxIndices {
		return nil, nil, nil, fmt.Errorf("%w: %d strip or fan indices make over %d", assets.ErrLimit, len(idx), im.lim.MaxIndices)
	}
	idx = triangleList(p.Mode, idx)
	if r := len(idx) % 3; r != 0 {
		im.warn(fmt.Sprintf("mesh %q primitive %d", mesh, j), "mesh %q primitive %d: %d indices is not whole triangles; the last %d dropped", mesh, j, len(idx), r)
		idx = idx[:len(idx)-r]
	}
	if len(idx) > im.lim.MaxIndices {
		return nil, nil, nil, fmt.Errorf("%w: %d indices (limit %d)", assets.ErrLimit, len(idx), im.lim.MaxIndices)
	}

	xf := [2]uvTransform{identityUV(), identityUV()}
	if p.Material != nil {
		xf = im.materialUV(*p.Material)
	}
	if a, ok := p.Attributes[gltf.TEXCOORD_0]; ok {
		uvs, err := im.read2(a, n, "TEXCOORD_0")
		if err != nil {
			return nil, nil, nil, err
		}
		for i, uv := range uvs {
			if xf[0] != identityUV() {
				uv = xf[0].apply(uv)
			}
			verts[i].uv = uv
		}
	}
	if a, ok := p.Attributes[gltf.TEXCOORD_1]; ok {
		uvs, err := im.read2(a, n, "TEXCOORD_1")
		if err != nil {
			return nil, nil, nil, err
		}
		for i, uv := range uvs {
			if xf[1] != identityUV() {
				uv = xf[1].apply(uv)
			}
			verts[i].uv1 = uv
		}
	}
	if a, ok := p.Attributes[gltf.COLOR_0]; ok {
		cs, err := im.color(a, n)
		if err != nil {
			return nil, nil, nil, err
		}
		for i, c := range cs {
			verts[i].color = c
		}
	}
	if err := im.weights(mesh, j, p, verts); err != nil {
		return nil, nil, nil, err
	}

	var source []uint32
	na, hasNormals := p.Attributes[gltf.NORMAL]
	if hasNormals {
		a, err := im.accessor(na, n)
		if err != nil {
			return nil, nil, nil, err
		}
		ns, err := im.vec3s(a, "NORMAL", modeler.ReadNormal)
		if err != nil {
			return nil, nil, nil, err
		}
		if len(ns) != n {
			return nil, nil, nil, corrupt("NORMAL: %d of %d vertices", len(ns), n)
		}
		for i, v := range ns {
			u, ok := v64(v).normalize()
			if !ok || !finite(v[:]...) {
				u = vec3{0, 1, 0}
			}
			verts[i].n = v32(u)
		}
	} else {
		// glTF: without normals, flat normals. Each corner gets its own
		// vertex.
		if im.vertices += len(idx) - n; im.vertices > im.lim.MaxVertices {
			return nil, nil, nil, fmt.Errorf("%w: flat shading gives the file over %d vertices", assets.ErrLimit, im.lim.MaxVertices)
		}
		source = slices.Clone(idx)
		verts, idx = flatten(verts, idx)
	}

	ta, hasTangents := p.Attributes[gltf.TANGENT]
	if hasTangents && hasNormals {
		a, err := im.accessor(ta, n)
		if err != nil {
			return nil, nil, nil, err
		}
		var ts [][4]float32
		if a.ComponentType == gltf.ComponentFloat {
			ts, err = modeler.ReadTangent(im.doc, a, nil)
		} else {
			ts, err = im.dequantize(a, 4, "TANGENT")
		}
		if err != nil || len(ts) != n {
			return nil, nil, nil, corrupt("TANGENT: %d of %d vertices: %v", len(ts), n, err)
		}
		for i, t := range ts {
			verts[i].t = t
			if t[3] < 0 {
				verts[i].t[3] = -1
			} else {
				verts[i].t[3] = 1
			}
		}
		orthonormalize(verts)
	} else {
		_, second := p.Attributes[gltf.TEXCOORD_1]
		generateTangents(verts, idx, second && p.Material != nil && normalUV(im.doc.Materials[*p.Material]) == 1)
	}
	return verts, idx, source, nil
}

func (im *gltfImport) read2(a, n int, what string) ([][2]float32, error) {
	acr, err := im.accessor(a, n)
	if err != nil {
		return nil, err
	}
	var v [][2]float32
	switch {
	case acr.ComponentType == gltf.ComponentFloat || acr.Normalized && (acr.ComponentType == gltf.ComponentUbyte || acr.ComponentType == gltf.ComponentUshort):
		v, err = modeler.ReadTextureCoord(im.doc, acr, nil)
	default: // KHR_mesh_quantization
		var q [][4]float32
		q, err = im.dequantize(acr, 2, what)
		v = make([][2]float32, len(q))
		for i, x := range q {
			v[i] = [2]float32{x[0], x[1]}
		}
	}
	if err != nil || len(v) != n {
		return nil, corrupt("%s: %d of %d vertices: %v", what, len(v), n, err)
	}
	for i, uv := range v {
		if !finite(uv[:]...) {
			return nil, corrupt("%s %d is not finite", what, i)
		}
	}
	return v, nil
}

// triangleList converts strip and fan indices to a list, as glTF 2.0
// §3.7.2.1 defines them.
func triangleList(mode gltf.PrimitiveMode, idx []uint32) []uint32 {
	if len(idx) < 3 || mode == gltf.PrimitiveTriangles {
		return idx
	}
	out := make([]uint32, 0, 3*(len(idx)-2))
	for i := range len(idx) - 2 {
		if mode == gltf.PrimitiveTriangleStrip {
			out = append(out, idx[i], idx[i+1+i%2], idx[i+2-i%2])
		} else {
			out = append(out, idx[i+1], idx[i+2], idx[0])
		}
	}
	return out
}

// flatten gives every triangle corner its own vertex with the triangle's
// face normal.
func flatten(verts []vertex, idx []uint32) ([]vertex, []uint32) {
	out := make([]vertex, len(idx))
	for t := 0; t+2 < len(idx); t += 3 {
		a, b, c := verts[idx[t]], verts[idx[t+1]], verts[idx[t+2]]
		n, ok := v64(b.p).sub(v64(a.p)).cross(v64(c.p).sub(v64(a.p))).normalize()
		if !ok {
			n = vec3{0, 1, 0}
		}
		for k, v := range [3]vertex{a, b, c} {
			v.n = v32(n)
			out[t+k] = v
		}
	}
	for i := range idx {
		idx[i] = uint32(i)
	}
	return out, idx
}

// normalUV is the UV set that a material's normal map is sampled with.
func normalUV(m *gltf.Material) int {
	t := m.NormalTexture
	if t == nil || t.Index == nil {
		return 0
	}
	if _, set, _ := textureTransform(t.Extensions); set >= 0 {
		return set
	}
	return t.TexCoord
}

// generateTangents derives per-vertex tangents from the first or the second
// UV set, whichever the normal map is sampled with. It accumulates each
// triangle's UV-space basis and orthonormalizes against the normal
// (Lengyel's method). glTF asks for MikkTSpace; this matches it on
// ordinary meshes and differs at UV seams and mirrored triangles sharing a
// vertex. A vertex with no usable UV gradient gets any perpendicular.
// V runs down the image and the green of a normal map points up, so the
// bitangent points against V.
func generateTangents(verts []vertex, idx []uint32, second bool) {
	uv := func(i uint32) [2]float32 {
		if second {
			return verts[i].uv1
		}
		return verts[i].uv
	}
	tan := make([]vec3, len(verts))
	bit := make([]vec3, len(verts))
	for t := 0; t+2 < len(idx); t += 3 {
		i0, i1, i2 := idx[t], idx[t+1], idx[t+2]
		p0, p1, p2 := v64(verts[i0].p), v64(verts[i1].p), v64(verts[i2].p)
		u0, u1, u2 := uv(i0), uv(i1), uv(i2)
		e1, e2 := p1.sub(p0), p2.sub(p0)
		du1, dv1 := float64(u1[0])-float64(u0[0]), float64(u1[1])-float64(u0[1])
		du2, dv2 := float64(u2[0])-float64(u0[0]), float64(u2[1])-float64(u0[1])
		det := mul(du1, dv2) - mul(du2, dv1)
		if math.Abs(det) < 1e-20 {
			continue
		}
		r := 1 / det
		sdir := e1.scale(dv2).sub(e2.scale(dv1)).scale(r)
		tdir := e2.scale(du1).sub(e1.scale(du2)).scale(r)
		for _, i := range [3]uint32{i0, i1, i2} {
			tan[i] = tan[i].add(sdir)
			bit[i] = bit[i].add(tdir)
		}
	}
	for i := range verts {
		n := v64(verts[i].n)
		t, ok := tan[i].sub(n.scale(n.dot(tan[i]))).normalize()
		if !ok {
			t = anyPerpendicular(n)
		}
		w := float32(1)
		if n.cross(t).dot(bit[i]) > 0 {
			w = -1
		}
		verts[i].t = [4]float32{float32(t[0]), float32(t[1]), float32(t[2]), w}
	}
}

// orthonormalize makes authored tangents unit length and perpendicular to
// the normal, replacing unusable ones.
func orthonormalize(verts []vertex) {
	for i := range verts {
		n := v64(verts[i].n)
		t := vec3{float64(verts[i].t[0]), float64(verts[i].t[1]), float64(verts[i].t[2])}
		u, ok := t.sub(n.scale(n.dot(t))).normalize()
		if !ok || !finite(verts[i].t[:3]...) {
			u = anyPerpendicular(n)
		}
		verts[i].t = [4]float32{float32(u[0]), float32(u[1]), float32(u[2]), verts[i].t[3]}
	}
}

// material converts a glTF material, recording the images it needs.
func (im *gltfImport) material(index int, m *gltf.Material) (*assets.Material, error) {
	out := assets.DefaultMaterial()
	out.Name = m.Name
	out.DoubleSided = m.DoubleSided
	switch m.AlphaMode {
	case gltf.AlphaMask:
		out.AlphaMode = assets.AlphaMask
	case gltf.AlphaBlend:
		out.AlphaMode = assets.AlphaBlend
	}
	out.AlphaCutoff = float32(m.AlphaCutoffOrDefault())
	_, unlit := m.Extensions["KHR_materials_unlit"]
	var mr *gltf.TextureInfo
	if pbr := m.PBRMetallicRoughness; pbr != nil {
		bc := pbr.BaseColorFactorOrDefault()
		out.BaseColor = [4]float32{float32(bc[0]), float32(bc[1]), float32(bc[2]), float32(bc[3])}
		out.Metallic = float32(pbr.MetallicFactorOrDefault())
		out.Roughness = float32(pbr.RoughnessFactorOrDefault())
		if err := im.bind(&out, assets.SlotBaseColor, pbr.BaseColorTexture, texSRGB); err != nil {
			return nil, err
		}
		mr = pbr.MetallicRoughnessTexture
	}
	if unlit {
		out.Features = append(out.DerivedFeatures(), assets.FeatureUnlit)
		slices.Sort(out.Features)
		return &out, out.Validate()
	}
	if err := im.bindLinear(index, &out, assets.SlotMetallicRoughness, mr); err != nil {
		return nil, err
	}
	if t := m.NormalTexture; t != nil && t.Index != nil {
		out.NormalScale = float32(t.ScaleOrDefault())
		if err := im.bind(&out, assets.SlotNormal, &gltf.TextureInfo{Index: *t.Index, TexCoord: t.TexCoord, Extensions: t.Extensions}, texNormal); err != nil {
			return nil, err
		}
	}
	var ao *gltf.TextureInfo
	if t := m.OcclusionTexture; t != nil && t.Index != nil {
		out.OcclusionStrength = float32(t.StrengthOrDefault())
		ao = &gltf.TextureInfo{Index: *t.Index, TexCoord: t.TexCoord, Extensions: t.Extensions}
	}
	if err := im.bindLinear(index, &out, assets.SlotOcclusion, ao); err != nil {
		return nil, err
	}
	strength := 1.0
	if raw, ok := m.Extensions["KHR_materials_emissive_strength"]; ok {
		var ext struct {
			EmissiveStrength *float64 `json:"emissiveStrength"`
		}
		if b, ok := raw.(json.RawMessage); ok && json.Unmarshal(b, &ext) == nil && ext.EmissiveStrength != nil {
			strength = *ext.EmissiveStrength
		} else {
			im.warn(fmt.Sprintf("material %q", m.Name), "material %q: unreadable KHR_materials_emissive_strength", m.Name)
		}
	}
	for k := range 3 {
		out.Emissive[k] = float32(mul(m.EmissiveFactor[k], strength))
	}
	if err := im.bind(&out, assets.SlotEmissive, m.EmissiveTexture, texSRGB); err != nil {
		return nil, err
	}
	if err := im.materialExtensions(m, &out); err != nil {
		return nil, err
	}
	out.Features = out.DerivedFeatures()
	return &out, out.Validate()
}

// bind binds texture info to a material slot.
func (im *gltfImport) bind(m *assets.Material, slot assets.TextureSlot, ti *gltf.TextureInfo, class texClass) error {
	ref, image, err := im.textureRef(m, slot, ti)
	if err != nil || image < 0 {
		return err
	}
	im.queueTexture(m, slot, ref, texKey{image: image, class: class})
	return nil
}

func (im *gltfImport) queueTexture(m *assets.Material, slot assets.TextureSlot, ref assets.TextureRef, k texKey) {
	if !im.texSeen[k] {
		im.texSeen[k] = true
		im.textures = append(im.textures, k)
	}
	ref.Texture = im.in.GUIDOf(assets.KindTexture, im.imageName(k))
	m.Textures[slot] = ref
}

func (im *gltfImport) textureRef(m *assets.Material, slot assets.TextureSlot, ti *gltf.TextureInfo) (assets.TextureRef, int, error) {
	if ti == nil {
		return assets.TextureRef{}, -1, nil
	}
	if ti.Index < 0 || ti.Index >= len(im.doc.Textures) {
		return assets.TextureRef{}, -1, corrupt("%s uses texture %d of %d", slot, ti.Index, len(im.doc.Textures))
	}
	for _, name := range slices.Sorted(maps.Keys(ti.Extensions)) {
		if name != "KHR_texture_transform" { // baked into the UVs: materialUV
			im.report(MaterialExtension, fmt.Sprintf("material %q %s", m.Name, slot), "Bake the transform into the texture or UV coordinates.", "material %q %s: extension %s ignored", m.Name, slot, name)
		}
	}
	tex := im.doc.Textures[ti.Index]
	if tex.Source == nil {
		im.warn(fmt.Sprintf("material %q %s", m.Name, slot), "material %q %s: texture %d has no image it can use; left unbound", m.Name, slot, ti.Index)
		return assets.TextureRef{}, -1, nil
	}
	set := ti.TexCoord
	if _, over, _ := textureTransform(ti.Extensions); over >= 0 {
		set = over
	}
	if set < 0 || set > 1 {
		im.warn(fmt.Sprintf("material %q %s", m.Name, slot), "material %q %s: uses TEXCOORD_%d; baked meshes carry TEXCOORD_0 and TEXCOORD_1 only, so it samples with TEXCOORD_0", m.Name, slot, set)
		set = 0
	}
	ref := assets.TextureRef{TexCoord: uint8(set)}
	if tex.Sampler != nil {
		ref.Sampler = gltfSampler(im.doc.Samplers[*tex.Sampler])
	}
	return ref, *tex.Source, nil
}

func (im *gltfImport) imageName(k texKey) string {
	return fmt.Sprintf("image/%s/%s", im.imageID[k.image], k.class)
}

func gltfSampler(s *gltf.Sampler) assets.Sampler {
	var out assets.Sampler
	if s.MagFilter == gltf.MagNearest {
		out.Mag = assets.FilterNearest
	}
	switch s.MinFilter {
	case gltf.MinNearest, gltf.MinNearestMipMapNearest:
		out.Min, out.Mip = assets.FilterNearest, assets.FilterNearest
	case gltf.MinNearestMipMapLinear:
		out.Min = assets.FilterNearest
	case gltf.MinLinearMipMapNearest:
		out.Mip = assets.FilterNearest
	}
	wrap := func(w gltf.WrappingMode) assets.Wrap {
		switch w {
		case gltf.WrapClampToEdge:
			return assets.WrapClamp
		case gltf.WrapMirroredRepeat:
			return assets.WrapMirror
		}
		return assets.WrapRepeat
	}
	out.WrapU, out.WrapV = wrap(s.WrapS), wrap(s.WrapT)
	return out
}

// texture bakes one image for one use.
func (im *gltfImport) texture(k texKey) error {
	img := im.doc.Images[k.image]
	rgba, w, h, err := im.decodeImage(k.image)
	if err != nil {
		return err
	}
	s := TextureSettings{Compression: im.s.Compression, MaxSize: im.s.MaxTextureSize, Target: im.in.Target}
	switch k.class {
	case texLinear:
		s.ColorSpace = "linear"
	case texNormal:
		s.NormalMap = true
		switch s.Compression {
		case "bc1", "bc7", "etc2", "astc4x4", "astc6x6", "astc8x8":
			s.Compression = "auto" // BC5 and EAC RG11 hold normals better
		}
	}
	t, warns, err := BakeTexture(cmp.Or(img.Name, im.imageName(k)), rgba, w, h, s, im.lim)
	for _, m := range warns {
		im.warn(fmt.Sprintf("image %d", k.image), "image %d: %s", k.image, m)
	}
	if err != nil {
		return fmt.Errorf("image %d: %w", k.image, err)
	}
	im.in.Emit(im.imageName(k), t)
	return nil
}

func (im *gltfImport) decodeImage(index int) ([]byte, int, int, error) {
	img := im.doc.Images[index]
	data, err := im.imageData(img)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("image %d: %w", index, err)
	}
	if im.basisImages[index] && !isBasis(data) {
		return nil, 0, 0, corrupt("image %d: %s requires Basis KTX2", index, basisExt)
	}
	rgba, w, h, err := decodeImage(im.ctx, &im.codec, data, im.lim)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("image %d (%s): %w", index, cmp.Or(img.Name, img.URI, img.MimeType), err)
	}
	return rgba, w, h, nil
}

// imageData returns an image's encoded bytes: from a buffer view, a data
// URI, or a file beside the source.
func (im *gltfImport) imageData(img *gltf.Image) ([]byte, error) {
	switch {
	case img.BufferView != nil:
		if err := im.checkView(*img.BufferView, 0, 1, 1); err != nil {
			return nil, err
		}
		return modeler.ReadBufferView(im.doc, im.doc.BufferViews[*img.BufferView])
	case strings.HasPrefix(img.URI, "data:"):
		_, b64, ok := strings.Cut(img.URI, ";base64,")
		if !ok {
			return nil, corrupt("data URI is not base64")
		}
		b, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, corrupt("data URI: %v", err)
		}
		return b, nil
	case img.URI != "":
		// The decoder unescapes the URIs of buffers itself.
		name, err := url.PathUnescape(img.URI)
		if err != nil {
			name = img.URI // a plain file name with a stray %
		}
		return gltfFS{im.in}.ReadFile(name)
	}
	return nil, corrupt("image has neither a buffer view nor a URI")
}

// model bakes the default scene (or every root node when the file has no
// scenes) as a node hierarchy, parents before children.
func (im *gltfImport) model(meshes []assets.GUID) (*assets.Model, error) {
	d := im.doc
	var roots []int
	name := im.in.Path
	switch {
	case len(d.Scenes) > 0:
		sc := 0
		if d.Scene != nil {
			sc = *d.Scene
		}
		if sc < 0 || sc >= len(d.Scenes) || d.Scenes[sc] == nil {
			return nil, corrupt("default scene %d of %d", sc, len(d.Scenes))
		}
		roots = d.Scenes[sc].Nodes
		name = cmp.Or(d.Scenes[sc].Name, name)
		if len(d.Scenes) > 1 {
			im.warn("scenes", "%d scenes; only scene %d baked", len(d.Scenes), sc)
		}
	default:
		child := make([]bool, len(d.Nodes))
		for _, n := range d.Nodes {
			for _, c := range n.Children {
				child[c] = true
			}
		}
		for i, c := range child {
			if !c {
				roots = append(roots, i)
			}
		}
	}
	m := &assets.Model{Name: name}
	var instanceNameBytes int64
	remap := make(map[int]uint32)
	seen := make([]bool, len(d.Nodes))
	var walk func(i int, parent int32) error
	walk = func(i int, parent int32) error {
		if i < 0 || i >= len(d.Nodes) {
			return corrupt("scene uses node %d of %d", i, len(d.Nodes))
		}
		if seen[i] {
			return corrupt("node %d is reached twice", i)
		}
		seen[i] = true
		if len(m.Nodes) >= im.lim.MaxNodes {
			return fmt.Errorf("%w: more than %d nodes", assets.ErrLimit, im.lim.MaxNodes)
		}
		n := d.Nodes[i]
		mn := assets.ModelNode{Name: n.Name, Parent: parent}
		if n.Camera != nil {
			camera := im.cameras[*n.Camera]
			instanceNameBytes += int64(len(camera.Name))
			if instanceNameBytes > im.lim.MaxFileBytes {
				return fmt.Errorf("%w: instantiated camera names", assets.ErrLimit)
			}
			mn.Camera = &camera
		}
		if light := im.nodeLights[i]; light != nil {
			// Each instance writes its name, even when many nodes refer
			// to the same source light.
			instanceNameBytes += int64(len(light.Name))
			if instanceNameBytes > im.lim.MaxFileBytes {
				return fmt.Errorf("%w: instantiated light names exceed %d bytes", assets.ErrLimit, im.lim.MaxFileBytes)
			}
			mn.Light = light
		}
		// The decoder gave a missing scale its default, and a scale of zero
		// hides the node.
		t, r, s := n.TranslationOrDefault(), n.RotationOrDefault(), n.Scale
		if mat := n.MatrixOrDefault(); mat != gltf.DefaultMatrix {
			var tv, sv vec3
			var exact bool
			tv, r, sv, exact = decompose(mat)
			t, s = tv, sv
			if !exact {
				im.warn(fmt.Sprintf("node %d", i), "node %d: matrix has shear or projection; baked as the nearest translation, rotation and scale", i)
			}
		}
		for k := range 3 {
			mn.Translation[k] = float32(mul(t[k], im.s.Scale))
			mn.Scale[k] = float32(s[k])
		}
		q, ok := vec3{r[0], r[1], r[2]}, true
		ql := math.Sqrt(q.dot(q) + mul(r[3], r[3]))
		if !(ql > 0) || math.IsInf(ql, 0) {
			ok = false
		}
		if ok {
			mn.Rotation = [4]float32{float32(r[0] / ql), float32(r[1] / ql), float32(r[2] / ql), float32(r[3] / ql)}
		} else {
			mn.Rotation = [4]float32{0, 0, 0, 1}
		}
		if !finite(mn.Translation[:]...) || !finite(mn.Scale[:]...) || !finite(mn.Rotation[:]...) {
			return corrupt("node %d has a non-finite transform", i)
		}
		if n.Mesh != nil {
			mn.Mesh = meshes[*n.Mesh]
			var err error
			if mn.Morphs, err = im.nodeMorphs(i, n); err != nil {
				return err
			}
		}
		self := int32(len(m.Nodes))
		remap[i] = uint32(self)
		m.Nodes = append(m.Nodes, mn)
		for _, c := range n.Children {
			if err := walk(c, self); err != nil {
				return err
			}
		}
		return nil
	}
	for _, r := range roots {
		if err := walk(r, -1); err != nil {
			return nil, err
		}
	}
	if err := im.motion(m, remap); err != nil {
		return nil, err
	}
	return m, m.Validate()
}

// bakeLevels gives a mesh of one submesh its LOD chain and every level's
// meshlets (decision 0018), and returns its indices reordered by meshlet.
func bakeLevels(out *assets.Mesh, verts []vertex, idx []uint32) []uint32 {
	pos := make([]float32, 0, 3*len(verts))
	for _, v := range verts {
		pos = append(pos, v.p[0], v.p[1], v.p[2])
	}
	meshlets := func(ix []uint32) ([]uint32, []gfx.Meshlet) {
		re, ml := meshopt.BuildMeshlets(pos, 3, ix, 64, 124)
		out := make([]gfx.Meshlet, len(ml))
		for i, c := range ml {
			out[i] = gfx.Meshlet{FirstIndex: c.FirstIndex, IndexCount: c.IndexCount, Center: c.Center, Radius: c.Radius,
				ConeAxis: c.ConeAxis, ConeCutoff: c.ConeCutoff, ConeApex: c.ConeApex}
		}
		return re, out
	}
	levels := meshopt.LODChain(pos, 3, idx, LODMinTriangles/8, gfx.MaxMeshLODs+1)
	idx, out.Meshlets = meshlets(levels[0].Indices)
	for _, l := range levels[1:] {
		li, ml := meshlets(l.Indices)
		out.LODs = append(out.LODs, assets.MeshLOD{Indices: indexBytes(out.IndexFormat, li), Error: l.Error, Meshlets: ml})
	}
	return idx
}

// indexBytes encodes indices in format f, little-endian.
func indexBytes(f assets.IndexFormat, idx []uint32) []byte {
	le := binary.LittleEndian
	b := make([]byte, 0, len(idx)*f.Size())
	for _, x := range idx {
		if f == assets.Index16 {
			b = le.AppendUint16(b, uint16(x))
		} else {
			b = le.AppendUint32(b, x)
		}
	}
	return b
}
