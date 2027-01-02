//go:build !js

package scene3d

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestVertexGraphUploads(t *testing.T) {
	dev := null.New(null.Config{})
	defer dev.Close()
	r, err := render.New(dev, render.Config{DisableRayTracing: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	adapter := NewRenderer(r)
	defer adapter.Close()
	s := New().Scene()
	sheet := vertexSheet(t)
	s.Add(Mesh(sheet, nil))
	s.Add(Mesh(sheet, nil))
	for _, mode := range []Primitive{PointList, LineStrip} {
		g, err := NewPrimitive(mode, []Vec3{{0, 0, 0}, {1, 0, 0}, {1, 1, 0}}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		v := VertexGraph{Nodes: []ShaderNode{
			{Op: "position"}, {Op: "time"}, {Op: "sin", Inputs: []int{2}},
		}, Targets: []VertexTarget{{Offset: 1, Weight: 3}}}
		g, err = g.WithVertexGraph(v)
		if err != nil {
			t.Fatal(err)
		}
		s.Add(Mesh(g, nil))
	}
	var packet gfx.FramePacket
	s.Shaders.Uniforms[15][3] = .5
	var uploads [4]gfx.MeshID
	for frame, seconds := range []float32{0, math.Pi / 2, -math.Pi / 2} {
		packet.Reset()
		s.Shaders.Time = seconds
		if err := adapter.Append(s, &packet, 128, 128, gfx.TargetOffscreen); err != nil {
			t.Fatal(err)
		}
		if err := r.Render(&packet); err != nil {
			t.Fatal(err)
		}
		if len(packet.Instances) != 4 || len(adapter.meshes) != 3 || len(s.poses) != 0 {
			t.Fatalf("instances %d meshes %d poses %d", len(packet.Instances), len(adapter.meshes), len(s.poses))
		}
		for i, instance := range packet.Instances {
			if frame != 0 && uploads[i] != instance.Mesh {
				t.Fatal("mesh uploaded twice")
			}
			uploads[i] = instance.Mesh
			span := instance.Morphs
			if frame == 0 {
				if span.Count != 0 {
					t.Fatal("unexpected rest weight")
				}
				continue
			}
			want := float32(math.Sin(float64(seconds)))
			if i < 2 {
				want *= .5
			}
			if span.Count != 1 || packet.Morphs[span.First].Weight != want {
				t.Fatalf("frame %d instance %d: %+v", frame, i, packet.Morphs)
			}
		}
	}
}

func TestDirectVertexUploads(t *testing.T) {
	dev := null.New(null.Config{})
	defer func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
	}()
	r, err := render.New(dev, render.Config{DisableRayTracing: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	adapter := NewRenderer(r)
	defer adapter.Close()
	adapter.GPUDriven = true
	s := New().Scene()
	g := directSheet(t, directWave())
	shared := Paint(0x117788)
	s.Add(Mesh(g, shared))
	s.Add(Mesh(Box(1, 1, 1), shared))
	var packet gfx.FramePacket
	var mesh gfx.MeshID
	for i := range 3 {
		packet.Reset()
		s.Shaders.Time = float32(i)
		if err := adapter.Append(s, &packet, 128, 128, gfx.TargetOffscreen); err != nil {
			t.Fatal(err)
		}
		if err := r.Render(&packet); err != nil {
			t.Fatal(err)
		}
		a, b := packet.Instances[0], packet.Instances[1]
		if a.Material == b.Material || len(adapter.materials) != 2 {
			t.Fatal("shared vertex program on rigid mesh")
		}
		if i > 0 && mesh != a.Mesh {
			t.Fatal("direct shader reuploaded vertices")
		}
		mesh = a.Mesh
	}
}
