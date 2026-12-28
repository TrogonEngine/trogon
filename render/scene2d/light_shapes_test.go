package scene2d

import (
	"bytes"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"image"
	"image/color"
	"testing"
)

func TestLightConesAreaAndShadowSwitch(t *testing.T) {
	r := newRenderer(t)
	p, err := Register(r)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	const w, h = 64, 32
	s := Scene{Width: w, Height: h, Camera: Camera{Scale: 1}, Sprites: []Sprite{
		{Rect: Rect{0, 0, w, h}, Layer: -1, Color: color.NRGBA{200, 200, 200, 255}, Light: 1},
		{Rect: Rect{20, 8, 4, 16}, Color: color.NRGBA{200, 100, 100, 255}, Light: 1, Height: 6, Bevel: 2},
	}}
	l := gfx.Light{Type: gfx.LightSpot, Direction: mgl32.Vec3{.96, 0, -.28}, Inner: .1, Outer: .3, Position: mgl32.Vec3{34, 16, 5}, Color: mgl32.Vec3{1, 1, 1}, Intensity: 1.2, Range: 20, Shadows: true}
	var frame uint64
	draw := func() *image.NRGBA {
		p.Show(&s, &Lighting{Unit: 8, Lights: []gfx.Light{l}})
		frame++
		if err := r.Render(&gfx.FramePacket{Frame: frame, Views: []gfx.View{{Width: w, Height: h, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 2, .1)}}}); err != nil {
			t.Fatal(err)
		}
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		if err := r.ReadView(0, img.Pix); err != nil {
			t.Fatal(err)
		}
		return img
	}
	spot := draw()
	l.Direction[0] *= -1
	reverse := draw()
	l.Type = gfx.LightPoint
	point := draw()
	l.Shadows = false
	off := draw()
	l.Type = gfx.LightRect
	l.Width = 8
	l.Height = 3
	rect := draw()
	l.Color[0] = 0
	cyan := draw()
	near, shadow := point.NRGBAAt(36, 16), point.NRGBAAt(15, 16)
	t.Logf("near=%v behind=%v", near, shadow)
	if near.R < 20 || shadow.R != 0 || bytes.Equal(cyan.Pix, point.Pix) {
		t.Fatal("positive controls failed")
	}
	if spot.NRGBAAt(48, 16).R <= reverse.NRGBAAt(48, 16).R || reverse.NRGBAAt(25, 16).R <= spot.NRGBAAt(25, 16).R || off.NRGBAAt(15, 16).R == 0 || bytes.Equal(off.Pix, rect.Pix) {
		t.Fatal("beam orientation, area or shadow toggle", spot.NRGBAAt(48, 16), reverse.NRGBAAt(25, 16), off.NRGBAAt(15, 16))
	}
	for _, c := range []struct {
		name string
		img  *image.NRGBA
	}{{"spot", spot}, {"reverse", reverse}, {"rectangle", rect}, {"shadowsOff", off}} {
		diff := 0
		for i := 0; i < len(point.Pix); i += 4 {
			if !bytes.Equal(point.Pix[i:i+4], c.img.Pix[i:i+4]) {
				diff++
			}
		}
		t.Logf("%s vs point: %d/%d distinct pixels", c.name, diff, w*h)
		if diff == 0 {
			t.Errorf("no change for %s", c.name)
		}
	}
}
