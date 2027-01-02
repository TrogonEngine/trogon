package scene3d

import (
	"bytes"
	"slices"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

func quantizedQuad(t *testing.T, mode gltf.PrimitiveMode, edit func(*gltf.Document, *gltf.Primitive)) []byte {
	return sample(t, func(d *gltf.Document) {
		d.ExtensionsUsed = []string{meshQuantization}
		d.ExtensionsRequired = d.ExtensionsUsed
		p := d.Meshes[0].Primitives[0]
		write := func(data any, size int, normalized bool) int {
			i := modeler.WriteAccessor(d, gltf.TargetArrayBuffer, data)
			a := d.Accessors[i]
			a.Normalized = normalized
			// Signed byte triplets occupy a padded word.
			if size == 3 {
				a.Type = gltf.AccessorVec3
				d.BufferViews[*a.BufferView].ByteStride = 4
			}
			return i
		}
		p.Attributes["POSITION"] = write([][4]int8{{-128, -127, 0}, {127, -127, 0}, {-127, 127, 0}, {127, 127, 0}}, 3, true)
		p.Attributes["NORMAL"] = write([][4]int8{{0, 0, 127}, {0, 0, 127}, {0, 0, 127}, {0, 0, 127}}, 3, true)
		p.Attributes["TEXCOORD_0"] = write([][2]int16{{-2, -3}, {2, -3}, {-2, 3}, {2, 3}}, 2, false)
		p.Attributes["TANGENT"] = write([][4]int8{{0, 127, 0, -127}, {0, 127, 0, -127}, {0, 127, 0, -127}, {0, 127, 0, -127}}, 4, true)
		p.Targets = []gltf.PrimitiveAttributes{{"POSITION": write([][4]int8{{0, 0, 127}, {}, {}, {}}, 3, true)}}
		d.Meshes[0].Weights = []float64{.5}
		p.Mode = mode
		if mode == gltf.PrimitiveTriangleFan {
			p.Indices = gltf.Index(modeler.WriteIndices(d, []uint16{0, 1, 3, 2}))
		}
		if edit != nil {
			edit(d, p)
		}
	})
}

func TestQuantizedGeometry(t *testing.T) {
	for _, tc := range []struct {
		mode gltf.PrimitiveMode
		want []uint32
	}{
		{gltf.PrimitiveTriangleStrip, []uint32{0, 1, 2, 1, 3, 2}},
		{gltf.PrimitiveTriangleFan, []uint32{1, 3, 0, 3, 2, 0}},
	} {
		data := quantizedQuad(t, tc.mode, nil)
		for round := range 2 {
			root, err := DecodeGLB(data)
			if err != nil {
				t.Fatal(err)
			}
			var part *Object
			root.Visit(func(o *Object) {
				if o.Geometry != nil {
					part = o
				}
			})
			g := part.Geometry
			if !slices.Equal(g.indices, tc.want) {
				t.Fatalf("wrong winding for %v: %v", tc.mode, g.indices)
			}
			want := []float32{-1, -1, 0, 0, 0, 1, -2, -3, 0, 1, 0, -1}
			if !g.authoredTangents || !slices.Equal(g.vertices[:stride], want) || part.posed().point(0)[2] != .5 {
				t.Fatalf("round %d: %v, posed %v", round, g.vertices[:stride], part.posed().point(0))
			}
			var buf bytes.Buffer
			if err := root.WriteSceneGLB(&buf); err != nil {
				t.Fatal(err)
			}
			data = buf.Bytes()
		}
	}
}

func TestBadQuantizedAttribute(t *testing.T) {
	for _, edit := range []func(*gltf.Document, *gltf.Primitive){
		func(d *gltf.Document, p *gltf.Primitive) { d.ExtensionsRequired = nil },
		func(d *gltf.Document, p *gltf.Primitive) { d.Accessors[p.Attributes["NORMAL"]].Normalized = false },
		func(d *gltf.Document, p *gltf.Primitive) {
			d.Accessors[p.Attributes["TANGENT"]].ComponentType = gltf.ComponentUbyte
		},
		func(d *gltf.Document, p *gltf.Primitive) {
			d.Accessors[p.Targets[0]["POSITION"]].ComponentType = gltf.ComponentUbyte
		},
		func(d *gltf.Document, p *gltf.Primitive) { d.Accessors[p.Attributes["POSITION"]].Count = 2 },
	} {
		if _, err := DecodeGLB(quantizedQuad(t, gltf.PrimitiveTriangleStrip, edit)); err == nil {
			t.Fatal("invalid geometry accepted")
		}
	}
}
