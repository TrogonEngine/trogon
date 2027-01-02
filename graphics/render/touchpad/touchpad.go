// Package touchpad puts the sticks and buttons of a controller on a touch
// screen. The game reads them as a controller, so one that plays with a
// controller plays by touch without other code. Give a [Pad] to the window's
// Config.TouchPad and draw its [Pad.Image].
package touchpad

import (
	"image"
	"image/color"
	"math"
	"sync"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// Kind is what a control is.
type Kind uint8

// The kinds of control.
const (
	Button     Kind = iota
	LeftStick       // the finger pushes it from where it comes down
	RightStick      // likewise
)

// Control is one stick or button on the screen. Its places and sizes are in
// logical pixels, which look about as large on every screen.
type Control struct {
	Kind Kind
	Code uint16 // the button, such as platform.PadSouth
	// X and Y are the centre, from the left and top edges, or from the right
	// and bottom edges if they are negative.
	X, Y float32
	// Radius is the size of the circle. A finger may miss it by a quarter.
	Radius float32
	Color  color.NRGBA // the zero value is white
}

// Default returns a left stick, a right stick and the four face buttons, for a
// window held sideways.
func Default() []Control {
	return []Control{
		{Kind: LeftStick, X: 110, Y: -110, Radius: 60},
		{Kind: RightStick, X: -260, Y: -90, Radius: 50},
		{Code: platform.PadSouth, X: -100, Y: -50, Radius: 28, Color: color.NRGBA{R: 90, G: 200, B: 90, A: 255}},
		{Code: platform.PadEast, X: -45, Y: -105, Radius: 28, Color: color.NRGBA{R: 220, G: 80, B: 80, A: 255}},
		{Code: platform.PadWest, X: -155, Y: -105, Radius: 28, Color: color.NRGBA{R: 80, G: 130, B: 230, A: 255}},
		{Code: platform.PadNorth, X: -100, Y: -160, Radius: 28, Color: color.NRGBA{R: 230, G: 200, B: 70, A: 255}},
	}
}

// Pad is a controller on the screen. Its methods may be called from any
// goroutine.
type Pad struct {
	mu       sync.Mutex
	controls []control
	hidden   bool
	tapped   uint32 // the buttons that came down since the last State

	// The last picture, and what it shows.
	img        *image.RGBA
	imgScale   float32
	imgX, imgY []float32
	imgHeld    []bool
}

var _ platform.TouchPad = (*Pad)(nil)

type control struct {
	Control
	held           bool
	finger         int
	startX, startY float32
	x, y           float32 // of the finger, from the start, in radii and at most 1 long
}

// New returns a pad with these controls.
func New(controls []Control) *Pad {
	p := &Pad{}
	p.SetControls(controls)
	return p
}

// SetControls changes the controls, such as for a vehicle. It lets go of all.
func (p *Pad) SetControls(controls []Control) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.controls = make([]control, len(controls))
	for i, c := range controls {
		p.controls[i].Control = c
	}
	p.img = nil
}

// SetVisible shows or hides the pad. While it is hidden, touches go to the
// game: hide it in menus, and when the player picks up a real controller.
func (p *Pad) SetVisible(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hidden = !on
	if p.hidden {
		p.release()
	}
}

func (p *Pad) release() {
	p.tapped = 0
	for i := range p.controls {
		p.controls[i].held, p.controls[i].x, p.controls[i].y = false, 0, 0
	}
}

// Release lets go of all controls. The window calls it when it loses the
// focus.
func (p *Pad) Release() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.release()
}

func (c *control) centre(w, h float32) (x, y float32) {
	if x, y = c.X, c.Y; x < 0 {
		x += w
	}
	if y < 0 {
		y += h
	}
	return x, y
}

// Down tells the pad about a finger that came down at x, y in a window of w by
// h, all in logical pixels. It reports whether the finger is on a control. The
// pad then has the finger until [Pad.Up].
func (p *Pad) Down(finger int, x, y, w, h float32) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.hidden {
		return false
	}
	best, near := -1, float32(1.25)
	for i := range p.controls {
		c := &p.controls[i]
		cx, cy := c.centre(w, h)
		if c.held || c.Radius <= 0 {
			continue
		}
		if d := length(x-cx, y-cy) / c.Radius; d <= near {
			best, near = i, d
		}
	}
	if best < 0 {
		return false
	}
	c := &p.controls[best]
	c.held, c.finger, c.startX, c.startY, c.x, c.y = true, finger, x, y, 0, 0
	if c.Kind == Button {
		p.tapped |= 1 << (c.Code & 31)
	}
	return true
}

// Move tells the pad where a finger went. It reports whether the pad has that
// finger.
func (p *Pad) Move(finger int, x, y float32) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.controls {
		if c := &p.controls[i]; c.held && c.finger == finger {
			c.x, c.y = (x-c.startX)/c.Radius, (y-c.startY)/c.Radius
			if l := length(c.x, c.y); l > 1 {
				c.x, c.y = c.x/l, c.y/l
			}
			return true
		}
	}
	return false
}

// Up tells the pad that a finger was lifted. It reports whether the pad had
// that finger.
func (p *Pad) Up(finger int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.controls {
		if c := &p.controls[i]; c.held && c.finger == finger {
			c.held, c.x, c.y = false, 0, 0
			return true
		}
	}
	return false
}

// State returns the buttons that are down, one bit per code, and the four axes
// of the sticks. The window calls it once a frame: a button that was tapped
// since the last call counts as down.
func (p *Pad) State() (buttons uint32, axes [4]float32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	buttons, p.tapped = p.tapped, 0
	for i := range p.controls {
		c := &p.controls[i]
		switch {
		case !c.held:
		case c.Kind == Button:
			buttons |= 1 << (c.Code & 31)
		case c.Kind == LeftStick:
			axes[platform.PadLeftX], axes[platform.PadLeftY] = c.x, c.y
		case c.Kind == RightStick:
			axes[platform.PadRightX], axes[platform.PadRightY] = c.x, c.y
		}
	}
	return buttons, axes
}

// Image draws the pad for a window of width by height physical pixels, with
// scale physical pixels to a logical one: a premultiplied overlay, as the
// window's DrawOverlay takes. It returns the same image until something looks
// different, and nil while the pad is hidden.
func (p *Pad) Image(width, height int, scale float32) *image.RGBA {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.hidden || width <= 0 || height <= 0 || !(scale > 0) {
		return nil
	}
	same := p.img != nil && p.img.Rect.Dx() == width && p.img.Rect.Dy() == height && p.imgScale == scale
	if same {
		for i := range p.controls {
			c := &p.controls[i]
			// A knob that moved by less than two pixels is not worth an upload.
			if c.held != p.imgHeld[i] || length(c.x-p.imgX[i], c.y-p.imgY[i])*c.Radius*scale >= 2 {
				same = false
				break
			}
		}
	}
	if same {
		return p.img
	}
	p.img = image.NewRGBA(image.Rect(0, 0, width, height))
	p.imgScale = scale
	p.imgX, p.imgY, p.imgHeld = p.imgX[:0], p.imgY[:0], p.imgHeld[:0]
	for i := range p.controls {
		c := &p.controls[i]
		p.imgX, p.imgY, p.imgHeld = append(p.imgX, c.x), append(p.imgY, c.y), append(p.imgHeld, c.held)
		x, y := c.centre(float32(width)/scale, float32(height)/scale)
		x, y, r := x*scale, y*scale, c.Radius*scale
		col := c.Color
		if col == (color.NRGBA{}) {
			col = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
		}
		alpha := float32(.5)
		if c.held {
			alpha = .8
		}
		line := max(r/12, 1)
		ring(p.img, x, y, r+line/2, line*2, color.NRGBA{A: 255}, alpha*.6) // for a bright scene
		ring(p.img, x, y, r, line, col, alpha)
		if c.Kind == Button {
			ring(p.img, x, y, r*.8, r, col, alpha*.6)
		} else {
			ring(p.img, x+c.x*r*.6, y+c.y*r*.6, r*.4+line/2, line, color.NRGBA{A: 255}, alpha*.6)
			ring(p.img, x+c.x*r*.6, y+c.y*r*.6, r*.4, r, col, alpha)
		}
	}
	return p.img
}

// ring draws a circle of radius r whose line goes thick pixels inwards, with
// soft edges.
func ring(img *image.RGBA, cx, cy, r, thick float32, c color.NRGBA, alpha float32) {
	box := image.Rect(int(cx-r)-1, int(cy-r)-1, int(cx+r)+2, int(cy+r)+2).Intersect(img.Rect)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			d := length(float32(x)+.5-cx, float32(y)+.5-cy)
			cover := min(max(r-d+.5, 0), 1) * min(max(d-(r-thick)+.5, 0), 1)
			if cover == 0 {
				continue
			}
			a := cover * alpha * float32(c.A) / 255
			o := img.PixOffset(x, y)
			for k, v := range [4]uint8{c.R, c.G, c.B, 255} {
				px := &img.Pix[o+k]
				*px = uint8(min(float32(v)*a+float32(*px)*(1-a)+.5, 255))
			}
		}
	}
}

func length(x, y float32) float32 { return float32(math.Hypot(float64(x), float64(y))) }
