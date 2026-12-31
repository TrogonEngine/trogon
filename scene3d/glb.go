package scene3d

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	_ "golang.org/x/image/webp"
)

const maxFile = 64 << 20
const instances = "EXT_mesh_gpu_instancing"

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
// decoded. Animation, skins and morphs belong in the full asset pipeline.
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
	images                             map[int]*image.NRGBA
	mats                               map[int]*Material
	geometries                         map[*gltf.Primitive]*Geometry
	seen                               map[int]bool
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
	doc := &glbReader{images: map[int]*image.NRGBA{}, mats: map[int]*Material{}, geometries: map[*gltf.Primitive]*Geometry{}, seen: map[int]bool{}}
	if err = json.Unmarshal(header, &doc.Document); err != nil {
		return nil, fmt.Errorf("scene3d: GLB header: %w", err)
	}
	if doc.Asset.Version != "2.0" || len(doc.Buffers) != 1 || doc.Buffers[0] == nil || doc.Buffers[0].URI != "" {
		return nil, errors.New("scene3d: expected one embedded glTF 2.0 buffer")
	}
	for _, ext := range doc.ExtensionsRequired {
		switch ext {
		case instances, "EXT_texture_webp", transformExtension:
		default:
			return nil, fmt.Errorf("scene3d: unsupported required extension %s", ext)
		}
	}
	if len(doc.Animations) > 0 {
		return nil, errors.New("scene3d: use assets/bake for animated models")
	}
	bin, _, err := chunk(body, 0x004e4942)
	if err != nil {
		return nil, err
	}
	b := doc.Buffers[0]
	if b.ByteLength < 1 || b.ByteLength > len(bin) || len(bin)-b.ByteLength > 3 {
		return nil, errors.New("scene3d: inconsistent GLB buffer length")
	}
	b.Data = bin[:b.ByteLength]
	for _, v := range doc.BufferViews {
		if v == nil || v.Buffer != 0 || v.ByteOffset < 0 || v.ByteLength <= 0 || v.ByteLength > b.ByteLength || v.ByteOffset > b.ByteLength-v.ByteLength {
			return nil, errors.New("scene3d: invalid buffer view")
		}
	}
	for _, a := range doc.Accessors {
		if a == nil || a.Count <= 0 || a.Count > 6_000_000 || a.ByteOffset < 0 || a.Sparse != nil {
			return nil, errors.New("scene3d: invalid, sparse or oversized accessor")
		}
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
	for _, index := range sc.Nodes {
		if err := doc.node(root, index, 0); err != nil {
			return nil, err
		}
	}
	if len(doc.geometries) == 0 {
		return nil, errors.New("scene3d: scene contains no triangle mesh")
	}
	return root, nil
}

func vec(v [3]float64) Vec3 { return Vec3{float32(v[0]), float32(v[1]), float32(v[2])} }
func finite(f float32) bool { return f >= -math.MaxFloat32 && f <= math.MaxFloat32 }

func (d *glbReader) node(parent *Object, index, depth int) error {
	if depth > 128 || d.seen[index] {
		return errors.New("scene3d: repeated or excessively nested node")
	}
	d.seen[index] = true
	n, err := lookup(d.Nodes, index)
	if err != nil {
		return err
	}
	if n.Skin != nil {
		return errors.New("scene3d: use assets/bake for skinned meshes")
	}
	o := Group(n.Name)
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
		for _, prim := range mesh.Primitives {
			if prim == nil || prim.Mode != gltf.PrimitiveTriangles || len(prim.Targets) != 0 {
				return errors.New("scene3d: expected rigid triangles")
			}
			mat, err := d.material(prim.Material)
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
			for _, p := range parents {
				part := Mesh(g, mat)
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
	pos, err := modeler.ReadPosition(&d.Document, a, nil)
	if err != nil {
		return nil, err
	}
	var norm [][3]float32
	if i, ok := p.Attributes["NORMAL"]; ok {
		b, err := lookup(d.Accessors, i)
		if err != nil || b.Count != len(pos) {
			return nil, errors.New("invalid NORMAL")
		}
		norm, err = modeler.ReadNormal(&d.Document, b, nil)
		if err != nil {
			return nil, err
		}
	}
	sets, colors, err := d.attributes(p, mat, len(pos))
	if err != nil {
		return nil, err
	}
	var idx []uint32
	if p.Indices != nil {
		b, err := lookup(d.Accessors, *p.Indices)
		if err != nil {
			return nil, err
		}
		d.indices += b.Count
		if d.indices > 6_000_000 {
			return nil, errors.New("too many indices")
		}
		idx, err = modeler.ReadIndices(&d.Document, b, nil)
		if err != nil {
			return nil, err
		}
	} else {
		idx = make([]uint32, len(pos))
		for i := range idx {
			idx[i] = uint32(i)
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
	g, err := Triangles(positions, normals, sets[0], idx)
	if err != nil {
		return nil, err
	}
	g.uv1, g.colors = sets[1], colors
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
	var normal *gltf.TextureInfo
	if n := src.NormalTexture; n != nil {
		if n.Index == nil {
			return nil, errors.New("scene3d: missing normal texture index")
		}
		normal = &gltf.TextureInfo{Index: *n.Index, TexCoord: n.TexCoord, Extensions: n.Extensions}
	}
	dst := [4]**image.NRGBA{&m.BaseMap, &m.MetalRoughMap, &m.NormalMap, &m.EmissiveMap}
	infos := [4]*gltf.TextureInfo{p.BaseColorTexture, p.MetallicRoughnessTexture, normal, src.EmissiveTexture}
	for _, i := range []int{2, 0, 1, 3} {
		info := infos[i]
		if info == nil {
			continue
		}
		if err := m.bindMapping(i, info); err != nil {
			return nil, err
		}
		*dst[i], err = d.texture(info.Index)
		if err != nil {
			return nil, err
		}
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
	if ext := tex.Extensions["EXT_texture_webp"]; ext != nil {
		var webp struct{ Source *int }
		if err := unpack(ext, &webp); err != nil {
			return nil, err
		}
		source = webp.Source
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
	if src.BufferView == nil {
		return nil, errors.New("scene3d: expected embedded image buffer view")
	}
	v, err := lookup(d.BufferViews, *src.BufferView)
	if err != nil {
		return nil, err
	}
	data, err := modeler.ReadBufferView(&d.Document, v)
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 16_777_216-d.pixels {
		return nil, errors.New("scene3d: texture budget exceeded")
	}
	d.pixels += cfg.Width * cfg.Height
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	out := image.NewNRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
	draw.Draw(out, out.Bounds(), im, im.Bounds().Min, draw.Src)
	d.images[*source] = out
	return out, nil
}
