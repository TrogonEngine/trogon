package scene3d

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"github.com/qmuntal/gltf"
)

func shaderModel(t *testing.T) (*Scene, *Object) {
	t.Helper()
	m := Paint(0xffffff)
	m.Fragment = "/* application-only fragment */"
	m.PointSize, m.LineWidth = 7, 2
	m.BaseMap = solidPixel(19, 23, 51, 77)
	m.Textures = &ShaderTextures{}
	m.Textures[0] = ShaderTexture{Pixels: m.BaseMap}
	m.Textures[1] = ShaderTexture{Pixels: solidPixel(99, 123, 111, 20)} // unused
	m.Textures[14] = ShaderTexture{Pixels: solidPixel(12, 14, 82, 255), SRGB: true,
		Sampler:   Sampler{Mag: gltf.MagNearest, Min: gltf.MinLinearMipMapLinear, S: gltf.WrapClampToEdge, T: gltf.WrapMirroredRepeat},
		Transform: &TextureTransform{Scale: Vec2{-1, 2}, Offset: Vec2{1, .3}, Rotation: .2}}
	m.Graph = &ShaderGraph{Nodes: []ShaderNode{
		{Op: "uv"}, {Op: "sample", Value: MapCount, Inputs: []int{1}},
		{Op: "sample", Value: MapCount + 14, Inputs: []int{1}},
		{Op: "time"}, {Op: "sin", Inputs: []int{4}}, {Op: "mix", Inputs: []int{2, 3, 5}},
		{Op: "uniform", Value: 15}, {Op: "multiply", Inputs: []int{6, 7}}, {Op: "xyz", Inputs: []int{8}},
	}, Outputs: map[string]int{"color": 9}}
	s := New().Scene()
	part := Mesh(Box(1, 1, 1), m)
	s.Add(part)
	s.Shaders.Time, s.Shaders.Paused = 7.25, true
	s.Shaders.Uniforms[15] = Vec4{.25, 2, 3, 1}
	s.Shaders.Uniforms[3] = Vec4{8, 9, 10, 11}
	return s, part
}

func TestShaderModelRoundTrip(t *testing.T) {
	s, part := shaderModel(t)
	want := s.Shaders
	want.Uniforms[3] = Vec4{}
	for _, format := range []string{"glb", "gltf", "pose"} {
		t.Run(format, func(t *testing.T) {
			var b bytes.Buffer
			write := part.WriteSceneGLB
			if format == "pose" {
				write = part.WriteGLB
			}
			if format == "gltf" {
				write = part.WriteSceneGLTF
			}
			if err := write(&b); err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(b.Bytes(), []byte(part.Material.Fragment)) {
				t.Fatal("GLSL was serialized")
			}
			var doc gltf.Document
			if err := gltf.NewDecoder(bytes.NewReader(b.Bytes())).Decode(&doc); err != nil {
				t.Fatal(err)
			}
			images := 2
			if format == "pose" {
				images = 1
			}
			if len(doc.Images) != images || len(doc.Textures) != images {
				t.Fatalf("images %d textures %d", len(doc.Images), len(doc.Textures))
			}
			var root *Object
			var err error
			if format == "gltf" {
				root, err = DecodeGLTF(context.Background(), b.Bytes(), nil)
			} else {
				root, err = DecodeGLB(b.Bytes())
			}
			if err != nil {
				t.Fatal(err)
			}
			var got *Material
			root.Visit(func(o *Object) {
				if o.Geometry != nil {
					got = o.Material
				}
			})
			if got == nil || got.Fragment != "" || got.LineWidth != 2 || got.PointSize != 7 || !reflect.DeepEqual(got.BaseMap, part.Material.BaseMap) {
				t.Fatal("standard material changed")
			}
			state, saved := root.ShaderState()
			if format == "pose" {
				if saved || got.Graph != nil || got.Textures != nil {
					t.Fatal("pose contains live settings")
				}
				return
			}
			if !saved || state != want {
				t.Fatalf("unexpected shader inputs %+v", state)
			}
			if !reflect.DeepEqual(got.Graph, part.Material.Graph) || got.Textures == nil || got.Textures[0].Pixels != got.BaseMap ||
				got.Textures[1].Pixels != nil || !reflect.DeepEqual(got.Textures[14], part.Material.Textures[14]) {
				t.Fatal("lost graph, sampler, UV mapping or shared image")
			}
			if _, err := got.GLSL(); err != nil {
				t.Fatal(err)
			}
			dest := New().Scene()
			if !dest.Add(root) || dest.Shaders != want {
				t.Fatal("empty scene failed to adopt inputs")
			}
			dest.Shaders.Time = 8
			dest.Shaders.Paused = false
			b.Reset()
			if err := root.WriteSceneGLB(&b); err != nil {
				t.Fatal(err)
			}
			next, err := DecodeGLB(b.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			if state, ok := next.ShaderState(); !ok || state != dest.Shaders {
				t.Fatal("re-export used stale inputs")
			}
			root.Remove()
			if state, ok := root.ShaderState(); !ok || state != want {
				t.Fatal("detached state changed")
			}
			dest.Shaders = ShaderInputs{}
			dest.Add(Group("existing"))
			dest.Add(root)
			if dest.Shaders != (ShaderInputs{}) {
				t.Fatal("second model overwrote inputs")
			}
			dest = New().Scene()
			dest.Shaders.Time = 10
			dest.Add(root)
			if dest.Shaders.Time != 10 {
				t.Fatal("overwrote custom scene clock")
			}
		})
	}
}

func TestShaderModelVariant(t *testing.T) {
	s, part := shaderModel(t)
	alt := part.Material
	part.Material = Paint(0x002233)
	part.Variants = &MaterialVariants{}
	if err := part.Variants.Add("Live", map[*Object]*Material{part: alt}); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := part.WriteSceneGLB(&b); err != nil {
		t.Fatal(err)
	}
	dst := New().Scene()
	root, err := dst.LoadGLBBytes(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if dst.Shaders.Time != s.Shaders.Time || dst.Shaders.Uniforms[15] != s.Shaders.Uniforms[15] {
		t.Fatal("variant inputs missing")
	}
	for _, index := range []int{0, 1, 0} {
		if err := root.Variants.Select(index); err != nil {
			t.Fatal(err)
		}
		root.Visit(func(o *Object) {
			if o.Geometry != nil && (o.Material.Graph != nil) != (index == 1) {
				t.Fatalf("wrong graph on variant %d", index)
			}
		})
	}
}

func TestShaderModelValidation(t *testing.T) {
	s, part := shaderModel(t)
	var b bytes.Buffer
	if err := part.WriteSceneGLTF(&b); err != nil {
		t.Fatal(err)
	}
	type obj = map[string]any
	for _, name := range []string{"forward", "slot", "duplicate", "missing", "index", "absent", "extra", "short", "long", "many", "invalid"} {
		t.Run(name, func(t *testing.T) {
			var doc obj
			if err := json.Unmarshal(b.Bytes(), &doc); err != nil {
				t.Fatal(err)
			}
			meta := func(key string) obj { return doc[key].([]any)[0].(obj)["extras"].(obj)["trogon"].(obj) }
			inputs := meta("scenes")["shaderInputs"].(obj)
			m := meta("materials")
			tex := m["textures"].([]any)
			switch name {
			case "forward":
				m["graph"].(obj)["nodes"].([]any)[1] = obj{"op": "sample", "inputs": []int{3}, "value": 17}
			case "slot":
				tex[0].(obj)["slot"] = 15
			case "duplicate":
				tex[1].(obj)["slot"] = 0
			case "missing":
				delete(tex[0].(obj), "slot")
			case "index":
				tex[1].(obj)["index"] = -1
			case "absent":
				delete(tex[0].(obj), "index")
			case "extra":
				delete(m, "graph")
			case "short":
				inputs["uniforms"] = [][]int{{1, 2, 3}}
			case "long":
				inputs["uniforms"] = [][]int{{1, 2, 3, 4, 5}}
			case "many":
				inputs["uniforms"] = make([][4]int, 17)
			case "invalid":
				inputs["time"] = 1e100
			}
			data, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if root, err := DecodeGLTF(context.Background(), data, nil); err == nil || root != nil {
				t.Fatal("accepted malformed shader metadata")
			}
		})
	}
	b.Reset()
	s.Shaders.Time = float32(math.Inf(1))
	if part.WriteSceneGLB(&b) == nil || b.Len() != 0 {
		t.Fatal("exported invalid clock")
	}
	s.Shaders.Time = 0
	part.Material.Textures = nil
	if part.WriteSceneGLB(&b) == nil || b.Len() != 0 {
		t.Fatal("exported missing texture")
	}
}
