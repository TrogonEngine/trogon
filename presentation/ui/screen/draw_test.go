package screen

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/crosshair"
	"github.com/trogonengine/trogon/presentation/ui/core/gauge"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// dial is a widget that a program draws. It notes what it was drawn with.
type dial struct {
	drawn, sized int
	angle        float32
	shape        int
	color        widget.Color
	colored      bool
	near         bool
	marks        int
	names        []string
	label        string
	bounds       geometry.Rect
	time         time.Duration
	moves        bool
}

func (d *dial) library() *Library {
	l := NewLibrary()
	l.Register(Type{
		Name: "Dial", Doc: "Shows a direction.", Example: `Dial { angle: 0 }`,
		Props: []Prop{
			{Name: "angle", Kind: KindNumber, Live: true, Doc: "In degrees."},
			{Name: "shape", Kind: KindChoice, Choices: []string{"strip", "ring"}, Doc: "The default is strip."},
			{Name: "color", Kind: KindColor, Live: true, Doc: "The default is white."},
			{Name: "near", Kind: KindBool, Live: true}, {Name: "marks", Kind: KindItems, Live: true},
			{Name: "names", Kind: KindTexts, Live: true}, {Name: "label", Kind: KindText, Live: true},
			{Name: "side", Kind: KindNumber, Live: true},
		},
		Size: func(a *Args) geometry.Size {
			d.sized++
			side := a.Number("side", 40)
			if side < 0 {
				a.Failf("side", "side cannot be less than 0")
			}
			if a.Choice("shape", 0) == 1 {
				return geometry.Sz(side, side)
			}
			return geometry.Sz(100, 20)
		},
		Draw: func(p *Painting) {
			d.drawn++
			d.angle, d.shape, d.near, d.bounds = p.Number("angle", 0), p.Choice("shape", 0), p.Bool("near", false), p.Bounds
			d.color, d.colored = p.Color("color")
			d.marks, d.names, d.label = len(p.LiveItems("marks").Get()), p.LiveTexts("names").Get(), p.LiveText("label", -1).Get()
			if d.moves {
				d.time = p.Time()
			}
			c := d.color
			if !d.colored {
				c = widget.ColorWhite
			}
			p.Canvas.DrawRect(p.Bounds.Expand(50), c) // too large
		},
	})
	return l
}

func show(t *testing.T, o Options, files ...string) (*Screen, *offscreen.Window) {
	t.Helper()
	o.Files = folder(files...)
	s := Open(files[0], o)
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	win := offscreen.NewWindow(s)
	t.Cleanup(win.Close)
	win.Resize(400, 300, 1)
	win.Draw()
	return s, win
}

// A drawn widget follows its values, and asks for a layout only if its size
// changes.
func TestDrawFollows(t *testing.T) {
	d := &dial{}
	lib := d.library()
	angle, near, side := state.NewSignal(float32(10)), state.NewSignal(false), state.NewSignal(30)
	marks, names, label := state.NewSignal(Items{{}, {}}), state.NewSignal([]string{"N"}), state.NewSignal("Compass")
	color := state.NewSignal(widget.ColorRed)
	values := map[string]any{"angle": angle, "near": near, "marks": marks, "names": names, "label": label, "color": color, "side": side}
	for name, v := range values {
		values["p."+name] = v
	}
	s, win := show(t, Options{Library: lib, Data: Data{Values: values}}, "a.screen", `Stack {
		Dial { id: dial; angle: p.angle; shape: ring; near: p.near; marks: p.marks; names: p.names; label: p.label; color: p.color; side: p.side }
	}`)
	if d.angle != 10 || d.shape != 1 || d.near || d.marks != 2 || d.names[0] != "N" || d.label != "Compass" || d.color != widget.ColorRed || d.bounds.Size() != geometry.Sz(30, 30) {
		t.Fatalf("drawn with %+v", d)
	}
	img, _ := win.Draw()
	if img.RGBAAt(29, 29).R != 255 || img.RGBAAt(31, 10).A != 0 || img.RGBAAt(10, 31).A != 0 {
		t.Error("it paints outside of its bounds")
	}

	before := d.drawn
	if _, changed := win.Draw(); changed || d.drawn != before {
		t.Error("it is drawn although nothing has changed")
	}
	for name, change := range map[string]func(){
		"angle": func() { angle.Set(20) }, "near": func() { near.Set(true) }, "marks": func() { marks.Set(nil) },
		"names": func() { names.Set([]string{"E", "W"}) }, "label": func() { label.Set("Map") }, "color": func() { color.Set(widget.ColorBlue) },
	} {
		change()
		before = d.drawn
		d.sized = 0
		if _, changed := win.Draw(); !changed || d.drawn == before {
			t.Errorf("it is not drawn after a change of %s", name)
		}
		if d.sized != 1 { // before the layout, which would ask again
			t.Errorf("a change of %s makes a layout", name)
		}
	}
	if d.angle != 20 || !d.near || d.marks != 0 || len(d.names) != 2 || d.label != "Map" || d.color != widget.ColorBlue {
		t.Errorf("drawn with %+v", d)
	}
	side.Set(50)
	win.Draw()
	if d.bounds.Size() != geometry.Sz(50, 50) {
		t.Errorf("the new size is %v", d.bounds.Size())
	}

	w := s.Widget("dial").(a11y.Accessible)
	if w.AccessibilityRole() != a11y.RoleImage || w.AccessibilityLabel() != "Map" || w.AccessibilityState().Hidden {
		t.Error("it is not described")
	}
	win.SetRoot(NewLibrary().Type("Spacer").New(&Args{}))
	before = d.drawn
	angle.Set(99)
	win.Draw()
	if d.drawn != before {
		t.Error("it is drawn after it was removed")
	}
}

// In a Hud, the user changes a drawn widget like the others.
func TestDrawInHud(t *testing.T) {
	d, parts := &dial{}, state.NewSignal(Parts{})
	s, win := show(t, Options{Library: d.library(), Data: Data{Parts: parts}},
		"a.screen", `Hud { Form { id: dial; anchor: topLeft } }`, "Form.screen", `Column { Dial { color: "#0f0" } }`)
	p := s.View().Parts()[0]
	if len(p.Shapes) != 2 || p.File.Shape != "strip" || !p.Colored {
		t.Fatalf("the part is %+v", p)
	}
	if d.shape != 0 || d.color != widget.ColorGreen || d.bounds.Size() != geometry.Sz(100, 20) {
		t.Fatalf("drawn with %+v", d)
	}
	at := func() geometry.Rect {
		return p.Widget.(interface{ ScreenBounds() geometry.Rect }).ScreenBounds()
	}
	parts.Set(Parts{"dial": {Shape: "ring", Color: "#0000ff", Scale: 2, Anchor: "bottomRight", Opacity: .5}})
	img, _ := win.Draw()
	if d.shape != 1 || d.color != widget.ColorBlue || at() != geometry.NewRect(320, 220, 80, 80) {
		t.Errorf("at %v with %+v", at(), d)
	}
	if c := img.RGBAAt(350, 250); c.A < 126 || c.A > 130 || c.B != c.A || c.G != 0 {
		t.Errorf("its picture is %v", c)
	}
	parts.Set(Parts{"dial": {Shape: "no such shape", Color: "blue"}})
	win.Draw()
	if d.shape != 0 || d.color != widget.ColorGreen {
		t.Errorf("a wrong choice draws %+v", d)
	}
	parts.Set(Parts{"dial": {Show: ShowNever}})
	before := d.drawn
	win.Draw()
	if d.drawn != before {
		t.Error("it is drawn although it is hidden")
	}
	parts.Set(nil)
	win.Draw()
	if d.drawn == before {
		t.Error("it does not come back")
	}

	// One that has no color in the file gets that of the user.
	d = &dial{}
	_, win = show(t, Options{Library: d.library(), Data: Data{Parts: parts}}, "a.screen", `Hud { Dial { id: dial } }`)
	if d.colored {
		t.Errorf("without a color it has %v", d.color)
	}
	parts.Set(Parts{"dial": {Color: "#ff0000"}})
	win.Draw()
	if d.color != widget.ColorRed {
		t.Errorf("the user's color is %v", d.color)
	}
	// Outside of a Hud, and without an id, nothing is the user's.
	d = &dial{}
	show(t, Options{Library: d.library(), Data: Data{Parts: parts}}, "a.screen", `Column { Dial { id: dial }; Hud { Dial { } } }`)
	if d.colored {
		t.Error("it has the color of a part that it is not in")
	}
}

// A drawing that asks for the time is drawn in each frame, until it does not.
func TestDrawTime(t *testing.T) {
	now, d := time.Unix(1000, 0), &dial{moves: true}
	s := Open("a.screen", Options{Library: d.library(), Files: folder("a.screen", `Column { Dial { } }`)})
	win := offscreen.NewWindow(s, app.WithClock(func() time.Time { return now }))
	defer win.Close()
	win.Draw()
	for i := range 3 {
		if want := time.Duration(i) * time.Second; d.time != want {
			t.Errorf("the time is %v, want %v", d.time, want)
		}
		now = now.Add(time.Second)
		deadline := time.Now().Add(5 * time.Second) // the window paces its frames
		for !win.Changed() && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		win.Draw()
	}
	d.moves = false
	win.RequestRedraw()
	win.Draw()
	before := d.drawn
	win.Draw()
	win.Draw()
	if d.drawn > before+2 {
		t.Error("it is drawn on")
	}
}

func TestDrawMistakes(t *testing.T) {
	d := &dial{}
	lib := d.library()
	for src, want := range map[string]string{
		`Column { Dial { side: -1 } }`:      "a.screen:1:23: side cannot be less than 0",
		`Dial { shape: round }`:             "shape takes one of strip, ring",
		`Dial { Text { text: "a" } }`:       "cannot have widgets inside",
		`Dial { angel: 3 }`:                 "did you mean angle",
		`Dial { angle: "north" }`:           "angle takes a number",
		`Text { text: "a"; Dial { } }`:      "takes only effects",
		`Dial { marks: 3; angle: p.north }`: "there is no value p.north",
	} {
		_, err := Load("a.screen", Options{Library: lib, Files: folder("a.screen", src)})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %s", src, err, want)
		}
	}
	if d.drawn != 0 {
		t.Error("loading draws")
	}
	if !strings.Contains(lib.Reference(), "## Dial") {
		t.Error("the reference lacks it")
	}
	draw := func(*Painting) {}
	for _, bad := range []Type{
		{Name: "A", Draw: draw, New: func(*Args) widget.Widget { return nil }}, {Name: "A", Draw: draw, Children: OneChild},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%+v registers", bad)
				}
			}()
			lib.Register(bad)
		}()
	}
}

// Sizes that make no sense take no space, and the file wins over the type.
func TestDrawSize(t *testing.T) {
	var bounds geometry.Rect
	for _, tt := range []struct {
		size func(*Args) geometry.Size
		file string
		want geometry.Size
	}{
		{nil, `Own { }`, geometry.Sz(64, 64)},
		{nil, `Own { width: 10; height: fill }`, geometry.Sz(10, 300)},
		{func(*Args) geometry.Size { return geometry.Sz(5, 900) }, `Own { }`, geometry.Sz(5, 900)},
		{func(*Args) geometry.Size { return geometry.Sz(float32(math.NaN()), 20) }, `Own { }`, geometry.Size{}},
		{func(*Args) geometry.Size { return geometry.Sz(20, float32(math.Inf(1))) }, `Own { }`, geometry.Size{}},
	} {
		lib := NewLibrary()
		lib.Register(Type{Name: "Own", Size: tt.size, Draw: func(p *Painting) { bounds = p.Bounds }})
		bounds = geometry.Rect{}
		show(t, Options{Library: lib}, "a.screen", `Stack { `+tt.file+` }`)
		if bounds.Size() != tt.want {
			t.Errorf("%s is %v, want %v", tt.file, bounds.Size(), tt.want)
		}
	}
}

// Rows of a List draw their own item, and the choice of the user.
func TestDrawInList(t *testing.T) {
	var got []string
	lib := NewLibrary()
	lib.Register(Type{Name: "Pip", Props: []Prop{{Name: "n", Kind: KindNumber, Live: true}, {Name: "color", Kind: KindColor}},
		Draw: func(p *Painting) {
			c, _ := p.Color("color")
			got = append(got, fmt.Sprint(p.Number("n", 0), c.G))
		}})
	parts := state.NewSignal(Parts{"list": {Color: "#00ff00"}})
	_, win := show(t, Options{Library: lib, Data: Data{Parts: parts, Values: map[string]any{"pips": Items{{"n": 1}, {"n": 2}}}}},
		"a.screen", `Hud { List { id: list; items: pips; Pip { n: item.n; color: "#f00" } } }`)
	if strings.Join(got, ",") != "1 1,2 1" {
		t.Errorf("drawn %v", got)
	}
	got = nil
	parts.Set(nil)
	win.Draw()
	if strings.Join(got, ",") != "1 0,2 0" {
		t.Errorf("drawn %v", got)
	}
}

type notes struct {
	gauge     gauge.PaintState
	crosshair crosshair.PaintState
}

func (n *notes) PaintGauge(_ widget.Canvas, s gauge.PaintState) { n.gauge = s }
func (n *notes) PaintCrosshair(c widget.Canvas, s crosshair.PaintState) {
	n.crosshair = s
	crosshair.DefaultPainter{}.PaintCrosshair(c, s)
}

// The look draws the gauges and crosshairs, with what the user has chosen.
func TestHudPainters(t *testing.T) {
	n, look := &notes{}, DefaultLook()
	look.Gauge, look.Crosshair = n, n
	value, parts := state.NewSignal(.5), state.NewSignal(Parts{"hp": {Shape: "arc", Color: "#00ff00"}, "aim": {Shape: "tee"}})
	_, win := show(t, Options{Look: look, Data: Data{Parts: parts, Values: map[string]any{"hp": value, "p.hp": value}}}, "a.screen", `Hud {
		Gauge { id: hp; value: p.hp; segments: 4; thickness: 8; low: 0.2; lowColor: "#f00" }
		Crosshair { id: aim; spread: 3; gap: 4; anchor: center }
	}`)
	want := gauge.PaintState{Value: .5, Shape: gauge.Arc, Bounds: n.gauge.Bounds, Thickness: 8, Segments: 4, Color: widget.ColorGreen, Track: look.Colors["surfaceVariant"]}
	if n.gauge != want || n.gauge.Bounds.Size() != geometry.Sz(72, 72) {
		t.Errorf("the gauge is %+v, want %+v", n.gauge, want)
	}
	if c := n.crosshair; c.Shape != crosshair.Tee || c.Open != 7 || c.Color != widget.ColorWhite || c.Bounds.IsEmpty() {
		t.Errorf("the crosshair is %+v", c)
	}
	value.Set(.1)
	win.Draw()
	if !n.gauge.Low || n.gauge.Color != widget.ColorRed {
		t.Errorf("a low value is %+v", n.gauge)
	}
}

// A widget of the program that New makes can be a part of a Hud too.
func TestPartOfNew(t *testing.T) {
	lib := NewLibrary()
	var shape state.ReadonlySignal[int]
	var color state.ReadonlySignal[widget.Color]
	lib.Register(Type{Name: "Own", Props: []Prop{{Name: "form", Kind: KindChoice, Choices: []string{"a", "b"}}, {Name: "tint", Kind: KindColor}},
		New: func(a *Args) widget.Widget {
			shape, color = a.PartShape("form"), a.PartColor("tint", widget.ColorRed)
			return gauge.New()
		}})
	parts := state.NewSignal(Parts{})
	v := load(t, Options{Library: lib, Data: Data{Parts: parts}}, "a.screen", `Hud { Own { id: own } }`)
	if p := v.Parts()[0]; !p.Colored || len(p.Shapes) != 2 || shape.Get() != 0 || color.Get() != widget.ColorRed {
		t.Errorf("the part is %+v", p)
	}
	parts.Set(Parts{"own": {Shape: "b", Color: "#00ff00"}})
	if shape.Get() != 1 || color.Get() != widget.ColorGreen {
		t.Errorf("the user has %v and %v", shape.Get(), color.Get())
	}
}
