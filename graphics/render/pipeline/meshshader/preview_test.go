package meshshader

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"os"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Check for edits to either side of the generated pair without requiring a
// Vulkan SDK or reproducing a particular release of the shader compiler.
func TestShaderFiles(t *testing.T) {
	want, err := os.ReadFile("shaders.sha256")
	if err != nil {
		t.Fatal(err)
	}
	var got strings.Builder
	for _, name := range []string{"preview.mesh", "preview.frag", "mesh.spv", "frag.spv"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&got, "%x  %s\n", sha256.Sum256(data), name)
	}
	if got.String() != string(want) {
		t.Fatal("mesh shaders changed: run go generate -tags trogon_meshshader ./graphics/render/pipeline/meshshader on Linux")
	}
}

func triangles(n int) *gfx.MeshData {
	m := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangentUV1Color}
	for i := range n {
		z, r, g := float32(.2), float32(0), float32(1)
		if i == 0 {
			z, r, g = .8, 1, 0
		}
		for _, p := range [][2]float32{{-.8, -.8}, {.8, -.8}, {0, .8}} {
			m.Indices = append(m.Indices, uint32(len(m.Indices)))
			m.Vertices = append(m.Vertices, p[0], p[1], z, 0, 0, 1, 0, 0, 1, 0, 0, 1, 0, 0, r, g, 0, 1)
		}
	}
	return m
}

func TestSceneFrames(t *testing.T) {
	// Reuse one mesh at different positions and change the submesh of
	// another without a re-upload. The camera can move between submissions.
	mesh := triangles(2)
	mesh.Submeshes = []gfx.IndexRange{{First: 0, Count: 3}, {First: 3, Count: 3}}
	white := triangles(1)
	for i := 0; i < len(white.Vertices); i += white.Format.Floats() {
		white.Vertices[i+15], white.Vertices[i+16] = 1, 1
	}
	scene, err := NewScene(64, 64, map[gfx.MeshID]*gfx.MeshData{1: mesh, 7: white})
	if errors.Is(err, gfx.ErrUnsupported) {
		if !NativeBuild {
			return
		}
		t.Skip("no native mesh device")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer scene.Close()
	clear(mesh.Vertices)
	scale := mgl32.Scale3D(.45, .75, 1)
	left, right := mgl32.Translate3D(-.5, 0, 0).Mul4(scale), mgl32.Translate3D(.5, 0, 0).Mul4(scale)
	p := gfx.FramePacket{
		Views: []gfx.View{{View: mgl32.Ident4(), Proj: mgl32.Ident4()}},
		Instances: []gfx.Instance{
			{Mesh: 1, Submesh: 1, Transform: left, Color: mgl32.Vec4{1, 1, 1, 1}},
			{Mesh: 7, Transform: right, Color: mgl32.Vec4{0, 0, 1, 1}},
			{Mesh: 7, Transform: mgl32.Translate3D(8, 0, 0), Color: mgl32.Vec4{1, 1, 1, 1}},
		},
	}
	dst := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	draw := func() {
		t.Helper()
		if err := scene.Render(&p, 0, dst); err != nil {
			t.Fatal(err)
		}
	}
	draw()
	if a, b := dst.NRGBAAt(16, 32), dst.NRGBAAt(48, 32); a.G != 255 || a.R != 0 || b.B != 255 || b.R != 0 {
		t.Fatal(a, b)
	}
	p.Instances[0].Submesh = 0
	p.Views[0].View = mgl32.Translate3D(.5, 0, 0)
	p.Sun = gfx.DirectionalLight{Color: mgl32.Vec3{1, 1, 1}, Direction: mgl32.Vec3{0, 0, 1}}
	draw()
	if c := dst.NRGBAAt(32, 32); c.R != 51 || c.G != 0 || dst.NRGBAAt(16, 32).A != 0 {
		t.Fatal("stale or unlit frame", c)
	}
	p.Instances = nil
	draw()
	if dst.NRGBAAt(32, 32).A != 0 {
		t.Fatal("stale geometry")
	}
	alias := *scene
	alias.Close()
	if err := scene.Render(&p, 0, dst); !errors.Is(err, gfx.ErrClosed) {
		t.Fatal(err)
	}
}

func TestClusterPacking(t *testing.T) {
	m := triangles(70)
	words, parts, err := pack(nil, m)
	if err != nil || len(parts) != 1 || parts[0].groups < 4 {
		t.Fatal(err, parts)
	}
	var total uint32
	for i := range parts[0].groups {
		r := words[parts[0].clusters+clusterWords*i:]
		if r[0] > 64 || r[1] > 64 {
			t.Fatal("cluster overflow")
		}
		for _, tri := range r[66 : 66+r[1]] {
			for j := range 3 {
				idx := tri >> (8 * j) & 255
				if idx >= r[0] || r[2+idx]%3 != uint32(j) {
					t.Fatal("wrong winding")
				}
			}
		}
		total += r[1]
	}
	if total != 70 {
		t.Fatal(total)
	}
	m.Indices[0] = 9999
	if _, _, err = pack(nil, m); err == nil {
		t.Fatal("invalid index accepted")
	}
}

func TestMeshDraw(t *testing.T) {
	img, err := Draw(triangles(70), View{Width: 64, Height: 64})
	if errors.Is(err, gfx.ErrUnsupported) {
		if !available {
			return
		}
		t.Skip("no native mesh device")
	}
	if err != nil {
		t.Fatal(err)
	}
	if c := img.NRGBAAt(32, 32); c.R != 255 || c.G != 0 || c.A != 255 {
		t.Fatal("wrong depth or color", c)
	}
	if img.NRGBAAt(2, 2).A != 0 || img.NRGBAAt(16, 48).A != 255 {
		t.Fatal("wrong triangle coverage")
	}
}
