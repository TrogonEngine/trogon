package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A mirror two metres in front of the eye shows a metallic panel behind
// the eye. Remove the mirror and put the eye at its virtual position to
// measure the same footprint directly. Move the panel, keeping irradiance
// constant, until the smooth highlight covers thousands of flakes.
func TestRayGlints(t *testing.T) {
	const n = 96
	s := causticStage(t, n, n, Config{HardwareRayQueries: true})
	mirror := matte(1)
	mirror.Metallic, mirror.Roughness = 1, .045
	s.put(shapes.CubeMesh(), mirror, mgl32.Vec3{0, 0, -2.01}, mgl32.Vec3{2, 2, .01})
	reflector := s.p.Instances[0]
	quad := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 2, 1, 0, 3, 2}}
	for _, q := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		quad.Vertices = append(quad.Vertices, q[0], q[1], 0, 0, 0, -1, q[0], q[1], 1, 0, 0, 1)
	}
	panel := gfx.Instance{Mesh: s.mesh(quad), Color: mgl32.Vec4{1, 1, 1, 1}}
	v := &s.p.Views[0]
	v.Proj = gfx.PerspectiveReverseZ(.05, 1, .1)
	s.p.Sun = gfx.DirectionalLight{}
	for _, triplanar := range []bool{false, true} {
		g := &gfx.SurfaceGraph{Triplanar: triplanar, Glints: &gfx.Glints{Density: 1e6, Size: .0002, Spread: .1}}
		if !triplanar {
			g.UVScale = 4
		}
		paint := matte(.5)
		paint.Metallic, paint.Roughness = 1, .6
		mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Label: "paint", Params: paint, Surface: g})
		if err != nil {
			t.Fatal(err)
		}
		panel.Material = mat
		if err := s.r.PrewarmMaterials(); err != nil {
			t.Fatal(err)
		}
		for _, z := range []float32{3, 90} {
			panel.Transform = mgl32.Translate3D(0, 0, z).Mul4(mgl32.Scale3D(4, 4, 1))
			s.p.Lights = []gfx.Light{{Type: gfx.LightPoint, Color: mgl32.Vec3{1, 1, 1}, Position: mgl32.Vec3{0, 0, -5}, Range: (z + 5) * 4, Intensity: (z + 5) * (z + 5), Radius: .001}}
			var avg, cv [2]float64
			for i := range 2 {
				s.p.Instances = []gfx.Instance{panel}
				v.View = mgl32.LookAtV(mgl32.Vec3{0, 0, -4}, mgl32.Vec3{}, mgl32.Vec3{0, 1, 0})
				if i == 1 {
					s.p.Instances = append(s.p.Instances, reflector)
					v.View = mgl32.Ident4()
				}
				px := s.settle(3)
				var samples []float32
				for y := 8; y < n-8; y++ {
					for x := 8; x < n-8; x++ {
						samples = append(samples, px[y*n+x][1])
					}
				}
				m, d := meanAndSpread(samples)
				avg[i], cv[i] = m, d/m
			}
			t.Logf("triplanar %v, distance %.1f, direct and reflected mean %v, relative spread %v", triplanar, z+4, avg, cv)
			if !(avg[0] > .01 && math.Abs(avg[1]/avg[0]-1) < .2) {
				t.Error("reflected highlight lost energy")
			}
			for _, spread := range cv {
				if !(z < 10 && spread > .1 || z > 10 && spread < .06) {
					t.Error("sparkles did not follow the footprint")
				}
			}
		}
	}
}
