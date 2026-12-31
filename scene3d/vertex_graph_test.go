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

func vertexWave() VertexGraph {
	return VertexGraph{
		Nodes: []ShaderNode{
			{Op: "normal"}, {Op: "u"}, {Op: "multiply", Inputs: []int{1, 2}},
			{Op: "time"}, {Op: "sin", Inputs: []int{4}}, {Op: "uniform", Value: 15},
			{Op: "w", Inputs: []int{6}}, {Op: "multiply", Inputs: []int{5, 7}},
		}, Targets: []VertexTarget{{Offset: 3, Weight: 8}},
	}
}

func vertexSheet(t *testing.T) *Geometry {
	t.Helper()
	base, err := Parametric(6, 4, func(x, y float32) Vec3 { return Vec3{x - .5, y - .5, 0} })
	if err != nil {
		t.Fatal(err)
	}
	v := vertexWave()
	g, err := base.WithVertexGraph(v)
	if err != nil {
		t.Fatal(err)
	}
	v.Nodes[2].Inputs[0] = 0
	v.Targets[0].Weight = 1
	altered := g.VertexGraph()
	altered.Nodes[2].Inputs[1] = 0
	if base.HasVertexGraph() || base.morphs != nil || !reflect.DeepEqual(*g.VertexGraph(), vertexWave()) {
		t.Fatal("mutable graph reference or modified source geometry")
	}
	return g
}

func TestVertexGraphMotion(t *testing.T) {
	g := vertexSheet(t)
	if clock, mask := g.VertexInputs(); !clock || mask != 1<<15 {
		t.Fatal(clock, mask)
	}
	layout := g.deformation(2048)
	if layout == nil || len(layout.targets) != 1 || layout.targets[0][1] != planePosition|planeNormal|planeTangent {
		t.Fatal("missing GPU planes")
	}
	s := New().Scene()
	part := Mesh(g, nil)
	s.Add(part)
	s.Shaders.Uniforms[15][3] = .75
	s.renderItems(func(d drawItem, pose *Geometry) {
		if d.geometry != g || pose != nil {
			t.Error("per-frame CPU upload")
		}
	})
	if !s.animatedShaders {
		t.Fatal("clock not running")
	}
	for _, tc := range []struct{ time, weight float32 }{{0, 0}, {math.Pi / 2, .75}, {-math.Pi / 2, -.75}} {
		s.Shaders.Time = tc.time
		posed := part.posed()
		if posed.point(0)[2] != 0 || posed.point(6)[2] != tc.weight {
			t.Fatal("edge motion", posed.point(0), posed.point(6))
		}
		lo, hi, ok := s.Bounds()
		if !ok || lo[2] != min(tc.weight, 0) || hi[2] != max(tc.weight, 0) {
			t.Fatal("deformed bounds", lo, hi)
		}
		hit, ok := s.RaycastRay(Vec3{0, 0, 2}, Vec3{0, 0, -1})
		if !ok || math.Abs(float64(hit.Distance-(2-.5*tc.weight))) > 1e-5 {
			t.Fatal("pick missed displaced sheet", hit)
		}
		if !finite(posed.vertices[3]) || tc.weight > 0 && posed.vertices[3] >= 0 {
			t.Fatal("normal did not tilt")
		}
		if part.Weights != nil || g.point(6)[2] != 0 {
			t.Fatal("modified rest pose")
		}
	}
	s.Shaders.Time = math.Pi / 2
	other := New().Scene()
	other.Add(Mesh(g, nil))
	if _, hi, _ := other.Bounds(); hi[2] != 0 {
		t.Fatal("shared geometry leaked frame state")
	}
	s.Shaders.Uniforms[15][3] = .25
	if _, hi, _ := s.Bounds(); hi[2] != .25 {
		t.Fatal("stale uniform")
	}
}

func TestVertexGraphExport(t *testing.T) {
	s := New().Scene()
	part := Mesh(vertexSheet(t), nil)
	s.Add(part)
	s.Shaders.Time = math.Pi / 2
	s.Shaders.Paused = true
	s.Shaders.Uniforms[15][3] = .5
	for _, format := range []string{"glb", "gltf", "pose"} {
		t.Run(format, func(t *testing.T) {
			var b bytes.Buffer
			write := part.WriteSceneGLB
			if format == "gltf" {
				write = part.WriteSceneGLTF
			}
			if format == "pose" {
				write = part.WriteGLB
			}
			if err := write(&b); err != nil {
				t.Fatal(err)
			}
			var doc gltf.Document
			if err := gltf.NewDecoder(bytes.NewReader(b.Bytes())).Decode(&doc); err != nil {
				t.Fatal(err)
			}
			primitive := doc.Meshes[0].Primitives[0]
			if format == "pose" {
				if len(primitive.Targets) != 0 || primitive.Extras != nil || doc.Scenes[0].Extras != nil {
					t.Fatal("pose contains graph")
				}
			} else if len(primitive.Targets) != 1 || len(doc.Nodes[0].Weights) != 1 || doc.Nodes[0].Weights[0] != .5 {
				t.Fatal("missing ordinary glTF morph or saved weight")
			}
			var loaded *Object
			var err error
			if format == "gltf" {
				loaded, err = DecodeGLTF(context.Background(), b.Bytes(), nil)
			} else {
				loaded, err = DecodeGLB(b.Bytes())
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, hi, _ := loaded.Bounds(); hi[2] != .5 {
				t.Fatal("changed exported shape", hi)
			}
			dest := New().Scene()
			dest.Add(loaded)
			if format != "pose" && dest.Shaders != s.Shaders {
				t.Fatal("inputs lost")
			}
			dest.Shaders.Time = 0
			_, hi, _ := loaded.Bounds()
			if format == "pose" && hi[2] != .5 || format != "pose" && hi[2] != 0 {
				t.Fatal("wrong response to seek", hi)
			}
			if format == "gltf" {
				var raw map[string]any
				if err := json.Unmarshal(b.Bytes(), &raw); err != nil {
					t.Fatal(err)
				}
				p := raw["meshes"].([]any)[0].(map[string]any)["primitives"].([]any)[0].(map[string]any)
				delete(p, "targets")
				delete(raw["nodes"].([]any)[0].(map[string]any), "weights")
				invalid, err := json.Marshal(raw)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := DecodeGLTF(context.Background(), invalid, nil); err == nil {
					t.Fatal("graph without targets")
				}
			}
		})
	}
}

func TestVertexGraphLimits(t *testing.T) {
	base := Box(1, 1, 1)
	for _, mutate := range []func(*VertexGraph){
		func(v *VertexGraph) { v.Targets = nil },
		func(v *VertexGraph) { v.Targets = make([]VertexTarget, 17) },
		func(v *VertexGraph) { v.Targets[0].Offset = 2 },
		func(v *VertexGraph) { v.Targets[0].Weight = 3 },
		func(v *VertexGraph) { v.Targets[0].Weight = -1 },
		func(v *VertexGraph) { v.Nodes[2].Inputs[1] = 3 },
		func(v *VertexGraph) { v.Normal = 2 },
		func(v *VertexGraph) { v.Nodes[0].Op = "world" },
		func(v *VertexGraph) { v.Nodes[5].Value = 16 },
		func(v *VertexGraph) { v.Nodes[5].Value = float32(math.NaN()) },
	} {
		graph := vertexWave()
		mutate(&graph)
		if _, err := base.WithVertexGraph(graph); err == nil {
			t.Errorf("accepted invalid graph %+v", graph)
		}
	}
	if _, err := vertexSheet(t).WithVertexGraph(vertexWave()); err == nil {
		t.Fatal("replaced morph data")
	}
}
