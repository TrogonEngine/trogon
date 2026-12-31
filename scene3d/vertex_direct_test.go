package scene3d

import (
	"bytes"
	"context"
	"math"
	"strings"
	"testing"
)

func directWave() VertexGraph {
	return VertexGraph{Margin: 2, Nodes: []ShaderNode{
		{Op: "u"}, {Op: "time"}, {Op: "uniform", Value: 12}, {Op: "x", Inputs: []int{3}},
		{Op: "multiply", Inputs: []int{1, 4}}, {Op: "add", Inputs: []int{2, 5}},
		{Op: "sin", Inputs: []int{6}}, {Op: "normal"}, {Op: "multiply", Inputs: []int{8, 7}},
	}, Targets: []VertexTarget{{Offset: 9, Weight: 1}}}
}

func directSheet(t *testing.T, v VertexGraph) *Geometry {
	t.Helper()
	base, err := Parametric(6, 4, func(x, y float32) Vec3 { return Vec3{x - .5, y - .5, 0} })
	if err != nil {
		t.Fatal(err)
	}
	g, err := base.WithVertexGraph(v)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestVertexDirect(t *testing.T) {
	g := directSheet(t, directWave())
	if !strings.Contains(g.program.glsl, "shaderTime") || !strings.Contains(g.program.wgsl, "frame.shader_uniforms[12]") || len(g.morphs) != 0 {
		t.Fatal("not a vertex program")
	}
	if clock, mask := g.VertexInputs(); !clock || mask != 1<<12 {
		t.Fatal(clock, mask)
	}
	s := New().Scene()
	o := Mesh(g, nil)
	s.Add(o)
	s.Shaders.Uniforms[12][0] = math.Pi / 2
	if _, hi, _ := o.Bounds(); hi[2] != 1 {
		t.Fatal(hi)
	}
	s.Shaders.Uniforms[12][0] = 0
	s.Shaders.Time = math.Pi / 2
	hit, ok := s.RaycastRay(Vec3{0, 0, 2}, Vec3{0, 0, -1})
	if !ok || math.Abs(float64(hit.Distance-1.5)) > 1e-5 {
		t.Fatal(hit)
	}
	s.renderItems(func(d drawItem, pose *Geometry) {
		if pose == nil || pose.point(6)[2] != 1 {
			t.Error("fallback upload")
		}
	})
	s.Shaders.Time = 0
	s.renderItems(func(d drawItem, pose *Geometry) {
		if pose == nil || pose.point(6)[2] != 0 {
			t.Error("stale pose")
		}
	})
	if g.point(6)[2] != 0 || !s.animatedShaders {
		t.Fatal("modified source or clock")
	}
}

func TestVertexTexture(t *testing.T) {
	v := VertexGraph{Margin: 1, Texture: &VertexTexture{Width: 2, Height: 1, RGBA: []byte{0, 0, 0, 255, 255, 0, 0, 255}},
		Nodes:   []ShaderNode{{Op: "uv"}, {Op: "sample", Inputs: []int{1}}, {Op: "x", Inputs: []int{2}}, {Op: "normal"}},
		Targets: []VertexTarget{{Offset: 4, Weight: 3}}}
	g := directSheet(t, v)
	v.Texture.RGBA[4] = 0
	g.VertexGraph().Texture.RGBA[4] = 0
	pose := Mesh(g, nil).posed()
	if pose.point(0)[2] != 0 || pose.point(6)[2] != 1 {
		t.Fatal("sample or ownership")
	}
	v.Texture.Width = 3
	if _, err := compileVertexGraph(v); err == nil {
		t.Fatal("short pixel storage")
	}
	v.Texture = nil
	if _, err := compileVertexGraph(v); err == nil {
		t.Fatal("missing sampler")
	}
}

func TestVertexSkinAndMorph(t *testing.T) {
	s := New().Scene()
	root, err := s.LoadGLBBytes(sample(t, animatedSample))
	if err != nil {
		t.Fatal(err)
	}
	var part *Object
	root.Visit(func(o *Object) {
		if o.Geometry != nil {
			part = o
		}
	})
	v := VertexGraph{Nodes: []ShaderNode{{Op: "parameter", Value: 0}, {Op: "time"}, {Op: "vec3", Inputs: []int{1, 1, 2}}, {Op: "parameter", Value: 1}}, Targets: []VertexTarget{{Offset: 3, Weight: 4}}}
	part.Geometry, err = part.Geometry.WithVertexGraph(v)
	if err != nil {
		t.Fatal(err)
	}
	root.Mixer.Play(0)
	root.Mixer.Seek(.75)
	s.Shaders.Time = .5
	verify := func(r *Object) {
		lo, hi, _ := r.Bounds()
		if lo[0] != 1.5 || hi[1] != 2 || hi[2] != .5 {
			t.Fatalf("lost skin, morph or graph: %v %v", lo, hi)
		}
	}
	verify(root)
	var data bytes.Buffer
	if err = root.WriteSceneGLB(&data); err != nil {
		t.Fatal(err)
	}
	other, err := DecodeGLB(data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	other.Mixer.Play(0)
	other.Mixer.Seek(.75)
	verify(other)
}

func TestVertexBake(t *testing.T) {
	for _, g := range []*Geometry{vertexSheet(t), directSheet(t, directWave())} {
		s := New().Scene()
		o := Mesh(g, nil)
		s.Add(o)
		s.Shaders.Time = .3
		s.Shaders.Uniforms[12][0] = 1.1
		s.Shaders.Uniforms[15][3] = .8
		initial := s.Shaders
		for _, binary := range []bool{true, false} {
			var buf bytes.Buffer
			write := o.WriteVertexAnimationGLTF
			if binary {
				write = o.WriteVertexAnimationGLB
			}
			if err := write(&buf, 2, 8); err != nil {
				t.Fatal(err)
			}
			if s.Shaders != initial || bytes.Contains(buf.Bytes(), []byte("vertexGraph")) {
				t.Fatal("live input changed or graph retained")
			}
			var root *Object
			var err error
			if binary {
				root, err = DecodeGLB(buf.Bytes())
			} else {
				root, err = DecodeGLTF(context.Background(), buf.Bytes(), nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			if root.Mixer == nil || !root.Mixer.Play(0) {
				t.Fatal("missing glTF clip")
			}
			for j := range 9 {
				time := float32(j) / 4
				root.Mixer.Seek(time)
				s.Shaders.Time = initial.Time + time
				lo, hi, _ := root.Bounds()
				a, b, _ := o.Bounds()
				if !lo.ApproxEqualThreshold(a, 1e-5) || !hi.ApproxEqualThreshold(b, 1e-5) {
					t.Fatalf("%d: %v..%v want %v..%v", j, lo, hi, a, b)
				}
			}
			s.Shaders = initial
		}
		var out bytes.Buffer
		if o.WriteVertexAnimationGLB(&out, 2, 513) == nil || o.WriteVertexAnimationGLB(&out, 0, 5) == nil || out.Len() != 0 {
			t.Fatal("invalid bake was not atomic")
		}
	}
}
