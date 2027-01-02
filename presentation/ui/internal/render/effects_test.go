package render

import (
	"image"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/canvas/scene"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// countingEngine notes what it is asked to paint.
type countingEngine struct {
	calls  int
	colors []widget.Color
	texts  []*textfx.Text
}

func (e *countingEngine) Draw(t *textfx.Text, _ []textfx.Effect, _ time.Duration) (*image.RGBA, image.Point) {
	e.calls++
	e.colors = append(e.colors, t.Color)
	if !slices.Contains(e.texts, t) {
		e.texts = append(e.texts, t)
	}
	return image.NewRGBA(image.Rect(0, 0, 4, 4)), image.Point{}
}

func countEngine(t *testing.T) *countingEngine {
	e := &countingEngine{}
	old, oldReach := NewEffectRenderer, EffectsReach
	t.Cleanup(func() { NewEffectRenderer, EffectsReach = old, oldReach })
	NewEffectRenderer = func() EffectRenderer { return e }
	EffectsReach = func([]textfx.Effect, geometry.Size) geometry.Insets { return geometry.InsetsLTRB(1, 2, 3, 4) }
	return e
}

func TestEffectPainter_PaintsOnlyWhatChanged(t *testing.T) {
	e := countEngine(t)
	var p EffectPainter
	style := widget.TextStyle{FontSize: 20, Color: widget.ColorBlack}
	shader := func(textfx.Pixel) widget.Color { return widget.ColorRed }
	fill := []textfx.Effect{textfx.Fill{Paint: textfx.Solid(widget.ColorRed)}}
	own := []textfx.Effect{textfx.Func{Color: shader}}
	for i, tt := range []struct {
		text    string
		x       float32
		color   widget.Color
		effects []textfx.Effect
		paints  int
	}{
		{"a", 2, widget.ColorBlack, fill, 1},
		{"a", 2, widget.ColorBlack, fill, 0},
		{"a", 2, widget.ColorBlack, []textfx.Effect{textfx.Fill{Paint: textfx.Solid(widget.ColorRed)}}, 0}, // equal
		{"a", 4, widget.ColorBlack, fill, 0}, // the same pixels somewhere else
		{"a", 3, widget.ColorBlack, fill, 1}, // half a pixel further
		{"a", 2, widget.ColorBlack, fill, 0}, // and back
		{"a", 2, widget.ColorWhite, fill, 1},
		{"a", 2, widget.ColorWhite, append(fill, textfx.Outline{Width: 1}), 1},
		{"b", 2, widget.ColorWhite, fill, 1},
		{"a", 2, widget.ColorWhite, fill, 1}, // was forgotten with the other text
		{"a", 2, widget.ColorWhite, own, 1},
		{"a", 2, widget.ColorWhite, own, 0},
		{"a", 2, widget.ColorWhite, []textfx.Effect{textfx.Func{Color: shader}}, 1}, // could be another function
	} {
		c := NewSceneCanvas(scene.NewScene(), 100, 100)
		c.SetDeviceScale(1.5)
		box := geometry.NewRect(tt.x, 0, 50, 30)
		before := e.calls
		style.Color = tt.color
		if ok, animated := p.Draw(widget.NewContext(), c, box, []TextLine{{tt.text, box}}, style, tt.effects, TextSettings{}); !ok || animated {
			t.Fatalf("step %d: drawn %v, animated %v", i, ok, animated)
		}
		if got := e.calls - before; got != tt.paints {
			t.Errorf("step %d: painted %d times, want %d", i, got, tt.paints)
		}
		if e.colors[len(e.colors)-1] != tt.color {
			t.Errorf("step %d: the text has the color %v", i, e.colors[len(e.colors)-1])
		}
		if len(c.Scene().Images()) != 1 {
			t.Errorf("step %d: nothing was drawn", i)
		}
	}
	if got, want := p.Overflow(nil, geometry.Sz(1, 1)), geometry.InsetsLTRB(2, 3, 4, 5); got != want {
		t.Errorf("it painted %v outside, want %v", got, want)
	}
	p.Plain()
	if got := p.Overflow(nil, geometry.Sz(1, 1)); !got.IsZero() {
		t.Errorf("a plain text reaches %v outside", got)
	}
}

// A text out of view is neither painted nor animated.
func TestEffectPainter_OutOfView(t *testing.T) {
	e := countEngine(t)
	old := EffectsAnimated
	t.Cleanup(func() { EffectsAnimated = old })
	EffectsAnimated = func([]textfx.Effect) bool { return true }
	var p EffectPainter
	for x, want := range map[float32]bool{0: true, 104: false, -60: false, 100.5: true} {
		box := geometry.NewRect(x, 0, 50, 30)
		c := NewSceneCanvas(scene.NewScene(), 100, 100)
		before := e.calls
		ok, animated := p.Draw(widget.NewContext(), c, box, []TextLine{{"a", box}}, widget.TextStyle{FontSize: 20}, []textfx.Effect{textfx.Fill{}}, TextSettings{})
		if !ok || animated != want || e.calls != before && !want {
			t.Errorf("at %v: animated %v, painted %v, want %v", x, animated, e.calls != before, want)
		}
	}
}

// A list that is changed in place is painted again.
func TestEffectPainter_ChangedInPlace(t *testing.T) {
	e := countEngine(t)
	var p EffectPainter
	fill := &textfx.Fill{Paint: textfx.Paint{Colors: []widget.Color{widget.ColorRed, widget.ColorBlue}, Stops: []float32{0, 1}}}
	effects := []textfx.Effect{fill, textfx.Glow{Paint: textfx.Solid(widget.ColorRed)}, textfx.Bevel{Mirror: textfx.Solid(widget.ColorRed)}}
	draw := func() bool {
		before := e.calls
		box := geometry.NewRect(0, 0, 50, 30)
		p.Draw(nil, NewSceneCanvas(scene.NewScene(), 100, 100), box, []TextLine{{"a", box}}, widget.TextStyle{FontSize: 20}, effects, TextSettings{})
		return e.calls != before
	}
	draw()
	for name, change := range map[string]func(){
		"color":       func() { fill.Paint.Colors[0] = widget.ColorGreen },
		"stop":        func() { fill.Paint.Stops[0] = .5 },
		"pointer":     func() { fill.Paint.Angle = 90 },
		"mirror":      func() { effects[2].(textfx.Bevel).Mirror.Colors[0] = widget.ColorGreen },
		"other value": func() { effects[1].(textfx.Glow).Paint.Colors[0] = widget.ColorGreen },
	} {
		if draw() {
			t.Errorf("before %s: painted again for nothing", name)
		}
		change()
		if !draw() {
			t.Errorf("%s: not painted again", name)
		}
	}
}

func TestEffectPainter_PlainFrees(t *testing.T) {
	countEngine(t)
	var p EffectPainter
	box := geometry.NewRect(0, 0, 50, 30)
	p.Draw(nil, NewSceneCanvas(scene.NewScene(), 100, 100), box, []TextLine{{"a", box}}, widget.TextStyle{FontSize: 20}, []textfx.Effect{textfx.Fill{}}, TextSettings{})
	p.Plain()
	if len(p.kept) != 0 {
		t.Error("pictures are kept for a text without effects")
	}
}

// What is not left to a plain text must fit into a picture of the engine.
func TestEffectPainter_LargeText(t *testing.T) {
	effects := []textfx.Effect{textfx.Fill{}}
	for _, tt := range []struct {
		lines int
		step  float32
		ok    bool
	}{{2, 4000, true}, {2, 8160, true}, {2, 8300, false}, {100, 100, false}} {
		var p EffectPainter
		lines := make([]TextLine, tt.lines)
		for i := range lines {
			lines[i] = TextLine{"H", geometry.NewRect(0, float32(i)*tt.step, 50, 30)}
		}
		bounds := geometry.NewRect(0, 0, 50, float32(tt.lines-1)*tt.step+30)
		s := scene.NewScene()
		ok, _ := p.Draw(nil, NewSceneCanvas(s, 100, 20000), bounds, lines, widget.TextStyle{FontSize: 20, Color: widget.ColorBlack}, effects, TextSettings{})
		if ok != tt.ok {
			t.Fatalf("%v: drawn %v", tt, ok)
		}
		if !ok {
			continue
		}
		if got := s.Images()[0].Height; float32(got) < tt.step {
			t.Errorf("%v: the picture is %d high", tt, got)
		}
	}
}

func TestPlainColor(t *testing.T) {
	red, blue := textfx.Fill{Paint: textfx.Solid(widget.ColorRed)}, &textfx.Fill{Paint: textfx.Solid(widget.ColorBlue)}
	for _, tt := range []struct {
		effects []textfx.Effect
		want    widget.Color
	}{
		{nil, widget.ColorBlack},
		{[]textfx.Effect{textfx.Outline{Paint: textfx.Solid(widget.ColorRed)}}, widget.ColorBlack},
		{[]textfx.Effect{red, textfx.Outline{}}, widget.ColorRed},
		{[]textfx.Effect{red, blue, nil}, widget.ColorBlue},
		{[]textfx.Effect{red, textfx.Fill{}}, widget.ColorBlack},
	} {
		if got := PlainColor(tt.effects, widget.ColorBlack); got != tt.want {
			t.Errorf("%v: got %v, want %v", tt.effects, got, tt.want)
		}
	}
}

func TestStraightAlpha(t *testing.T) {
	opaque := []byte{10, 20, 30, 255, 0, 0, 0, 0}
	if got := straightAlpha(opaque); &got[0] != &opaque[0] {
		t.Error("opaque pixels are copied")
	}
	if got := straightAlpha([]byte{10, 20, 30, 255, 64, 0, 32, 128}); !slices.Equal(got, []byte{10, 20, 30, 255, 128, 0, 64, 128}) {
		t.Errorf("got %v", got)
	}
}

func TestEffectPainter_Settings(t *testing.T) {
	e := countEngine(t)
	oldAnimated := EffectsAnimated
	t.Cleanup(func() { EffectsAnimated = oldAnimated })
	EffectsAnimated = func(fx []textfx.Effect) bool { return len(fx) > 0 }
	var p EffectPainter
	fill := []textfx.Effect{textfx.Fill{Paint: textfx.Solid(widget.ColorRed)}}
	for i, tt := range []struct {
		effects  []textfx.Effect
		settings TextSettings
		drawn    bool
		color    widget.Color
	}{
		{nil, TextSettings{}, false, widget.ColorBlack},
		{fill, TextSettings{}, true, widget.ColorBlack},
		{fill, TextSettings{Antialias: textfx.High}, true, widget.ColorBlack},
		{nil, TextSettings{Antialias: textfx.High}, true, widget.ColorBlack},
		{nil, TextSettings{Antialias: textfx.Off}, true, widget.ColorBlack},
		{fill, TextSettings{Antialias: textfx.Off, NoEffects: true}, true, widget.ColorRed},
		{fill, TextSettings{NoEffects: true}, false, widget.ColorBlack},
	} {
		box := geometry.NewRect(0, 0, 50, 30)
		before := e.calls
		drawn, animated := p.Draw(widget.NewContext(), NewSceneCanvas(scene.NewScene(), 100, 100), box, []TextLine{{"a", box}},
			widget.TextStyle{FontSize: 20, Color: widget.ColorBlack}, tt.effects, tt.settings)
		if drawn != tt.drawn || animated != (drawn && len(tt.effects) > 0 && !tt.settings.NoEffects) || e.calls != before && !drawn {
			t.Errorf("step %d: drawn %v, animated %v, painted %v", i, drawn, animated, e.calls != before)
		}
		if !drawn {
			if len(p.kept) > 0 {
				t.Errorf("step %d: pictures are kept for a plain text", i)
			}
			continue
		}
		last := e.texts[len(e.texts)-1]
		if e.calls == before || last.Antialias != tt.settings.Antialias || last.Color != tt.color || len(p.kept) != 1 {
			t.Errorf("step %d: painted %v with %v in %v, and keeps %d", i, e.calls != before, last.Antialias, last.Color, len(p.kept))
		}
	}
}

// Text without effects costs nothing.
func TestEffectPainter_PlainAllocatesNothing(t *testing.T) {
	var p EffectPainter
	ctx, canvas, box := widget.NewContext(), NewSceneCanvas(scene.NewScene(), 100, 100), geometry.NewRect(0, 0, 50, 30)
	lines := []TextLine{{"a", box}}
	if n := testing.AllocsPerRun(100, func() { p.Draw(ctx, canvas, box, lines, widget.TextStyle{FontSize: 20}, nil, TextSettings{}) }); n > 0 {
		t.Errorf("%v allocations", n)
	}
}
