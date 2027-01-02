package render

import (
	"image/color"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/presentation/motion"
)

func TestMotionSurface(t *testing.T) {
	s := pictured(t)
	d := motion.Document{Width: 32, Height: 32, FPS: 2, Frames: 2, Layers: []motion.Layer{
		{Kind: "box", Width: 32, Height: 32, Color: color.NRGBA{R: 255, A: 255}, Keys: []motion.Key{{Frame: 0, X: 16, Y: 16, Scale: 1, Opacity: 1}}},
		{Kind: "box", Width: 32, Height: 32, Color: color.NRGBA{G: 255, A: 255}, Keys: []motion.Key{{Frame: 0, X: -16, Y: 16, Scale: 1, Opacity: 1}, {Frame: 1, X: 16, Y: 16, Scale: 1, Opacity: 1}}},
	}}
	c, err := d.Compile(nil)
	if err != nil {
		t.Fatal(err)
	}
	p := c.Player()
	screen, err := p.NewSurface(s.r, "motion")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := screen.Close(); err != nil {
			t.Error(err)
		}
	}()
	desc := gfx.MaterialDesc{Label: "motion", Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Roughness: 1, Emissive: mgl32.Vec3{1, 1, 1}}}
	desc.Textures.Emissive = screen.Texture
	mat, err := s.r.CreateMaterial(&desc)
	if err != nil {
		t.Fatal(err)
	}
	defer s.r.DestroyMaterial(mat)
	s.p.Sun.Ambient = .3
	s.add(0, 0, 0, 8, 8).Material = mat
	if c := s.draw(t)(32, 32); !red(c) {
		t.Fatal("first frame", c)
	}
	if _, err := p.Advance(time.Second / 2); err != nil {
		t.Fatal(err)
	}
	if err := screen.Update(); err != nil {
		t.Fatal(err)
	}
	if c := s.draw(t)(32, 32); !green(c) {
		t.Fatal("second frame", c)
	}
}
