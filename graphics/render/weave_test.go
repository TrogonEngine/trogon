package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestWeaveDraft(t *testing.T) {
	w := &gfx.Weave{Threads: mgl32.Vec2{32, 32}}
	for _, rows := range [][]string{nil, {"101", "0"}, {"01", "ab"}, {"111111111"}, {""}} {
		w.Pattern = rows
		if _, err := surfaceWGSL(&gfx.SurfaceGraph{Weave: w}); err == nil {
			t.Fatal("accepted weave", rows)
		}
	}
	w.Pattern = []string{"10101010", "01010101", "10101010", "01010101", "10101010", "01010101", "10101010", "01010101"}
	if _, err := surfaceWGSL(&gfx.SurfaceGraph{Weave: w, Glints: &gfx.Glints{Density: 1e6}}); err != nil {
		t.Fatal(err)
	}
}

func TestWovenCloth(t *testing.T) {
	const n = 96
	s := newStage(t, n, n, Config{DisableRayTracing: true, NoBackgroundPrewarm: true, AntiAliasing: AAOff})
	needsCompute(t, s.r)
	white := mgl32.Vec4{1, 1, 1, 1}
	quad := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, c := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		quad.Vertices = append(quad.Vertices, c[0], c[1], 0, 0, 0, 1, .5+c[0]*.5, .5+c[1]*.5, 1, 0, 0, 1)
	}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(quad), Color: white, Transform: mgl32.Translate3D(0, 0, -2)}}
	s.p.Environment.Intensity = .00001
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(.86, 1, .05)
	s.p.Lights = []gfx.Light{{Type: gfx.LightRect, Position: mgl32.Vec3{0, 0, -.2}, Direction: mgl32.Vec3{0, 0, -1}, Up: mgl32.Vec3{0, 1, 0}, Width: .16, Height: .16, Color: white.Vec3(), Range: 10, Intensity: 5}}
	for name, pattern := range map[string][]string{"satin": {"01111", "11011", "11110", "10111", "11101"}, "denim": {"0111", "1011", "1101", "1110"}} {
		measure := func(angle, threads float32) (float64, float64) {
			weave := &gfx.Weave{Pattern: pattern, Threads: mgl32.Vec2{threads, threads}, Warp: mgl32.Vec3{.12, .19, .5}, Weft: mgl32.Vec3{.54, .53, .46}, Crimp: .14}
			mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: name, Surface: &gfx.SurfaceGraph{Weave: weave}, Params: gfx.MaterialParams{BaseColor: white, Roughness: .28, Anisotropy: .95, Optics: gfx.MaterialOptics{AnisotropyRotation: angle, UseDielectricF0: true, DielectricF0: mgl32.Vec3{.09, .09, .09}}}})
			if err != nil {
				t.Fatal(err)
			}
			s.p.Instances[0].Material = mat
			if err := s.r.PrewarmMaterials(); err != nil {
				t.Fatal(err)
			}
			px := s.settle(1)
			var xx, yy, noise, mean float64
			for y := 8; y < n-8; y++ {
				for x := 8; x < n-8; x++ {
					c := float64(px[y*n+x][1])
					dx, dy := float64(x)-47.5, float64(y)-47.5
					if dx*dx+dy*dy < 900 {
						xx += dx * dx * c * c
						yy += dy * dy * c * c
					} else {
						noise += math.Abs(c - float64(px[y*n+x-1][1]))
						mean += c
					}
				}
			}
			return math.Sqrt(xx / yy), noise / mean
		}
		x, texture := measure(0, 26)
		y, _ := measure(math.Pi/2, 26)
		far, smooth := measure(0, 260)
		t.Logf("%s highlight aspect %.3f, rotated %.3f, distant %.3f, high frequencies %.4f -> %.4f", name, x, y, far, texture, smooth)
		if !(x > 1.1 && y < .91 && far > 1.08 && smooth < texture*.4) {
			t.Error("thread direction or distant filtering lost")
		}
	}
}
