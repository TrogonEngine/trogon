// Command live is an ordinary core.Plugin played in Studio's viewport.
// Steer with A/D or the arrows. Hold Space or the mouse button to climb.
package main

import (
	"image"
	"image/color"
	"image/draw"
	"log"
	"math"

	"github.com/trogonengine/trogon/authoring/editor/preview"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func main() {
	bird := &flight{x: 0.35, y: 0.45}
	if err := preview.Run(core.NewApp(bird), bird.paint); err != nil {
		log.Fatal(err)
	}
}

type flight struct {
	core.BasePlugin
	x, y, vy float64
	ticks    int
}

func (*flight) ID() string { return "live.flight" }
func (f *flight) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{
		Name: "live.fly", ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run: func(ctx *core.SystemCtx) {
			keys := ctx.MustResource[*core.InputSnapshot]()
			if keys.Down(core.DeviceKeyboard, platform.KeyLeft) || keys.Down(core.DeviceKeyboard, platform.KeyA) {
				f.x -= .006
			}
			if keys.Down(core.DeviceKeyboard, platform.KeyRight) || keys.Down(core.DeviceKeyboard, platform.KeyD) {
				f.x += .006
			}
			f.x = max(.1, min(.9, f.x))
			f.vy += .0006
			if keys.Down(core.DeviceKeyboard, platform.KeySpace) || keys.Down(core.DeviceMouse, platform.MouseLeft) {
				f.vy -= .0014
			}
			f.vy = max(-.009, min(.009, f.vy))
			f.y += f.vy
			if f.y > .73 || f.y < .12 {
				f.vy = 0
				f.y = max(.12, min(.73, f.y))
			}
			f.ticks++
		},
	})
}

const sky = 0x68c6cc // Change this color and save to try a live build.

func (f *flight) paint(dst *image.RGBA) error {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	u := max(1, min(w, h)/168)
	box := func(x, y, width, height int, rgb uint32) {
		c := color.RGBA{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), 255}
		draw.Draw(dst, image.Rect(x, y, x+width, y+height), image.NewUniform(c), image.Point{}, draw.Src)
	}
	box(0, 0, w, h, sky)
	box(0, h*2/5, w, h, 0xa1dfcd)
	box(0, h/2, w, h, 0xffdc98)
	for i := -16; i <= 16; i++ {
		r := int(math.Sqrt(float64(273 - i*i)))
		box(3*w/4-r*u, h/4+i*u, 2*r*u, u, 0xfff2b5)
	}
	for i := range 6 {
		x := w - ((i*137+f.ticks/4)*u)%(w+60*u)
		y := h/8 + i%4*h/12
		box(x, y, 40*u, 3*u, 0xfff6d9)
		box(x+8*u, y-3*u, 21*u, 4*u, 0xfff6d9)
	}
	for i, c := range []uint32{0x6aa99c, 0x367d77, 0x194954, 0x112e40} {
		shift := f.ticks * (1 + i*i) / 10
		for j := 0; j <= w/u; j++ {
			t := float64(j + shift + 37*i)
			y := h*(54+12*i)/100 + int(9*math.Sin(t*.057)+5*math.Cos(t*.103))*u
			box(j*u, y, u, h, c)
			if i >= 2 && (j+shift)%39 == 0 {
				box(j*u, y-19*u, 2*u, 23*u, c)
				for k := range 8 {
					box((j-k)*u, y-26*u+k*2*u, (k*2+2)*u, 3*u, c)
				}
			}
		}
	}
	// Tail, body, breast, beak and flapping wing in whole-pixel steps.
	x, y := int(f.x*float64(w)), int(f.y*float64(h))
	sprite := func(a, b, dx, dy int, c uint32) { box(x+a*u, y+b*u, dx*u, dy*u, c) }
	sprite(-17, 1, 16, 4, 0x122d40)
	sprite(-14, 5, 10, 2, 0xfff6d9)
	sprite(-7, -4, 15, 11, 0x122d40)
	sprite(-4, 1, 10, 7, 0xff613e)
	sprite(-1, -8, 9, 10, 0x122d40)
	sprite(4, -6, 3, 3, 0xfff6d9)
	sprite(5, -6, 2, 2, 0x122d40)
	sprite(8, -3, 6, 3, 0xffb535)
	sprite(8, 0, 3, 1, 0xff7635)
	flap := int(3 * math.Sin(float64(f.ticks)*.25))
	sprite(-10, -3+flap, 11, 5, 0x205967)
	sprite(-8, -1+flap, 8, 2, 0x42d5bf)
	return nil
}
