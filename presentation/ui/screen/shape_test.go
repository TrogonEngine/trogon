package screen

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// covered returns how much of a part of a picture has a color.
func covered(img *image.RGBA, r image.Rectangle, is func(c color.RGBA) bool) float64 {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if is(img.RGBAAt(x, y)) {
				n++
			}
		}
	}
	return float64(n) / float64(r.Dx()*r.Dy())
}

func TestShape(t *testing.T) {
	red := func(c color.RGBA) bool { return c.R > 200 && c.G < 60 && c.B < 60 }
	blue := func(c color.RGBA) bool { return c.B > 200 && c.R < 60 && c.G < 60 }
	value, turn := state.NewSignal(1.0), state.NewSignal(0.0)
	paint := state.NewSignal(widget.RGBA8(255, 0, 0, 255))
	_, win := show(t, Options{Data: Data{Values: map[string]any{"a.value": value, "a.turn": turn, "a.color": paint}}}, "a.screen", `Stack {
    Shape { path: "M0 0 H50 V100 H0 Z"; viewBox: [50, 100]; width: 100; color: a.color; value: a.value; from: bottom; low: 0.1; lowColor: "#0000ff"; anchor: topLeft }
    Shape { path: "M10 50 H90"; line: 20; flat: true; color: a.color; value: a.value; turn: a.turn; anchor: topRight }
}`)
	area := image.Rect(0, 0, 100, 200)   // twice as large as the viewBox
	line := image.Rect(310, 40, 390, 60) // along the path
	img := func() *image.RGBA { img, _ := win.Draw(); return img }
	if a, l := covered(img(), area, red), covered(img(), line, red); a < .99 || l < .99 {
		t.Errorf("all of it covers %v and %v", a, l)
	}
	if over := covered(img(), image.Rect(102, 0, 298, 300), red); over != 0 {
		t.Errorf("%v of what is beside it has its color", over)
	}

	value.Set(.25)
	low := image.Rect(0, 151, 100, 200)
	if a := covered(img(), area, red); a < .24 || a > .26 || covered(img(), low, red) < .99 {
		t.Errorf("a quarter covers %v, and %v of the bottom", a, covered(img(), low, red))
	}
	if l := covered(img(), image.Rect(310, 40, 329, 60), red); l < .99 || covered(img(), image.Rect(332, 40, 390, 60), red) != 0 {
		t.Errorf("a quarter of the line covers %v of it", l)
	}

	turn.Set(90) // now it goes down from the top
	if l := covered(img(), image.Rect(340, 11, 360, 29), red); l < .99 || covered(img(), image.Rect(340, 33, 360, 90), red) != 0 {
		t.Errorf("a turned line covers %v", l)
	}

	value.Set(.05)
	if covered(img(), area, red) != 0 || covered(img(), area, blue) < .04 {
		t.Error("a low value has the usual color")
	}
	value.Set(1)
	paint.Set(widget.RGBA8(0, 0, 255, 255))
	if covered(img(), area, blue) < .99 {
		t.Error("it does not follow its color")
	}
}

func TestShapeMistakes(t *testing.T) {
	for src, want := range map[string]string{
		`Shape { }`:                                     "a.screen:1:1: a Shape needs a path",
		`Shape { path: "M0 0 X" }`:                      "a.screen:1:15: ",
		`Shape { path: "L5 5 Z" }`:                      "a path begins with M",
		`Shape { path: "M0 0 L1e9 4" }`:                 "a number is too large",
		`Shape { path: "M0 0 H4"; viewBox: [100] }`:     "viewBox takes a width and a height",
		`Shape { path: "M0 0 H4"; viewBox: [0, 100] }`:  "viewBox takes a width and a height",
		`Shape { path: "M0 0 H4"; color: "nothing" }`:   "color",
		`Shape { path: "M0 0 H4"; from: "the middle" }`: "from",
	} {
		s := Open("a.screen", Options{Files: folder("a.screen", src)})
		if s.Err() == nil || !strings.Contains(s.Err().Error(), want) {
			t.Errorf("%s: got %v", src, s.Err())
		}
	}
}
