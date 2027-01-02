package main

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/graphics/scene3d"
)

func TestPipRoundTrip(t *testing.T) {
	src := robot()
	src.Mixer.Play(1)
	src.Mixer.Seek(.89)
	var out bytes.Buffer
	if err := src.WriteSceneGLB(&out); err != nil {
		t.Fatal(err)
	}
	dst, err := scene3d.DecodeGLB(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if dst.Mixer == nil || len(dst.Mixer.Clips()) != 2 {
		t.Fatal("missing clips")
	}
	s := scene3d.New().Scene()
	s.Add(dst)
	cameras := dst.Cameras()
	if len(cameras) != 2 {
		t.Fatal("missing cameras")
	}
	for i, clip := range src.Mixer.Clips() {
		if dst.Mixer.Clips()[i] != clip {
			t.Fatal("changed clip")
		}
		src.Mixer.Play(i)
		dst.Mixer.Play(i)
		for _, at := range []float32{0, .25, .89, 1.2} {
			src.Mixer.Seek(at)
			dst.Mixer.Seek(at)
			for _, node := range cameras {
				if !s.UseCamera(node) {
					t.Fatal("invalid camera")
				}
				if hit, _ := s.Pick(0, 0, 1.35); hit == nil {
					t.Fatalf("%s misses Pip during %s at %v", node.Name, clip.Name, at)
				}
			}
			var bounds [][2]v
			src.Visit(func(o *object) {
				if o.Geometry != nil {
					a, b, _ := o.Bounds()
					bounds = append(bounds, [2]v{a, b})
				}
			})
			dst.Visit(func(o *object) {
				if o.Geometry == nil {
					return
				}
				a, b, _ := o.Bounds()
				if len(bounds) == 0 || a.Sub(bounds[0][0]).Len() > 1e-5 || b.Sub(bounds[0][1]).Len() > 1e-5 {
					t.Fatalf("%s changed during %s at %v", o.Name, clip.Name, at)
				}
				bounds = bounds[1:]
			})
			if len(bounds) != 0 {
				t.Fatal("lost a robot part")
			}
		}
	}
}

func TestRecipes(t *testing.T) {
	for _, id := range []string{"radio", "vases", "grid", "columns", "knot", "finishes", "robot", "aurora"} {
		o, ok := example(id)
		if !ok {
			t.Fatal(id)
		}
		if _, _, ok := o.Bounds(); !ok {
			t.Fatal("empty", id)
		}
		o.Visit(func(n *object) {
			if m := n.Material; m != nil {
				if err := m.Validate(); err != nil {
					t.Errorf("%s: %v", id, err)
				}
				if _, err := m.GLSL(); err != nil {
					t.Errorf("%s: %v", id, err)
				}
			}
		})
	}
	r, _, err := parseRecipe(`{"meshes":[{"kind":"sphere","color":"#abcdef"},{"kind":"sphere","color":"#abcdef"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	var nodes []*scene3d.Object
	r.Visit(func(n *object) {
		if n.Geometry != nil {
			nodes = append(nodes, n)
		}
	})
	if nodes[0].Material != nodes[1].Material || nodes[0].Geometry != nodes[1].Geometry {
		t.Fatal("unshared recipe resources")
	}
	for _, src := range []string{`{}`, `{"meshes":[{"kind":"bad"}]}`, `{"meshes":[{"kind":"box","metallic":-1}]}`, `{"meshes":[{"kind":"box","graph":{"nodes":[{"op":"abs","inputs":[1]}]}}]}`} {
		if _, _, err := parseRecipe(src); err == nil {
			t.Errorf("accepted %s", src)
		}
	}
}

func TestTextStudy(t *testing.T) {
	source := `{"meshes":[{"kind":"text","text":"Olá","depth":0.2},{"kind":"text","text":"שלום"},{"kind":"text","text":"Olá","depth":0.2}]}`
	root, _, err := parseRecipe(source)
	if err != nil {
		t.Fatal(err)
	}
	var meshes []*scene3d.Geometry
	root.Visit(func(o *object) {
		if o.Geometry != nil {
			meshes = append(meshes, o.Geometry)
		}
	})
	if len(meshes) != 3 || meshes[0] != meshes[2] || meshes[0] == meshes[1] {
		t.Fatal("unexpected text cache hit")
	}
	for _, invalid := range []string{`{"kind":"text"}`, `{"kind":"box","text":"x"}`, `{"kind":"text","text":"T","depth":-2}`} {
		if _, _, err := parseRecipe(`{"meshes":[` + invalid + `]}`); err == nil {
			t.Fatalf("accepted %s", invalid)
		}
	}
}
