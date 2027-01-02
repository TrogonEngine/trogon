package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// gridPlate is a square with sides of w object units and n cells a side.
func gridPlate(w float32, n int) *gfx.MeshData {
	m := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangent}
	for y := range n + 1 {
		for x := range n + 1 {
			u, v := float32(x)/float32(n), float32(y)/float32(n)
			m.Vertices = append(m.Vertices, (u-.5)*w, (v-.5)*w, 0, 0, 0, 1, u, 1-v, 1, 0, 0, 1)
		}
	}
	for y := range n {
		for x := range n {
			a := uint32(y*(n+1) + x)
			b, c, d := a+1, a+uint32(n)+1, a+uint32(n)+2
			m.Indices = append(m.Indices, a, b, d, a, d, c)
		}
	}
	return m
}

func scaledStage(t *testing.T, hardware bool) *stage {
	s := newStage(t, 96, 96, Config{AntiAliasing: AAOff, HardwareRayQueries: hardware})
	s.p.Environment.RayTracing = true
	s.p.Environment.Intensity, s.p.Environment.Exposure = .001, 1
	return s
}

// A mirror's normal map turns it towards a lamp beside it. Neither the unit
// of the mesh nor the number of its triangles changes what it shows.
func TestRayNormalMapScale(t *testing.T) { rayNormalMapScale(t, scaledStage(t, false)) }

func rayNormalMapScale(t *testing.T, s *stage) {
	white := mgl32.Vec4{1, 1, 1, 1}
	tilt, err := s.r.UploadTexture(&gfx.TextureData{Width: 1, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{191, 128, 238, 255}}})
	if err != nil {
		t.Fatal(err)
	}
	material := func(d gfx.MaterialDesc) gfx.MaterialID {
		id, err := s.r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	mirror := material(gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Metallic: 1, Roughness: .04}, Textures: gfx.MaterialTextures{Normal: tilt}})
	lamp := material(gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Emissive: mgl32.Vec3{0, 1, 0}, Roughness: 1}})
	cube := s.mesh(shapes.CubeMesh())
	for _, c := range []struct {
		scale float32
		cells int
	}{{1, 4}, {.01, 4}, {100, 4}, {1, 256}, {10, 16}, {1000, 64}} {
		s.p.Instances = []gfx.Instance{
			{Mesh: s.mesh(gridPlate(.6/c.scale, c.cells)), Material: mirror, Color: white, Transform: mgl32.Translate3D(0, 0, -3).Mul4(mgl32.Scale3D(c.scale, c.scale, c.scale))},
			{Mesh: cube, Material: lamp, Color: white, Transform: mgl32.Translate3D(2.6, 0, -1.5).Mul4(mgl32.Scale3D(.6, .6, .6))},
		}
		s.p.Frame++
		if px := s.draw().NRGBAAt(48, 48); px.G < 200 {
			t.Errorf("scale %g, %d cells: the mirror shows %v instead of the lamp", c.scale, c.cells, px)
		}
	}
}

// A plate between the sun and a wall keeps its shadow, whatever the unit of
// its mesh and the size of its triangles.
func TestRayShadowScale(t *testing.T) { rayShadowScale(t, scaledStage(t, false)) }

func rayShadowScale(t *testing.T, s *stage) {
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-1, 0, -1}.Normalize(), Color: mgl32.Vec3{1, 1, 1}, Shadows: true}
	wall := s.mesh(gridPlate(4, 1))
	for _, c := range []struct {
		scale float32
		cells int
	}{{1, 1}, {1, 256}, {100, 256}, {1000, 16}, {1000, 64}} {
		s.p.Instances = []gfx.Instance{
			{Mesh: wall, Color: white, Transform: mgl32.Translate3D(0, 0, -3)},
			{Mesh: s.mesh(gridPlate(.25/c.scale, c.cells)), Color: white, Transform: mgl32.Translate3D(1.5, 0, -1.5).Mul4(mgl32.Scale3D(c.scale, c.scale, c.scale))},
		}
		s.p.Frame++
		img := s.draw()
		if dark, lit := img.NRGBAAt(48, 48), img.NRGBAAt(48, 80); int(dark.G)+30 > int(lit.G) {
			t.Errorf("scale %g, %d cells: %v in the shadow, %v beside it", c.scale, c.cells, dark, lit)
		}
	}
}
