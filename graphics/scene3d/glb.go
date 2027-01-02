package scene3d

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	_ "golang.org/x/image/webp"
)

const maxFile = 64 << 20
const instances = "EXT_mesh_gpu_instancing"
const meshQuantization = "KHR_mesh_quantization"

const meshoptExt = "EXT_meshopt_compression"
const meshoptKHR = "KHR_meshopt_compression"
const avif = "EXT_texture_avif"
const basis = "KHR_texture_basisu"

func decodeLimits() assets.Limits {
	limits := assets.DefaultLimits()
	limits.MaxFileBytes, limits.MaxVertices, limits.MaxIndices = maxFile, 2_000_000, 6_000_000
	return limits
}

// LoadGLB reads a local path or HTTP(S) URL. In a browser, relative URLs
// resolve against the page. Only self-contained GLBs are accepted.
func (s *Scene) LoadGLB(path string) (*Object, error) {
	data, err := readFile(path)
	if err != nil {
		return nil, err
	}
	return s.LoadGLBBytes(data)
}

// LoadGLBBytes attaches the active scene only after all its meshes have
// decoded and its skins and clips have been validated.
func (s *Scene) LoadGLBBytes(data []byte) (*Object, error) {
	root, err := DecodeGLB(data)
	if err != nil {
		return nil, err
	}
	s.Add(root)
	return root, nil
}

type glbReader struct {
	gltf.Document
	quantized                          bool
	resources                          modelResources
	variants                           *MaterialVariants
	variantTables                      map[*gltf.Primitive]*variantMaterials
	ctx                                context.Context
	images                             map[int]*image.NRGBA
	mats                               map[int]*Material
	geometries                         map[*gltf.Primitive]*Geometry
	nodes                              map[int]*Object
	cameras                            []CameraLens
	lights                             map[int]*PunctualLight
	order                              []int
	deltas, samples, weightSlots       int
	vertices, indices, pixels, objects int
}

func lookup[T any](items []*T, i int) (*T, error) {
	if i < 0 || i >= len(items) || items[i] == nil {
		return nil, fmt.Errorf("scene3d: invalid %T index %d", new(T), i)
	}
	return items[i], nil
}

func chunk(b []byte, kind uint32) ([]byte, []byte, error) {
	if len(b) < 8 || binary.LittleEndian.Uint32(b[4:]) != kind {
		return nil, nil, errors.New("scene3d: missing GLB chunk")
	}
	n := int(binary.LittleEndian.Uint32(b))
	if n%4 != 0 || n > len(b)-8 {
		return nil, nil, errors.New("scene3d: invalid GLB chunk length")
	}
	return b[8 : 8+n], b[8+n:], nil
}

// DecodeGLB returns a detached model. Mesh instances share geometry and images.
func DecodeGLB(data []byte) (*Object, error) {
	return decodeGLB(context.Background(), data)
}

func decodeGLB(ctx context.Context, data []byte) (*Object, error) {
	return decodeBinary(ctx, data, nil)
}

func decodeBinary(ctx context.Context, data []byte, resolve ResourceResolver) (*Object, error) {
	if len(data) < 20 || len(data) > maxFile || string(data[:4]) != "glTF" || binary.LittleEndian.Uint32(data[4:]) != 2 || int(binary.LittleEndian.Uint32(data[8:])) != len(data) {
		return nil, errors.New("scene3d: expected a GLB 2.0 file up to 64 MiB")
	}
	header, body, err := chunk(data[12:], 0x4e4f534a)
	if err != nil {
		return nil, err
	}
	if len(header) > 8<<20 {
		return nil, errors.New("scene3d: GLB JSON too large")
	}
	bin, _, err := chunk(body, 0x004e4942)
	if err != nil {
		return nil, err
	}
	return decodeDocument(ctx, header, bin, resolve)
}

func decodeDocument(ctx context.Context, header, bin []byte, resolve ResourceResolver) (*Object, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	doc := &glbReader{images: map[int]*image.NRGBA{}, mats: map[int]*Material{}, geometries: map[*gltf.Primitive]*Geometry{}, nodes: map[int]*Object{}}
	doc.ctx = ctx
	if err := json.Unmarshal(header, &doc.Document); err != nil {
		return nil, fmt.Errorf("scene3d: glTF header: %w", err)
	}
	if doc.Asset.Version != "2.0" || len(doc.Buffers) == 0 {
		return nil, errors.New("scene3d: expected glTF 2.0 with buffers")
	}
	for _, ext := range doc.ExtensionsRequired {
		if physicalExtension(ext) {
			continue
		}
		switch ext {
		case meshQuantization:
			doc.quantized = true
		case variantsExtension, punctualExtension, instances, "EXT_texture_webp", transformExtension, meshoptExt, meshoptKHR, basis, avif, "KHR_draco_mesh_compression":
		default:
			return nil, fmt.Errorf("scene3d: unsupported required extension %s", ext)
		}
	}
	doc.resources = modelResources{resolve: resolve, remaining: maxFile - len(header) - len(bin)}
	if err := doc.loadBuffers(bin); err != nil {
		return nil, err
	}
	for _, a := range doc.Accessors {
		if a == nil || a.Count <= 0 || a.Count > 6_000_000 || a.ByteOffset < 0 {
			return nil, errors.New("scene3d: invalid or oversized accessor")
		}
		// The modeler validates each sparse index and its ordering while
		// decoding. Bound the entry count before allocating any storage.
		if s := a.Sparse; s != nil && (s.Count <= 0 || s.Count > a.Count || s.Indices.ByteOffset < 0 || s.Values.ByteOffset < 0) {
			return nil, errors.New("scene3d: invalid sparse accessor")
		}
	}
	if err := bake.ExpandGeometry(ctx, &doc.Document, decodeLimits(), assetDecoder()); err != nil {
		return nil, fmt.Errorf("scene3d: decompress: %w", err)
	}
	for _, v := range doc.BufferViews {
		if v == nil || v.Buffer < 0 || v.Buffer >= len(doc.Buffers) || v.ByteOffset < 0 || v.ByteLength <= 0 || v.ByteOffset > len(doc.Buffers[v.Buffer].Data)-v.ByteLength {
			return nil, errors.New("scene3d: invalid buffer view")
		}
	}
	var err error
	doc.cameras, doc.lights, err = bake.SceneAttachments(&doc.Document, decodeLimits())
	if err != nil {
		return nil, fmt.Errorf("scene3d: %w", err)
	}
	scene := 0
	if doc.Scene != nil {
		scene = *doc.Scene
	}
	sc, err := lookup(doc.Scenes, scene)
	if err != nil {
		return nil, err
	}
	root := Group(sc.Name)
	if err := root.readShaderInputs(sc.Extras); err != nil {
		return nil, err
	}
	if err := doc.readVariants(root); err != nil {
		return nil, err
	}
	for _, index := range sc.Nodes {
		if err := doc.node(root, index, 0); err != nil {
			return nil, err
		}
	}
	if len(doc.geometries) == 0 {
		return nil, errors.New("scene3d: scene contains no triangle mesh")
	}
	if err := doc.bindSkins(); err != nil {
		return nil, fmt.Errorf("scene3d: skin: %w", err)
	}
	root.Mixer, err = doc.mixer()
	if err != nil {
		return nil, fmt.Errorf("scene3d: animation: %w", err)
	}
	return root, nil
}

func vec(v [3]float64) Vec3 { return Vec3{float32(v[0]), float32(v[1]), float32(v[2])} }
func finite(f float32) bool { return f >= -math.MaxFloat32 && f <= math.MaxFloat32 }

func (d *glbReader) node(parent *Object, index, depth int) error {
	if err := d.ctx.Err(); err != nil {
		return err
	}
	if depth > 128 || d.nodes[index] != nil {
		return errors.New("scene3d: repeated or excessively nested node")
	}
	n, err := lookup(d.Nodes, index)
	if err != nil {
		return err
	}
	o := Group(n.Name)
	if n.Camera != nil {
		o.Lens = &d.cameras[*n.Camera]
	}
	o.Punctual = d.lights[index]
	d.nodes[index] = o
	d.order = append(d.order, index)
	parent.Add(o)
	for i, v := range n.MatrixOrDefault() {
		o.matrix[i] = float32(v)
	}
	o.Position, o.Scale = vec(n.Translation), vec(n.Scale)
	q := n.RotationOrDefault()
	o.Rotation = mgl32.Quat{V: Vec3{float32(q[0]), float32(q[1]), float32(q[2])}, W: float32(q[3])}.Normalize()
	for _, v := range o.local() {
		if !finite(v) {
			return errors.New("scene3d: invalid transform")
		}
	}
	if n.Mesh != nil {
		mesh, err := lookup(d.Meshes, *n.Mesh)
		if err != nil {
			return err
		}
		parents := []*Object{o}
		if ext := n.Extensions[instances]; ext != nil {
			parents, err = d.instanceNodes(o, ext)
			if err != nil {
				return err
			}
		}
		if len(mesh.Primitives) == 0 || len(mesh.Primitives) > (100000-d.objects)/len(parents) {
			return errors.New("scene3d: invalid or oversized primitive list")
		}
		d.objects += len(mesh.Primitives) * len(parents)
		for j, prim := range mesh.Primitives {
			if prim == nil || prim.Mode > gltf.PrimitiveTriangleFan {
				return errors.New("scene3d: invalid primitive mode")
			}
			if j == 0 {
				d.weightSlots += len(prim.Targets)
				if d.weightSlots > 2000000 {
					return errors.New("scene3d: excessive instance morph weights")
				}
				o.Weights, err = morphDefaults(n, mesh, len(prim.Targets))
				if err != nil {
					return err
				}
			} else if len(o.Weights) != len(prim.Targets) {
				return errors.New("scene3d: inconsistent morph count")
			}
			mat, err := d.material(prim.Material)
			if err != nil {
				return err
			}
			table, err := d.variantTable(prim, mat)
			if err != nil {
				return err
			}
			g := d.geometries[prim]
			if g == nil {
				g, err = d.geometry(prim, mat)
				if err != nil {
					return fmt.Errorf("scene3d: mesh %q: %w", mesh.Name, err)
				}
				d.geometries[prim] = g
			}
			if g.program != nil && !g.program.direct && (n.Skin != nil || len(mesh.Primitives) != 1 || n.Extensions[instances] != nil) {
				return errors.New("scene3d: a vertex graph needs a single unskinned primitive")
			}
			for _, p := range parents {
				part := Mesh(g, mat)
				if table != nil {
					d.variants.parts[part] = table
				}
				part.Weights = o.Weights
				part.Name = mesh.Name
				if part.Name == "" {
					part.Name = n.Name
				}
				p.Add(part)
			}
		}
	}
	for _, child := range n.Children {
		if err := d.node(o, child, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (d *glbReader) geometry(p *gltf.Primitive, mat *Material) (*Geometry, error) {
	index, ok := p.Attributes["POSITION"]
	if !ok {
		return nil, errors.New("missing POSITION")
	}
	a, err := lookup(d.Accessors, index)
	if err != nil {
		return nil, err
	}
	d.vertices += a.Count
	if d.vertices > 2_000_000 {
		return nil, errors.New("too many vertices")
	}
	pos, err := d.vertexAttribute(a, "POSITION", false)
	if err != nil {
		return nil, err
	}
	var norm [][3]float32
	if i, ok := p.Attributes["NORMAL"]; ok {
		b, err := lookup(d.Accessors, i)
		if err != nil || b.Count != len(pos) {
			return nil, errors.New("invalid NORMAL")
		}
		norm, err = d.vertexAttribute(b, "NORMAL", false)
		if err != nil {
			return nil, err
		}
	}
	sets, colors, err := d.attributes(p, mat, len(pos))
	if err != nil {
		return nil, err
	}
	var idx []uint32
	var indexAccessor *gltf.Accessor
	count := len(pos)
	if p.Indices != nil {
		indexAccessor, err = lookup(d.Accessors, *p.Indices)
		if err != nil {
			return nil, err
		}
		count = indexAccessor.Count
	}
	if count < 1 || count > 6_000_000 {
		return nil, errors.New("invalid primitive index count")
	}
	mode := Primitive(p.Mode)
	switch p.Mode {
	case gltf.PrimitiveTriangleStrip, gltf.PrimitiveTriangleFan:
		if count < 3 {
			return nil, errors.New("incomplete triangle primitive")
		}
		count = 3 * (count - 2)
		mode = TriangleList
	case gltf.PrimitivePoints, gltf.PrimitiveLineLoop:
		count *= 6
	case gltf.PrimitiveLineStrip:
		count = 6 * (count - 1)
	case gltf.PrimitiveLines:
		count *= 3
	}
	if count > 6_000_000-d.indices {
		return nil, errors.New("too many expanded indices")
	}
	d.indices += count
	if indexAccessor != nil {
		idx, err = modeler.ReadIndices(&d.Document, indexAccessor, nil)
		if err != nil {
			return nil, err
		}
	} else {
		idx = make([]uint32, len(pos))
		for i := range idx {
			idx[i] = uint32(i)
		}
	}
	if mode == TriangleList {
		idx, err = bake.TriangleIndices(p.Mode, idx)
		if err != nil {
			return nil, err
		}
	}
	positions := make([]Vec3, len(pos))
	normals := make([]Vec3, len(norm))
	for i, v := range pos {
		positions[i] = v
	}
	for i, v := range norm {
		normals[i] = v
	}
	// Generate the tangent basis in the normal map's coordinate system.
	// The vertex attributes themselves stay unchanged for other maps.
	var tangentUV []Vec2
	var mapping *tangentMapping
	for _, slot := range []int{MapNormal, MapCoatNormal, MapAnisotropy} {
		if mode != TriangleList || *mat.mapSlots()[slot] == nil {
			continue
		}
		mapping = &tangentMapping{set: mat.UVSet(slot), transform: mat.Transforms[slot]}
		tangentUV, err = mapping.transform.tangentUVs(sets[mapping.set])
		if err != nil {
			return nil, err
		}
		break
	}
	var g *Geometry
	if mode == TriangleList {
		g, err = triangles(positions, normals, sets[0], tangentUV, idx)
	} else {
		g, err = primitiveGeometry(mode, positions, normals, sets[0], idx)
	}
	if err != nil {
		return nil, err
	}
	if i, ok := p.Attributes["TANGENT"]; ok {
		if err := d.readTangents(g, i, len(pos)); err != nil {
			return nil, err
		}
	}
	if !g.authoredTangents {
		g.morphBasis = mapping
	}
	g.uv1, g.colors = sets[1], colors
	if err := d.deformAttributes(g, p, len(pos)); err != nil {
		return nil, err
	}
	extras, _ := p.Extras.(map[string]any)
	meta, _ := extras["trogon"].(map[string]any)
	if raw := meta["vertexGraph"]; raw != nil {
		var graph VertexGraph
		if err := unpack(raw, &graph); err != nil {
			return nil, err
		}
		g.program, err = compileVertexGraph(graph)
		if err != nil {
			return nil, err
		}
		if g.program.direct {
			return g, nil
		}
		if len(graph.Targets) != len(g.morphs) || len(g.influences) != 0 || len(g.attributes) != 0 {
			return nil, errors.New("vertex graph does not match its targets")
		}
		for _, target := range g.morphs {
			if len(target.Position) != len(pos) {
				return nil, errors.New("missing vertex graph positions")
			}
		}

	}
	return g, nil
}

func unpack(ext any, out any) error {
	data, err := json.Marshal(ext)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func (d *glbReader) instanceNodes(parent *Object, ext any) ([]*Object, error) {
	var info struct{ Attributes map[string]int }
	if err := unpack(ext, &info); err != nil {
		return nil, err
	}
	var nodes []*Object
	for key, index := range info.Attributes {
		if key != "TRANSLATION" && key != "ROTATION" && key != "SCALE" {
			continue
		}
		a, err := lookup(d.Accessors, index)
		if err != nil {
			return nil, err
		}
		if a.Count > 100000-d.objects || nodes != nil && a.Count != len(nodes) || a.ComponentType != gltf.ComponentFloat {
			return nil, errors.New("scene3d: invalid instancing accessor, expected matching float arrays")
		}
		if nodes == nil {
			nodes = make([]*Object, a.Count)
			for i := range nodes {
				nodes[i] = Group(parent.Name)
				parent.Add(nodes[i])
			}
		}
		raw, err := modeler.ReadAccessor(&d.Document, a, nil)
		if err != nil {
			return nil, err
		}
		if key == "ROTATION" {
			values, ok := raw.([][4]float32)
			if !ok {
				return nil, errors.New("scene3d: expected quaternion")
			}
			for i, v := range values {
				nodes[i].Rotation = mgl32.Quat{V: Vec3{v[0], v[1], v[2]}, W: v[3]}.Normalize()
			}
		} else {
			values, ok := raw.([][3]float32)
			if !ok {
				return nil, errors.New("scene3d: expected VEC3")
			}
			for i, v := range values {
				if key == "SCALE" {
					nodes[i].Scale = v
				} else {
					nodes[i].Position = v
				}
			}
		}
	}
	if len(nodes) == 0 {
		return nil, errors.New("scene3d: no instance transforms")
	}
	for _, node := range nodes {
		for _, v := range node.local() {
			if !finite(v) {
				return nil, errors.New("scene3d: invalid instance transform")
			}
		}
	}
	return nodes, nil
}

func (d *glbReader) material(index *int) (*Material, error) {
	if index == nil {
		return white, nil
	}
	if m := d.mats[*index]; m != nil {
		return m, nil
	}
	src, err := lookup(d.Materials, *index)
	if err != nil {
		return nil, err
	}
	p := src.PBRMetallicRoughness
	if p == nil {
		p = &gltf.PBRMetallicRoughness{}
	}
	m := &Material{Metallic: float32(p.MetallicFactorOrDefault()), Roughness: float32(p.RoughnessFactorOrDefault()), Emissive: vec(src.EmissiveFactor),
		DoubleSided: src.DoubleSided, Blend: src.AlphaMode == gltf.AlphaBlend}
	for i, v := range p.BaseColorFactorOrDefault() {
		m.Base[i] = float32(v)
	}
	if src.AlphaMode == gltf.AlphaMask {
		m.AlphaCutoff = float32(src.AlphaCutoffOrDefault())
	}
	if err := d.readMaps(m, src, p); err != nil {
		return nil, err
	}
	if err := d.readMaterialExtras(m, src.Extras); err != nil {
		return nil, err
	}
	if err := m.readSurface(src.Extensions); err != nil {
		return nil, err
	}
	d.mats[*index] = m
	return m, nil
}

func (d *glbReader) texture(index int) (*image.NRGBA, error) {
	tex, err := lookup(d.Textures, index)
	if err != nil {
		return nil, err
	}
	source := tex.Source
	var codec string
	for _, ext := range []string{basis, avif, "EXT_texture_webp"} {
		if value, ok := tex.Extensions[ext]; ok {
			var info struct{ Source *int }
			if err := unpack(value, &info); err != nil || info.Source == nil {
				return nil, fmt.Errorf("scene3d: invalid %s source", ext)
			}
			if _, err := lookup(d.Images, *info.Source); err != nil {
				return nil, err
			}
			if source != nil && ext != "EXT_texture_webp" && !slices.Contains(d.ExtensionsRequired, ext) && !hasDecoder() {
				continue
			}
			source, codec = info.Source, ext
			break
		}
	}
	if source == nil {
		return nil, errors.New("scene3d: missing texture source")
	}
	if im := d.images[*source]; im != nil {
		return im, nil
	}
	src, err := lookup(d.Images, *source)
	if err != nil {
		return nil, err
	}
	var data []byte
	switch {
	case src.BufferView != nil && src.URI == "":
		v, e := lookup(d.BufferViews, *src.BufferView)
		if e != nil {
			return nil, e
		}
		data, err = modeler.ReadBufferView(&d.Document, v)
	case src.BufferView == nil && src.URI != "":
		data, err = d.resources.read(d.ctx, src.URI, true)
	default:
		return nil, errors.New("scene3d: image requires one buffer view or URI")
	}
	if err != nil {
		return nil, err
	}
	if codec == "" {
		switch src.MimeType {
		case "image/ktx2":
			codec = basis
		case "image/avif":
			codec = avif
		}
	}
	out, err := decodeImageBudget(d.ctx, data, codec, 16_777_216-d.pixels)
	if err != nil {
		return nil, err
	}
	d.pixels += out.Rect.Dx() * out.Rect.Dy()
	d.images[*source] = out
	return out, nil
}
