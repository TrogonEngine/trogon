package scene3d

import (
	"bytes"
	"context"
	"image"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

func morphAttributesSample(t *testing.T, edit func(*gltf.Document, *gltf.Primitive)) []byte {
	return sample(t, func(d *gltf.Document) {
		p := d.Meshes[0].Primitives[0]
		uv := modeler.WriteTextureCoord(d, [][2]float32{{0, 0}, {1, 0}, {0, 1}})
		p.Attributes["TEXCOORD_0"], p.Attributes["TEXCOORD_1"] = uv, uv
		p.Attributes["COLOR_0"] = modeler.WriteColor(d, [][4]float32{{.5, .25, .5, .75}, {1, 1, 1, 1}, {1, 1, 1, 1}})
		p.Material = gltf.Index(0)
		m := Paint(0xffffff)
		m.NormalMap = image.NewNRGBA(image.Rect(0, 0, 1, 1))
		if err := m.SetUVSet(MapNormal, 1); err != nil {
			t.Fatal(err)
		}
		if err := exportMaterial(d, m, &textureWriter{}, true); err != nil {
			t.Fatal(err)
		}
		write := func(data any, normalized bool) int {
			i := modeler.WriteAccessor(d, gltf.TargetArrayBuffer, data)
			d.Accessors[i].Normalized = normalized
			return i
		}
		p.Targets = []gltf.PrimitiveAttributes{{
			"COLOR_0":    write([][3]float32{{.75, -.5, .25}, {}, {}}, false),
			"TEXCOORD_0": write([][2]int16{{-32768, 32767}, {}, {}}, true),
			"TEXCOORD_1": write([][2]float32{{}, {-1, 1}, {1, -1}}, false),
		}, {
			"COLOR_0":    write([][4]int8{{-127, 127, 127, 127}, {}, {-128, 0, 0, -127}}, true),
			"TEXCOORD_0": write([][2]uint16{{65535, 0}, {}, {}}, true),
		}}
		d.Meshes[0].Weights = []float64{1, .5}
		if edit != nil {
			edit(d, p)
		}
	})
}

func TestAttributeMorphRoundTrip(t *testing.T) {
	data := morphAttributesSample(t, nil)
	for _, format := range []string{"gltf", "glb", "pose"} {
		root, err := DecodeGLTF(context.Background(), data, nil)
		if err != nil {
			t.Fatal(err)
		}
		var o *Object
		root.Visit(func(n *Object) {
			if n.Geometry != nil {
				o = n
			}
		})
		g := o.Geometry
		out := o.posed()
		if out.colors[0] != [4]float32{.75, .25, 1, 1} || out.colors[2] != [4]float32{.5, 1, 1, .5} {
			t.Fatal("clamp after summing all targets", out.colors)
		}
		if out.uv1[1] != (Vec2{0, 1}) || out.vertices[6] != -.5 || out.vertices[7] != 1 {
			t.Fatal("UV deltas", out.uv1, out.vertices[:8])
		}
		if Vec3(out.vertices[8:11]) != (Vec3{0, 1, 0}) || out.vertices[11] != -1 {
			t.Fatal("tangent basis did not follow UV1", out.vertices[8:12])
		}
		if g.colors[0] != [4]float32{.5, .25, .5, .75} || g.uv1[1] != (Vec2{1, 0}) || g.vertices[6] != 0 {
			t.Fatal("shared geometry mutated")
		}
		if !g.attributes[0].rgb || g.attributes[0].color[0][3] != 0 {
			t.Fatal("lost RGB arity or zero alpha displacement")
		}
		var b bytes.Buffer
		if format == "pose" {
			err = root.WriteGLB(&b)
		} else {
			var l Loader
			err = l.Export(root, format, &b)
		}
		if err != nil {
			t.Fatal(err)
		}
		data = b.Bytes()
	}
	root, err := DecodeGLB(data)
	if err != nil {
		t.Fatal(err)
	}
	root.Visit(func(o *Object) {
		if g := o.Geometry; g != nil {
			if o.deformable() || g.colors[0] != [4]float32{.75, .25, 1, 1} || g.uv1[1] != (Vec2{0, 1}) || g.vertices[6] != -.5 {
				t.Fatal("pose export lost attributes")
			}
		}
	})
}

func TestAttributeMorphCache(t *testing.T) {
	root, err := DecodeGLB(morphAttributesSample(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	s := New().Scene()
	s.Add(root)
	var o *Object
	frame := func() *Geometry {
		var g *Geometry
		s.renderItems(func(d drawItem, pose *Geometry) { o = d.object; g = pose })
		return g
	}
	a := frame()
	if a == nil || a != frame() || len(s.poses) != 1 {
		t.Fatal("unchanged pose was recomputed")
	}
	o.Weights[1] = 0
	b := frame()
	if a == b || len(s.poses) != 1 || b.colors[0] != [4]float32{1, 0, .75, .75} {
		t.Fatal("stale pose")
	}
	o.Hidden = true
	frame()
	if len(s.poses) != 0 {
		t.Fatal("hidden pose retained")
	}
}

func TestInvalidAttributeMorph(t *testing.T) {
	for _, edit := range []func(*gltf.Document, *gltf.Primitive){
		func(d *gltf.Document, p *gltf.Primitive) { delete(p.Attributes, "COLOR_0") },
		func(d *gltf.Document, p *gltf.Primitive) { delete(p.Attributes, "TEXCOORD_0") },
		func(d *gltf.Document, p *gltf.Primitive) { d.Accessors[p.Targets[0]["TEXCOORD_0"]].Normalized = false },
		func(d *gltf.Document, p *gltf.Primitive) { d.Accessors[p.Targets[1]["COLOR_0"]].Normalized = false },
		func(d *gltf.Document, p *gltf.Primitive) { p.Targets[0]["COLOR_0"] = p.Targets[0]["TEXCOORD_0"] },
		func(d *gltf.Document, p *gltf.Primitive) { d.Accessors[p.Targets[0]["TEXCOORD_1"]].Count = 2 },
	} {
		if _, err := DecodeGLB(morphAttributesSample(t, edit)); err == nil {
			t.Fatal("invalid attribute morph accepted")
		}
	}
}
