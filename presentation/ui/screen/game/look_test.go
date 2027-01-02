package game

import (
	"image"
	"math"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// The colors of the style "trogon".
var (
	night, deep, cream = widget.Hex(0x061B2A), widget.Hex(0x0B3450), widget.Hex(0xFFF3D9)
	amber, flame, mint = widget.Hex(0xFFCA3A), widget.Hex(0xFF5A36), widget.Hex(0x3CE7BD)
)

const plateAlpha = .78

func contrast(a, b widget.Color) float64 {
	light := func(c widget.Color) float64 {
		line := func(v float32) float64 {
			if v <= .04045 {
				return float64(v) / 12.92
			}
			return math.Pow((float64(v)+.055)/1.055, 2.4)
		}
		return .2126*line(c.R) + .7152*line(c.G) + .0722*line(c.B)
	}
	x, y := light(a), light(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

// What stands on a plate can be read, also over a white scene.
func TestLookContrast(t *testing.T) {
	bright := widget.ColorWhite.Lerp(night, plateAlpha)
	for name, v := range map[string]struct {
		a, b widget.Color
		want float64
	}{
		"text on a panel": {cream, night, 7}, "text on a raised one": {cream, deep, 7}, "text on a plate over white": {cream, bright, 4.5},
		"text on the focus": {night, amber, 7}, "text on a filled button": {night, cream, 7}, "the focus": {amber, deep, 3},
		"a low value": {flame, deep, 3}, "a speaker over white": {mint, bright, 4.5},
	} {
		if c := contrast(v.a, v.b); c < v.want {
			t.Errorf("%s has a contrast of %.1f, want %.1f", name, c, v.want)
		}
	}
}

func is(img *image.RGBA, at geometry.Point, want widget.Color) bool {
	c := img.RGBAAt(int(at.X), int(at.Y))
	near := func(a uint8, b float32) bool { return math.Abs(float64(a)-255*float64(b)) < 6 }
	return near(c.R, want.R) && near(c.G, want.G) && near(c.B, want.B)
}

// Each control has the color of the focus when it has it, and only then.
func TestLookFocus(t *testing.T) {
	w := start(t)
	on := state.NewSignal(true)
	w.o.Data.Values["on"] = on
	w.o.Files = Files(fstest.MapFS{"all.screen": {Data: []byte(`Column {
    style: panel
    anchor: center
    Button { id: filled; text: "Filled" }
    Button { id: tonal; text: "Tonal"; variant: tonal }
    Button { id: outlined; text: "Outlined"; variant: outlined }
    Button { id: text; text: "Text"; variant: text }
    Checkbox { id: check; text: "Check"; checked: on }
    Slider { id: slider; value: sound.music; width: 200 }
    Button { id: off; text: "Off"; enabled: false }
}`)}})
	if err := w.Open("all"); err != nil {
		t.Fatal(err)
	}
	at := func(id string) geometry.Point {
		b, ok := w.Screen("all").View().Widget(id).(interface{ ScreenBounds() geometry.Rect })
		if !ok {
			t.Fatalf("there is no %s", id)
		}
		r := b.ScreenBounds()
		switch id {
		case "check":
			return geometry.Pt(r.Min.X+3, r.Center().Y+6)
		case "slider":
			return geometry.Pt(r.Min.X+40, r.Center().Y)
		}
		return geometry.Pt(r.Min.X+6, r.Center().Y)
	}
	ids := []string{"filled", "tonal", "outlined", "text", "check", "slider"}
	for _, focused := range ids {
		if !w.Focus(focused) {
			t.Fatalf("%s does not take the focus", focused)
		}
		img, _ := w.Image()
		for _, id := range ids {
			if is(img, at(id), amber) != (id == focused) {
				t.Errorf("with the focus on %s, %s is %v", focused, id, img.RGBAAt(int(at(id).X), int(at(id).Y)))
			}
		}
	}
	if img, _ := w.Image(); !is(img, at("filled"), cream) || is(img, at("off"), cream) {
		t.Error("the main button does not stand out, or one that is off does")
	}
	w.shot(t, "look")
}

// Both ends of a gauge show: the value, the rest and the plate around them.
func TestLookGauge(t *testing.T) {
	w := start(t)
	w.o.Files = Files(fstest.MapFS{"gauges.screen": {Data: []byte(`Stack {
    Gauge { value: 0.5; color: onSurface; length: 100; thickness: 10; x: 10; y: 10 }
    Gauge { value: 0.5; color: onSurface; shape: column; length: 100; thickness: 10; x: 10; y: 40 }
    Gauge { value: 0.5; color: onSurface; shape: circle; diameter: 100; thickness: 10; x: 150; y: 10 }
    Gauge { value: 0.2; low: 0.25; color: onSurface; length: 100; thickness: 10; segments: 4; x: 300; y: 10 }
    Gauge { value: 0.5; color: onSurface; shape: arc; diameter: 100; thickness: 10; segments: 3; x: 300; y: 40 }
    Gauge { value: 0.5; color: onSurface; length: 20; thickness: 10; segments: 50; x: 450; y: 10 }
}`)}})
	if err := w.Show("gauges"); err != nil {
		t.Fatal(err)
	}
	img, _ := w.Image()
	for _, p := range []struct {
		x, y float32
		want widget.Color
	}{
		{30, 15, cream}, {90, 15, deep}, {15, 120, cream}, {15, 60, deep}, {245, 60, cream}, {155, 60, deep},
		{310, 15, flame}, {380, 15, deep}, {305, 90, cream}, {395, 90, deep}, {455, 15, cream}, {466, 15, deep},
	} {
		if !is(img, geometry.Pt(p.x, p.y), p.want) {
			t.Errorf("at %v, %v it is %v", p.x, p.y, img.RGBAAt(int(p.x), int(p.y)))
		}
	}
	if a := img.RGBAAt(60, 10).A; a < 190 || a > 205 {
		t.Errorf("the plate has the alpha %d", a)
	}
}

// The menu works with the look of another theme.
func TestFormWithAnotherLook(t *testing.T) {
	files := Files(nil)
	for _, l := range []*screen.Look{Look(), screen.DefaultLook()} {
		u := New(Options{Options: screen.Options{Look: l, Files: files}})
		if err := u.Open("HudMenu"); err != nil {
			t.Error(err)
		}
		u.Image()
		u.CloseAll()
	}
}

func TestChoiceFocus(t *testing.T) {
	w := start(t)
	w.o.Files = Files(fstest.MapFS{"choices.screen": {Data: []byte(`Column {
		ListView { id: rows; items: ["A","B"]; selected: 0; width: 240; height: 80 }
		GridView { id: tiles; items: ["A","B"]; selected: 0; width: 240; height: 80 }
	}`)}})
	if err := w.Open("choices"); err != nil {
		t.Fatal(err)
	}
	ids := []string{"rows", "tiles"}
	for _, focused := range ids {
		if !w.Focus(focused) {
			t.Fatal(focused)
		}
		img, _ := w.Image()
		for _, id := range ids {
			b := w.Screen("choices").View().Widget(id).(interface{ ScreenBounds() geometry.Rect }).ScreenBounds()
			pt := b.Min.Add(geometry.Pt(1, 18))
			want := mint
			if id == focused {
				want = amber
			}
			if !is(img, pt, want) {
				t.Errorf("focus %s, %s at %v has %v, want %v", focused, id, pt, img.RGBAAt(int(pt.X), int(pt.Y)), want)
			}
		}
	}
}
