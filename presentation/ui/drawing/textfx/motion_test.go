package textfx

import (
	"bytes"
	"image"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// sizes are far enough to see a motion.
var motionSizes = map[Motion]float32{
	Swing: 20, Nod: 35, Flip: 360, Breathe: 20, Ripple: 30, Grow: 40, Shrink: 50, Bloom: 90, Jelly: 40,
	Explode: 30, Shake: 4, Jitter: 2, Float: 5,
}

func motions() []look {
	var all []look
	for m := Wave; m <= Flip; m++ {
		for _, every := range []time.Duration{0, 2 * time.Second} {
			for _, speed := range []float32{1, -1} {
				all = append(all, look{
					name: m.String(), text: "Sage Rx", size: 56,
					effects: []Effect{Move{Motion: m, Size: or(motionSizes[m], 8), Speed: speed, Every: every}},
				})
			}
		}
	}
	return all
}

func (m Motion) String() string {
	return [...]string{"wave", "shake", "swing", "bounce", "breathe", "nod", "jitter", "ripple", "grow", "shrink",
		"explode", "bloom", "jelly", "float", "flip"}[m]
}

// Text that moves now and then is at its place before and after.
func TestMotionRests(t *testing.T) {
	text := textOf(t, "Sage", 40, 1)
	plain, plainAt := paint(t, text, 0, Fill{})
	same := func(img *image.RGBA, at image.Point) bool {
		return img != nil && bytes.Equal(inside(img, at, plain.Rect.Add(plainAt)).Pix, plain.Pix)
	}
	var r Renderer
	for _, l := range motions() {
		m := l.effects[0].(Move)
		if m.Every == 0 {
			continue
		}
		moved := 0
		for now := time.Duration(0); now < 2*m.Every; now += 100 * time.Millisecond {
			img, at := r.Draw(text, l.effects, now)
			rest := same(img, at)
			if when := now % m.Every; !rest && (when == 0 || when >= 1900*time.Millisecond) {
				t.Errorf("%s at speed %g does not rest at %v", l.name, m.Speed, now)
			}
			if !rest {
				moved++
			}
		}
		if moved < 10 {
			t.Errorf("%s at speed %g moves in %d pictures", l.name, m.Speed, moved)
		}
	}
}

// inside returns the part r of a picture that stands at a place.
func inside(img *image.RGBA, at image.Point, r image.Rectangle) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := range r.Dy() {
		for x := range r.Dx() {
			out.SetRGBA(x, y, img.RGBAAt(r.Min.X+x-at.X, r.Min.Y+y-at.Y))
		}
	}
	return out
}

// Reach has room for everything: a picture with more room shows no more.
func TestNothingIsCut(t *testing.T) {
	room := Func{Reach: 70, Color: func(Pixel) widget.Color { return widget.Color{} }}
	entrances := func() (all []look) {
		for e := Fade; e <= Swirl; e++ {
			for _, amount := range []float32{0.2, 0.45, 0.8} {
				all = append(all, look{name: "entrance", text: "Sage Rx", size: 56, effects: []Effect{Reveal{e, amount, 2}}})
			}
		}
		return all
	}
	for _, l := range append(append(motions(), entrances()...), singles()...) {
		text := textOf(t, l.text, l.size/3, 1)
		area := areaOf(l.effects, text.Size, 1)
		var r Renderer
		for i := range 6 {
			img, at := r.Draw(text, append(append([]Effect(nil), l.effects...), room), time.Duration(i)*190*time.Millisecond)
			if img == nil {
				continue
			}
			out := 0
			for y := range img.Rect.Dy() {
				for x := range img.Rect.Dx() {
					if !image.Pt(x, y).Add(at).In(area) && img.RGBAAt(x, y).A > 6 {
						out++
					}
				}
			}
			if out > 0 {
				t.Errorf("%s %+v, picture %d: %d pixels are out of reach", l.name, l.effects, i, out)
				break
			}
		}
	}
}

func TestRough(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	draw := func(e Rough, now time.Duration) []uint8 {
		img, at := paint(t, text, now, Fill{}, e)
		return inside(img, at, image.Rect(0, 0, 100, 80)).Pix
	}
	// Columns of the box that the edge is in at the left, over all rows.
	stray := func(pix []uint8) (first, last int) {
		first = 100
		for y := 25; y < 55; y++ {
			for x := range 100 {
				if pix[y*400+4*x+3] >= 128 {
					first, last = min(first, x), max(last, x)
					break
				}
			}
		}
		return first, last
	}
	plain := draw(Rough{Size: -1}, 0)
	if first, last := stray(plain); first != 30 || last != 30 {
		t.Fatalf("without a size the edge is from %d to %d", first, last)
	}
	rough := draw(Rough{Size: 4, Scale: 6}, 0)
	if first, last := stray(rough); first < 26 || last > 34 || last-first < 2 {
		t.Errorf("the edge is from %d to %d", first, last)
	}
	if !bytes.Equal(rough, draw(Rough{Size: 4, Scale: 6}, time.Minute)) {
		t.Error("changes without a speed")
	}
	if bytes.Equal(rough, draw(Rough{Size: 4, Scale: 6, Seed: 1}, 0)) {
		t.Error("the seed does not matter")
	}
	moving := Rough{Size: 4, Scale: 6, Speed: 4}
	if !bytes.Equal(draw(moving, 10*time.Millisecond), draw(moving, 240*time.Millisecond)) || bytes.Equal(draw(moving, 0), draw(moving, 260*time.Millisecond)) {
		t.Error("is not drawn anew four times per second")
	}
}
