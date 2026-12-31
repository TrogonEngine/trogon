package scene3d

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

func TestGraphAndCamera(t *testing.T) {
	scene := New().Scene()
	group := Group("parent")
	scene.Add(group)
	back := Mesh(Box(2, 2, 2), nil)
	front := Mesh(Box(1, 1, 1), nil)
	group.Add(back)
	group.Add(front)
	if group.Add(scene.Object) || group.Add(group) || group.Add(nil) {
		t.Fatal("cycle accepted")
	}
	group.Position = Vec3{2, 0, 1}
	front.Position[2] = 2
	lo, hi, ok := group.Bounds()
	if !ok || lo != (Vec3{1, -1, 0}) || hi != (Vec3{3, 1, 3.5}) {
		t.Fatalf("bounds: %v %v", lo, hi)
	}
	c := &scene.Camera
	c.Position = Vec3{2, 0, 8}
	c.Target = group.Position
	if hit, d := scene.Pick(0, 0, 1); hit != front || d != 4.5 {
		t.Fatalf("pick: %p %f", hit, d)
	}
	front.Hidden = true
	if hit, _ := scene.Pick(0, 0, 1); hit != back {
		t.Fatal("hidden mesh was picked")
	}
	front.Remove()
	if len(group.children) != 1 || front.parent != nil {
		t.Fatal("remove")
	}
	c.Fit(group, .5)
	r := c.Target.Sub(c.Position).Len()
	c.Orbit(1, 5)
	c.Pan(.25, -.25)
	c.Zoom(.5)
	if math.Abs(float64(c.Target.Sub(c.Position).Len()-r*.5)) > .0001 {
		t.Fatal("orbit radius changed")
	}
	for _, v := range c.view() {
		if !finite(v) {
			t.Fatal("invalid vertical camera")
		}
	}
}

func TestGeometry(t *testing.T) {
	path := CatmullRom([]Vec3{{0, 0, 0}, {0, 1, 0}, {1, 2, 0}}, 8)
	if len(path) != 17 || path[8] != (Vec3{0, 1, 0}) {
		t.Fatal("spline endpoints")
	}
	tube, err := Tube(path, .1, 8)
	if err != nil {
		t.Fatal(err)
	}
	prism, err := Extrude([]Vec2{{0, 0}, {0, 1}, {1, 1}, {1, 0}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Extrude([]Vec2{{0, 0}, {1, 0}, {.4, .4}, {1, 1}, {0, 1}}, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := Extrude([]Vec2{{0, 0}, {1, 1}, {0, 1}, {1, 0}}, 1); err == nil {
		t.Fatal("self-intersecting extrusion")
	}
	if _, err := Triangles([]Vec3{{}}, nil, nil, []uint32{0, 1, 2}); err == nil {
		t.Fatal("invalid index")
	}
	for name, g := range map[string]*Geometry{"box": Box(1, 1, 1), "cylinder": Cylinder(1, 2, 32), "cone": Cone(.5, 1, 16), "torus": Torus(2, .4, 32, 16), "sphere": Sphere(.5, 24), "prism": prism, "tube": tube} {
		t.Run(name, func(t *testing.T) {
			for _, v := range g.vertices {
				if !finite(v) {
					t.Fatal("non-finite vertex")
				}
			}
			for i := 0; i < len(g.indices); i += 3 {
				a, b, c := g.point(g.indices[i]), g.point(g.indices[i+1]), g.point(g.indices[i+2])
				n := g.vertices[int(g.indices[i])*stride+3:]
				if b.Sub(a).Cross(c.Sub(a)).Dot(Vec3{n[0], n[1], n[2]}) <= 0 {
					t.Fatalf("inverted triangle %d", i/3)
				}
			}
		})
	}
}

func TestExportAndReload(t *testing.T) {
	s := New().Scene()
	m := Paint(0xa26da3)
	m.BaseMap = image.NewNRGBA(image.Rect(0, 0, 3, 2))
	pixel := color.NRGBA{10, 193, 77, 140}
	m.BaseMap.SetNRGBA(2, 1, pixel)
	m.Metallic = .45
	m.Blend = true
	g := Box(1, 1, 1)
	for i := range 2 {
		o := Mesh(g, m)
		o.Name = "box"
		o.Position[0] = float32(i)
		s.Add(o)
	}
	var buf bytes.Buffer
	if err := s.WriteGLB(&buf); err != nil {
		t.Fatal(err)
	}
	copyScene := New().Scene()
	model, err := copyScene.LoadGLBBytes(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var parts []*Object
	model.Visit(func(o *Object) {
		if o.Geometry != nil {
			parts = append(parts, o)
		}
	})
	if len(parts) != 2 || parts[0].Geometry != parts[1].Geometry || parts[0].Material != parts[1].Material {
		t.Fatal("lost sharing")
	}
	mat := parts[0].Material
	if mat.Hex() != m.Hex() || mat.Metallic != m.Metallic || mat.BaseMap.NRGBAAt(2, 1) != pixel || !mat.Blend {
		t.Fatal("material changed")
	}
	if _, hi, _ := model.Bounds(); hi[0] != 1.5 {
		t.Fatal("lost transform")
	}
	for n := range buf.Len() {
		if _, err := copyScene.LoadGLBBytes(buf.Bytes()[:n]); err == nil {
			t.Fatal("accepted truncated input")
		}
	}
	if len(copyScene.children) != 1 {
		t.Fatal("attached invalid model")
	}
	buf.Reset()
	if err := model.WriteOBJ(&buf); err != nil || strings.Count(buf.String(), "f -3 -2 -1") != 24 {
		t.Fatal("OBJ export", err)
	}
	buf.Reset()
	if err := model.WriteSTL(&buf); err != nil || buf.Len() != 84+50*24 || binary.LittleEndian.Uint32(buf.Bytes()[80:]) != 24 {
		t.Fatal("STL export", err)
	}
}

func sample(t *testing.T, edit func(*gltf.Document)) []byte {
	t.Helper()
	doc := gltf.NewDocument()
	doc.Scenes[0].Nodes = []int{0}
	doc.Nodes = []*gltf.Node{{Mesh: gltf.Index(0)}}
	positions := modeler.WritePosition(doc, [][3]float32{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}})
	doc.Meshes = []*gltf.Mesh{{Primitives: []*gltf.Primitive{{Attributes: gltf.PrimitiveAttributes{"POSITION": positions}}}}}
	edit(doc)
	var buf bytes.Buffer
	if err := gltf.NewEncoder(&buf).Encode(doc); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInstances(t *testing.T) {
	b := sample(t, func(d *gltf.Document) {
		d.ExtensionsUsed = []string{instances}
		d.ExtensionsRequired = []string{instances}
		modeler.WritePosition(d, [][3]float32{{0, 0, 0}, {2, 0, 0}, {4, 0, 0}})
		d.Nodes[0].Extensions = gltf.Extensions{instances: json.RawMessage(`{"attributes":{"TRANSLATION":1}}`)}
	})
	o, err := DecodeGLB(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, hi, _ := o.Bounds(); hi[0] != 5 {
		t.Fatal(hi)
	}
	for _, edit := range []func(*gltf.Document){
		func(d *gltf.Document) { d.Nodes[0].Children = []int{0} },
		func(d *gltf.Document) { d.Accessors[0].Count = 1000000000 },
		func(d *gltf.Document) { d.ExtensionsRequired = []string{"unknown"} },
		func(d *gltf.Document) { d.Nodes[0].Mesh = gltf.Index(7) },
	} {
		if _, err := DecodeGLB(sample(t, edit)); err == nil {
			t.Fatal("accepted invalid GLB")
		}
	}
}

func TestTextureTransformAndVertexColor(t *testing.T) {
	data := sample(t, func(d *gltf.Document) {
		prim := d.Meshes[0].Primitives[0]
		prim.Attributes["TEXCOORD_0"] = modeler.WriteTextureCoord(d, [][2]float32{{0, 0}, {1, 0}, {0, 1}})
		prim.Attributes["TEXCOORD_1"] = modeler.WriteTextureCoord(d, [][2]float32{{0, 0}, {.5, 0}, {0, 1}})
		prim.Attributes["COLOR_0"] = modeler.WriteColor(d, [][4]uint8{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}})
		prim.Material = gltf.Index(0)
		m := Paint(0xeeeeee)
		m.BaseMap = image.NewNRGBA(image.Rect(0, 0, 2, 2))
		m.MetalRoughMap = m.BaseMap
		if err := exportMaterial(d, m, &textureWriter{}, true); err != nil {
			t.Fatal(err)
		}
		d.ExtensionsUsed = []string{transformExtension}
		d.ExtensionsRequired = d.ExtensionsUsed
		d.Materials[0].PBRMetallicRoughness.MetallicRoughnessTexture.Extensions = gltf.Extensions{
			transformExtension: json.RawMessage(`{"texCoord":1,"offset":[0.125,0.25],"scale":[2,1]}`),
		}
	})
	for round := range 2 {
		root, err := DecodeGLB(data)
		if err != nil {
			t.Fatal(err)
		}
		var mesh *Object
		root.Visit(func(o *Object) {
			if o.Geometry != nil {
				mesh = o
			}
		})
		g := mesh.Geometry
		tr := mesh.Material.Transforms[MapMetalRough]
		if mesh.Material.secondary != 2 || tr == nil || g.uv1[1] != (Vec2{.5, 0}) || transformUV(tr.rows(), g.uv1[1]) != (Vec2{1.125, .25}) || g.colors[1] != ([4]float32{0, 1, 0, 1}) {
			t.Fatalf("mapping changed on round %d", round)
		}
		v, n := g.interleaved()
		if n != 18 || v[n+12] != .5 || v[n+15] != 1 {
			t.Fatal("expanded vertex layout")
		}
		var buf bytes.Buffer
		if err := root.WriteGLB(&buf); err != nil {
			t.Fatal(err)
		}
		data = buf.Bytes()
	}
}
