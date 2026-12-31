//go:build !js

package scene3d

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render"
	"github.com/trogonengine/trogon/render/null"
)

func TestLoadLocal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "triangle.glb")
	if err := os.WriteFile(path, sample(t, func(*gltf.Document) {}), 0600); err != nil {
		t.Fatal(err)
	}
	s := New().Scene()
	if _, err := s.LoadGLB(path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadGLB(path + ".absent"); err == nil {
		t.Fatal("missing model accepted")
	}
	if err := s.Environment(path); err == nil {
		t.Fatal("accepted GLB as HDR")
	}
}

func TestDrawAndRelease(t *testing.T) {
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
	defer func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	}()
	adapter := NewRenderer(r)
	s := New().Scene()
	g := Box(1, 1, 1)
	m := Paint(0xe13551)
	m.BaseMap = image.NewNRGBA(image.Rect(0, 0, 2, 2))
	group := Group("pair")
	s.Add(group)
	for i := range 2 {
		child := Mesh(g, m)
		child.Position[0] = float32(i)
		group.Add(child)
	}
	packet := &gfx.FramePacket{}
	frame := func() {
		t.Helper()
		packet.Reset()
		if err := adapter.Append(s, packet, 128, 128, gfx.TargetOffscreen); err != nil {
			t.Fatal(err)
		}
		if err := r.Render(packet); err != nil {
			t.Fatal(err)
		}
	}
	frame()
	if len(packet.Instances) != 2 || len(adapter.meshes) != 1 || len(adapter.materials) != 1 || len(adapter.textures) != 1 {
		t.Fatal("expected two instances with shared uploads")
	}
	handle := packet.Instances[0].Mesh
	tex := adapter.textures[textureKey{m.BaseMap, true}].value
	frame()
	if packet.Instances[0].Mesh != handle || adapter.textures[textureKey{m.BaseMap, true}].value != tex {
		t.Fatal("reuploaded unchanged mesh or texture")
	}
	group.CastShadow = false
	frame()
	if len(adapter.materials) != 1 || adapter.materials[materialKey{m, false}] == nil {
		t.Fatal("shadow change left a stale material")
	}
	group.Remove()
	frame()
	if len(adapter.materials)+len(adapter.textures)+len(adapter.meshes) != 0 {
		t.Fatal("uploads retained after removal")
	}
	s.Add(group)
	frame()
	if err := adapter.Close(); err != nil {
		t.Fatal(err)
	}
	if len(adapter.materials)+len(adapter.textures)+len(adapter.meshes) != 0 {
		t.Fatal("uploads retained on close")
	}
}
