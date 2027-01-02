package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A flat mirror shows a soap film behind the eye. Its transmitted light
// comes from a white card. Compare both UV-driven and texture-driven
// bands with the same uniform-film controls as the raster test.
func TestRayFilmMap(t *testing.T) {
	const n = 33
	s := causticStage(t, n, n, Config{HardwareRayQueries: true})
	mirror := matte(1)
	mirror.Roughness, mirror.Metallic = .045, 1
	s.put(shapes.CubeMesh(), mirror, mgl32.Vec3{0, 0, -2.01}, mgl32.Vec3{3, 3, .01})
	quad := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 2, 1, 0, 3, 2}}
	const fov = .65
	s.p.Views[0].Proj = gfx.PerspectiveReverseZ(fov, 1, .1)
	radius := float32(6 * math.Tan(fov/2))
	for _, q := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		quad.Vertices = append(quad.Vertices, radius*q[0], radius*q[1], 2, 0, 0, -1, (q[0]+1)*.5, (1-q[1])*.5, 1, 0, 0, 1)
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Instances = append(s.p.Instances, gfx.Instance{Mesh: s.mesh(quad), Color: white, Transform: mgl32.Ident4()})
	emitter := matte(0)
	emitter.Emissive = white.Vec3()
	s.put(shapes.CubeMesh(), emitter, mgl32.Vec3{0, 0, 3}, mgl32.Vec3{6, 6, .1})
	data := make([]byte, 128*4)
	for x := range 128 {
		copy(data[x*4:], []byte{255, 255, byte(2*x + 1), 255})
	}
	mask, err := s.r.UploadTexture(&gfx.TextureData{Width: 128, Height: 1, Mips: [][]byte{data}, Format: gfx.FormatRGBA8Unorm})
	if err != nil {
		t.Fatal(err)
	}
	trace := func(leaf string, nm float32) []ReferencePixel {
		d := gfx.MaterialDesc{DoubleSided: true, Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: white, GlassIOR: 1, Roughness: .045, Optics: gfx.MaterialOptics{Film: 1, FilmIOR: 1.5, FilmThickness: nm}}}
		if leaf != "" {
			d.Surface = &gfx.SurfaceGraph{Nodes: []gfx.PixelNode{{Op: leaf}, {Op: "parameter", Value: 600}, {Op: "parameter", Value: 200}, {Op: "multiply", Inputs: []int{1, 2}}, {Op: "add", Inputs: []int{3, 4}}}, Outputs: map[string]int{"film_thickness": 5}}
			if leaf == "mask_b" {
				d.Textures.Occlusion = mask
			}
		}
		mat, err := s.r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		s.p.Instances[1].Material = mat
		s.p.Frame++
		f, err := s.r.TraceReference(t.Context(), s.p, ReferenceSettings{Centred: true, Bounces: 3, Samples: 384, Seed: 17})
		if err != nil {
			t.Fatal(err)
		}
		return f.Pixels
	}
	uv, texture := trace("u", 0), trace("mask_b", 0)
	var span, largest float32
	for _, x := range []int{4, 10, 16, 22, 28} {
		u := (float32(x) + .5) / n
		i := n/2*n + x
		uniform := trace("", 200+600*u)[i].Beauty()
		a, b := uv[i].Beauty(), texture[i].Beauty()
		t.Logf("u %.3f UV %v mask %v uniform %v", u, a, b, uniform)
		largest = max(largest, a.Sub(uniform).Len(), b.Sub(uniform).Len())
		span = max(span, a.Sub(uv[n/2*n+4].Beauty()).Len())
	}
	if !(largest < .04 && span > .09) {
		t.Errorf("band error %.5f variation %.5f", largest, span)
	}
}
