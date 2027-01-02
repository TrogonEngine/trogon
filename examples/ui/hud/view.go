package main

import (
	"image"
	"image/color"
	"log"
	"math"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// view shows the game in the window. An engine has a renderer instead, and
// gives it what ui.Layers returns.
type view struct {
	widget.WidgetBase
	ui    *game.UI
	dive  *dive
	water *image.RGBA
	last  time.Time
	scale float32

	begin func() // before the first frame
	end   func() // after each
	err   string
}

func newView(ui *game.UI, d *dive) *view {
	v := &view{ui: ui, dive: d, scale: 1}
	v.SetVisible(true)
	v.SetEnabled(true)
	return v
}

func (v *view) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return geometry.Sz(c.MaxWidth, c.MaxHeight)
}

func (v *view) Draw(ctx widget.Context, canvas widget.Canvas) {
	if v.last.IsZero() {
		v.begin()
	}
	defer v.end()
	now := ctx.Now()
	if !v.last.IsZero() {
		v.step(min(now.Sub(v.last), 100*time.Millisecond))
	}
	v.last = now
	out, ok := canvas.(widget.ScaledImageDrawer)
	if ok {
		v.scale = out.DeviceScale()
		size := v.Bounds().Size()
		out.DrawScaledImage(v.frame(int(size.Width*v.scale), int(size.Height*v.scale)), v.Bounds().Min, v.scale)
	}
	v.SetNeedsRedraw(true)
	if s, ok := ctx.(widget.AnimationScheduler); ok {
		s.ScheduleAnimationFrame()
	}
}

func (v *view) step(dt time.Duration) {
	if v.ui.Top() == "" && !v.ui.EditingHUD() { // a menu pauses the game
		v.dive.step(dt)
	}
	v.ui.Step(dt)
	if err := v.ui.Err(); err == nil {
		v.err = ""
	} else if err.Error() != v.err { // in a file that somebody is changing
		v.err = err.Error()
		log.Print(v.err)
	}
}

// frame draws the game, and then its user interface.
func (v *view) frame(width, height int) *image.RGBA {
	if v.water == nil || v.water.Rect.Dx() != width || v.water.Rect.Dy() != height {
		v.water = water(width, height)
		v.ui.Resize(width, height)
	}
	frame := image.NewRGBA(v.water.Rect)
	copy(frame.Pix, v.water.Pix)
	v.ui.DrawOver(frame)
	return frame
}

var keys = map[event.Key]game.Button{
	event.KeyUp: game.Up, event.KeyDown: game.Down, event.KeyLeft: game.Left, event.KeyRight: game.Right, event.KeyEnter: game.Accept,
	event.KeyEscape: game.Menu, event.KeyBackspace: game.Back, event.KeyTab: game.Next,
	event.KeyC: game.Recolor, event.KeyH: game.Hide, event.KeyZ: game.Undo, event.KeyY: game.Redo,
}

// Event gives the input to the user interface. What it does not take is for
// the game.
func (v *view) Event(_ widget.Context, e event.Event) bool {
	switch e := e.(type) {
	case *event.KeyEvent:
		b, ok := keys[e.Key]
		if b == game.Menu && v.ui.EditingHUD() {
			b = game.Back
		}
		return ok && v.ui.Button(b, e.KeyType != event.KeyRelease)
	case *event.MouseEvent:
		at := e.Position.Sub(v.Bounds().Min).Scale(v.scale)
		taken := v.ui.Pointer(at.X, at.Y)
		if e.Button == event.ButtonLeft && (e.MouseType == event.MousePress || e.MouseType == event.MouseRelease) {
			taken = v.ui.Click(e.MouseType == event.MousePress)
		}
		return taken
	case *event.WheelEvent:
		return v.ui.Scroll(e.Delta.X, e.Delta.Y)
	}
	return false
}

func (*view) Children() []widget.Widget { return nil }

// water paints the sea: light from above, rays and the ground.
func water(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	mix := func(a, b, t float64) float64 { return a + (b-a)*min(max(t, 0), 1) }
	for py := range height {
		y := float64(py) / float64(height)
		for px := range width {
			x := float64(px) / float64(width)
			angle := math.Atan2(x-.62, y+.35) // from the sun
			ray := math.Pow(.5+.5*math.Sin(angle*38+2*math.Sin(angle*17)), 3) * math.Exp(-2.2*y)
			light := math.Exp(-1.9*y)*(1-.5*math.Abs(x-.6)) + .28*ray
			r, g, b := mix(2, 96, light*light), mix(18, 196, light), mix(34, 205, light)
			ground := .80 + .05*math.Sin(x*5+1) + .02*math.Sin(x*17) + .006*math.Sin(x*61)
			for _, hill := range []struct{ lift, dark float64 }{{.16, .62}, {0, .25}} {
				if y > ground-hill.lift*(.6+.4*math.Sin(x*7+hill.lift*20)) {
					r, g, b = mix(3, r, hill.dark), mix(20, g, hill.dark), mix(28, b, hill.dark)
				}
			}
			img.SetRGBA(px, py, color.RGBA{uint8(r), uint8(g), uint8(b), 255})
		}
	}
	return img
}
