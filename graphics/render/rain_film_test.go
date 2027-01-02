package render

import (
	"bytes"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"os"
	"testing"
)

func TestRainFilm(t *testing.T) {
	center := func(s *RainFilm) mgl32.Vec2 {
		var p mgl32.Vec2
		var mass float32
		for i, v := range s.depth {
			mass += v
			p = p.Add(mgl32.Vec2{float32(i % s.w), float32(i / s.w)}.Mul(v))
		}
		if mgl32.Abs(mass-20) > .001 {
			t.Fatal("water loss", mass)
		}
		return p.Mul(1 / mass)
	}
	smooth, _ := NewRainFilm(mgl32.Vec2{1, 1}, 101, 101)
	rough, _ := NewRainFilm(mgl32.Vec2{1, 1}, 101, 101)
	for i, s := range []*RainFilm{smooth, rough} {
		for range 2 {
			if err := s.Drop(mgl32.Vec2{.3, .2}, 1); err != nil {
				t.Fatal(err)
			}
		}
		if s.depth[2050] < 19.99 {
			t.Fatal("drops did not merge")
		}
		if err := s.Step(.6, mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, -1, 0}, float32(i), 0); err != nil {
			t.Fatal(err)
		}
	}
	before := center(smooth)
	if err := smooth.Step(.4, mgl32.Vec3{0, -1, 0}, mgl32.Vec3{-1, 0, 0}, 0, 0); err != nil {
		t.Fatal(err)
	}
	tilted := center(smooth)
	slow := center(rough)
	t.Log("centroids smooth, rough, tilted", before, slow, tilted)
	if slow[1]+10 > before[1] || tilted[0] < before[0]+6 || mgl32.Abs(tilted[1]-before[1]) > .001 || smooth.depth[2050] <= 0 {
		t.Fatal("gravity, roughness or pinned film")
	}
}

// The map leans as glTF maps do: green is the lean against V.
func TestRainFilmNormals(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	film, _ := NewRainFilm(mgl32.Vec2{1, 1}, 33, 33)
	if err := film.Drop(mgl32.Vec2{.5, .5}, 50); err != nil {
		t.Fatal(err)
	}
	if _, err := film.NormalTexture(r); err != nil {
		t.Fatal(err)
	}
	at := func(x, y int) []byte { return film.rgba[4*(y*33+x):] }
	if above, below := at(16, 15)[1], at(16, 17)[1]; above <= 128 || below >= 128 {
		t.Errorf("green is %d above the drop and %d below", above, below)
	}
	if left, right := at(15, 16)[0], at(17, 16)[0]; left >= 128 || right <= 128 {
		t.Errorf("red is %d left of the drop and %d right", left, right)
	}
}

func TestVulkanRainFilm(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	s := newStage(t, 160, 160, Config{AntiAliasing: AAOff})
	film, _ := NewRainFilm(mgl32.Vec2{.5, .5}, 64, 64)
	id, err := film.NormalTexture(s.r)
	if err != nil {
		t.Fatal(err)
	}
	desc := gfx.MaterialDesc{Label: "glass", Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.5, Roughness: .05, Thickness: .65}, Textures: gfx.MaterialTextures{Normal: id}}
	mat, err := s.r.CreateMaterial(&desc)
	if err != nil {
		t.Fatal(err)
	}
	for i := -6; i <= 6; i++ {
		m := matte(.01)
		if i%2 == 0 {
			m.Emissive = mgl32.Vec3{.9, .4, .2}
		}
		s.put(shapes.CubeMesh(), m, mgl32.Vec3{float32(i) * .32, 0, -3}, mgl32.Vec3{.16, 2, .05})
	}
	mesh := gfx.MeshData{Label: "wet panel", Format: gfx.MeshPosNormalUVTangent, Indices: []uint32{0, 1, 2, 0, 2, 3}, Vertices: []float32{
		-1, -1, -2, 0, 0, 1, 0, 1, 1, 0, 0, 1,
		1, -1, -2, 0, 0, 1, 1, 1, 1, 0, 0, 1,
		1, 1, -2, 0, 0, 1, 1, 0, 1, 0, 0, 1,
		-1, 1, -2, 0, 0, 1, 0, 0, 1, 0, 0, 1}}
	s.p.Instances = append(s.p.Instances, gfx.Instance{Mesh: s.mesh(&mesh), Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Ident4()})
	dry := s.draw()
	for i := 1; i < 9; i++ {
		if err := film.Drop(mgl32.Vec2{float32(i) / 10, .12}, .8); err != nil {
			t.Fatal(err)
		}
	}
	if err := film.Step(.44, mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, -1, 0}, .2, 0); err != nil {
		t.Fatal(err)
	}
	if err := film.Upload(s.r, id); err != nil {
		t.Fatal(err)
	}
	wet := s.draw()
	var changes int
	for i := 0; i < len(wet.Pix); i += 4 {
		if mgl32.Abs(float32(wet.Pix[i])-float32(dry.Pix[i])) > 5 {
			changes++
		}
	}
	s.p.Views[0].View = mgl32.Translate3D(-.16, 0, 0)
	moved := s.draw()
	s.p.Views[0].View = mgl32.Ident4()
	back := s.draw()
	t.Log("changed glass pixels", changes)
	if changes < 50 || bytes.Equal(wet.Pix, moved.Pix) || !bytes.Equal(wet.Pix, back.Pix) {
		t.Fatal("wet glass projection")
	}
}
