package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

// Pan across small brushed grooves and repeating ridges, roughly six
// source texels per pixel. Measure linear highlights before tonemapping.
func TestNormalVariancePan(t *testing.T) {
	const w, h, n = 160, 112, 256
	s := newIndirectStage(t, w, h, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, 0, -1}, Color: mgl32.Vec3{1, 1, 1}}
	s.p.Environment.Intensity = .00001
	quad := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, q := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		quad.Vertices = append(quad.Vertices, 3*q[0], 3*q[1], -3, 0, 0, 1, (q[0]+1)*2.5, (1-q[1])*2.5, 1, 0, 0, 1)
	}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(quad), Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}}}
	upload := func(tex *gfx.TextureData) gfx.TextureID {
		id, err := s.r.UploadTexture(tex)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	type result struct{ energy, width, flicker float64 }
	for _, tile := range []bool{false, true} {
		normal, packed := make([]byte, n*n*4), make([]byte, n*n*4)
		for i := range n * n {
			x, y := float64(i%n), float64(i/n)
			a, b := .19*math.Sin(x*2.7)+.08*math.Sin(x*.34), .015*math.Cos(y)
			if tile {
				a = .17*math.Sin(x*1.37) + .08*math.Sin(x*.35)
				b = .12*math.Cos(y*1.23) + .07*math.Sin(y*.3)
			}
			copy(normal[4*i:], []byte{byte(128 + 127*a), byte(128 + 127*b), 0, 255})
			copy(packed[4*i:], []byte{0, 52, 255, 255})
		}
		norm, _ := surfaces.SquareTexture("xy", n, normal, false)
		mr, _ := surfaces.SquareTexture("metal", n, packed, false)
		read := func() result {
			mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{NormalXY: true, Textures: gfx.MaterialTextures{Normal: upload(&norm), MetallicRoughness: upload(&mr)}, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{.8, .8, .8, 1}, Metallic: 1, Roughness: 1}})
			if err != nil {
				t.Fatal(err)
			}
			s.p.Instances[0].Material = mat
			var energy, moment, change float64
			var prev []mgl32.Vec3
			const frames = 18
			for frame := range frames {
				s.p.Views[0].View = mgl32.Translate3D(.012*float32(frame), .007*float32(frame), 0)
				s.p.Frame++
				s.finish()
				pix := s.hdr()
				for i, p := range pix {
					x, y := float64(i%w)-w*.5, float64(i/w)-h*.5
					e := float64(p[0])
					energy += e
					moment += e * (x*x + y*y)
					if prev != nil {
						d := e - float64(prev[i][0])
						change += d * d
					}
				}
				prev = pix
			}
			mean := energy / (frames * w * h)
			return result{mean, math.Sqrt(moment / energy), math.Sqrt(change/((frames-1)*w*h)) / mean}
		}
		raw := read()
		if err := surfaces.FilterNormalMips(&norm, &mr, true, 1); err != nil {
			t.Fatal(err)
		}
		filtered := read()
		t.Logf("roof tiles %v, raw %+v, filtered %+v", tile, raw, filtered)
		if !(filtered.flicker < .6*raw.flicker && filtered.width > raw.width && math.Abs(filtered.energy/raw.energy-1) < .12) {
			t.Error("highlight coverage or stability")
		}
	}
}
