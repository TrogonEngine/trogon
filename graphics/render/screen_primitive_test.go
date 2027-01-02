package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestScreenPrimitivePixels(t *testing.T) {
	s := newStage(t, 97, 65, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	white := mgl32.Vec4{1, 1, 1, 1}
	d := gfx.MaterialDesc{ScreenSize: float32(math.NaN()), DoubleSided: true, NoCastShadows: true, Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 0, 0, 1}}}
	if _, err := s.r.CreateMaterial(&d); err == nil {
		t.Fatal("invalid width accepted")
	}
	for _, size := range []float32{9, -5} {
		d.ScreenSize = size
		mat, err := s.r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		g := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
		for _, p := range []mgl32.Vec2{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
			var x, delta float32
			if size < 0 {
				x, delta = p[0], 2
			}
			g.Vertices = append(g.Vertices, x, 0, 0, delta, 0, 0, 0, 0, p[0], p[1], 0, 1)
		}
		mesh := s.mesh(g)
		for _, z := range []float32{-2, -7} {
			s.p.Instances = []gfx.Instance{{Mesh: mesh, Material: mat, Color: white, Transform: mgl32.Translate3D(0, 0, z)}}
			img := s.draw()
			// Count a vertical cross-section through the center. Moving
			// away must change only the segment length.
			n := 0
			for y := 0; y < s.h; y++ {
				c := img.NRGBAAt(48, y)
				if c.R > 120 && c.G < 30 && c.B < 30 {
					n++
				}
			}
			if n != int(math.Abs(float64(size))) {
				t.Errorf("size %.0f at z=%.0f covers %d pixels", size, z, n)
			}
			wantPixel(t, "center", img, 48, 32, mgl32.Vec3{1, 0, 0})
		}
	}
}
