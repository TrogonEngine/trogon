package designer

import (
	"image"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

const withEffects = `Column {
    Text {
        id: title
        text: "GAME OVER"
        size: 40

        // Behind it
        Shadow { x: 2; y: 6; color: "#0008" }
        Outline { width: 4 } // dark
        Fill { colors: ["#fff3b0", primary]; stops: [0, 1] }
    }
    Text { text: "b" }
    Row {
        Button { text: "Go" }
    }
}
`

func TestEditEffects(t *testing.T) {
	add := func(text string) func(*Editor) error { return func(e *Editor) error { return e.Add(text) } }
	for _, c := range []struct {
		name   string
		pick   screen.Path
		do     func(e *Editor) error
		want   string
		picked screen.Path
	}{
		{"add to a text", screen.Path{0}, add("Glow {}"), "Text(Shadow Outline Fill Glow) Text Row(Button)", screen.Path{0, 3}},
		{"add to a plain text", screen.Path{1}, add("Glow {}"), "Text(Shadow Outline Fill) Text(Glow) Row(Button)", screen.Path{1, 0}},
		{"add after an effect", screen.Path{0, 0}, add("Glow {}"), "Text(Shadow Glow Outline Fill) Text Row(Button)", screen.Path{0, 1}},
		{"add a form of effects", screen.Path{0, 2}, add("Torch {}"), "Text(Shadow Outline Fill Torch) Text Row(Button)", screen.Path{0, 3}},
		{"add a widget after the text", screen.Path{0, 1}, add("Divider {}"), "Text(Shadow Outline Fill) Divider Text Row(Button)", screen.Path{1}},
		{"duplicate", screen.Path{0, 1}, (*Editor).Duplicate, "Text(Shadow Outline Outline Fill) Text Row(Button)", screen.Path{0, 2}},
		{"delete", screen.Path{0, 0}, (*Editor).Delete, "Text(Outline Fill) Text Row(Button)", screen.Path{0, 0}},
		{"shift", screen.Path{0, 0}, func(e *Editor) error { return e.Shift(1) }, "Text(Outline Shadow Fill) Text Row(Button)", screen.Path{0, 1}},
		{"cut and paste", screen.Path{0, 1}, func(e *Editor) error { _ = e.Cut(); e.Select(at(e, 1)); return e.Paste() }, "Text(Shadow Fill) Text(Outline) Row(Button)", screen.Path{1, 0}},
		{"parent", screen.Path{0, 1}, func(e *Editor) error { e.SelectParent(); return nil }, "Text(Shadow Outline Fill) Text Row(Button)", screen.Path{0}},
	} {
		e := openEffects(t, withEffects)
		e.Select(e.File().At(c.pick))
		if err := c.do(e); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if got := outline(e.File().Root.Kids()); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
		if e.Selected() != e.File().At(c.picked) {
			t.Errorf("%s: selected %v", c.name, e.Selected())
		}
		if c.name != "parent" {
			e.Undo()
		}
		if c.name != "cut and paste" && e.Text() != withEffects {
			t.Errorf("%s: undo gives\n%s", c.name, e.Text())
		}
	}

	// These leave the file as it is, and say why.
	for name, c := range map[string]struct {
		pick screen.Path
		do   func(e *Editor) error
		want string
	}{
		"add without a text": {screen.Path{2}, add("Glow {}"), "select one first"},
		"wrap":               {screen.Path{0, 0}, func(e *Editor) error { return e.Wrap("Row") }, "Text takes only effects inside"},
		"unwrap a text":      {screen.Path{0}, (*Editor).Unwrap, "is an effect, and stands only inside a Text or a Button"},
		"a wrong color":      {screen.Path{0, 1}, func(e *Editor) error { return e.Set("color", screen.StringValue("red")) }, "color takes"},
		"a size":             {screen.Path{0, 0}, func(e *Editor) error { return e.Set("width", screen.NumberValue(3)) }, "Shadow has no property width"},
	} {
		e := openEffects(t, withEffects)
		e.Select(e.File().At(c.pick))
		if err := c.do(e); err == nil || !strings.Contains(e.Message(), c.want) || e.Text() != withEffects {
			t.Errorf("%s: %v, message %q", name, err, e.Message())
		}
	}

	// An effect keeps its x and y in another text, which a widget loses.
	e := openEffects(t, withEffects)
	if err := e.Move(at(e, 0, 0), at(e, 1), 0); err != nil {
		t.Fatal(err)
	}
	if got := e.Selected().String(); !strings.Contains(got, "x: 2") || !strings.Contains(got, "y: 6") {
		t.Errorf("got %s", got)
	}
}

func openEffects(t *testing.T, text string) *Editor {
	t.Helper()
	e := NewEditor("a.screen", text, screen.Options{Files: fstest.MapFS{
		"Torch.screen": {Data: []byte(`Effects { property heat: 1; Glow { heat: heat } }`)},
		"Again.screen": {Data: []byte(`Torch { }`)},
		"Loop.screen":  {Data: []byte(`Loop2 { }`)},
		"Loop2.screen": {Data: []byte(`Loop { }`)},
	}})
	if e.Err() != nil {
		t.Fatal(e.Err())
	}
	return e
}

func TestEffectItemsAndProperties(t *testing.T) {
	e := openEffects(t, withEffects)
	effect := map[string]bool{}
	for _, it := range e.Items() {
		effect[it.Name] = it.Effect
	}
	for name, want := range map[string]bool{"Shadow": true, "Effects": true, "Torch": true, "Again": true, "Text": false, "Loop": false} {
		if effect[name] != want {
			t.Errorf("%s is an effect: %v", name, effect[name])
		}
	}
	own, common := e.Props(at(e, 0, 0))
	if len(own) == 0 || len(common) != 0 {
		t.Errorf("a shadow has %d and %d properties", len(own), len(common))
	}
	if own, common = e.Props(&screen.Node{Type: "Torch"}); len(own) != 1 || len(common) != 0 {
		t.Errorf("a form of effects has %v and %v", own, common)
	}
	if got := caption(at(e, 0, 0)) + "|" + caption(at(e, 0, 2)); got != "Shadow  #0008|Fill  #fff3b0, primary" {
		t.Errorf("captions %s", got)
	}
}

// An effect has no place of its own: it shows the text, without handles.
func TestCanvasSelectsEffects(t *testing.T) {
	w := show(t, openEffects(t, withEffects))
	text, shadow := at(w.ed, 0), at(w.ed, 0, 0)
	w.ed.Select(shadow)
	if w.ed.Rect(shadow) != w.ed.Rect(text) || w.ed.Rect(text).IsEmpty() {
		t.Errorf("the effect is at %v and the text at %v", w.ed.Rect(shadow), w.ed.Rect(text))
	}
	if len(w.canvas.handles(shadow)) != 0 || len(w.canvas.handles(text)) == 0 {
		t.Error("only the text has handles")
	}
	w.draw(t, "effect")
	w.Window().Context().RequestFocus(w.canvas)
	w.key(event.KeyDown, 0)
	if got := outline(at(w.ed).Kids()[:1]); got != "Text(Outline Shadow Fill)" {
		t.Errorf("the arrow key gives %s", got)
	}
	w.drag(w.ed.Rect(at(w.ed, 0)).Center(), geometry.Pt(600, 500))
	if w.ed.Selected() != at(w.ed, 0) {
		t.Errorf("a click selects %v", w.ed.Selected())
	}
	w.key(event.KeyEscape, 0)
	w.send(event.MouseRelease, w.mouse)

	// A file of effects shows them on a text.
	w = show(t, openEffects(t, "Effects {\n    Shadow { x: 1 }\n}\n"))
	w.ed.Select(at(w.ed, 0))
	if w.ed.Rect(at(w.ed, 0)).IsEmpty() {
		t.Error("the sample text has no place")
	}
	w.draw(t, "effects file")
	if err := w.ed.Add("Glow {}"); err != nil || outline([]*screen.Node{at(w.ed)}) != "Effects(Shadow Glow)" {
		t.Errorf("%v\n%s", err, w.ed.Text())
	}
}

func TestEffectPanels(t *testing.T) {
	w := show(t, openEffects(t, withEffects))
	offered := func(name string) bool {
		palette, canvas, ctx := NewPalette(w.ed, Style{}), &uitest.MockCanvas{}, widget.NewContext()
		size := palette.Layout(ctx, geometry.Tight(geometry.Sz(230, 2000)))
		palette.(interface{ SetBounds(geometry.Rect) }).SetBounds(geometry.FromPointSize(geometry.Point{}, size))
		palette.Draw(ctx, canvas)
		return slices.ContainsFunc(canvas.Texts, func(c uitest.DrawTextCall) bool { return c.Text == name })
	}
	for _, c := range []struct {
		pick screen.Path
		want bool
	}{{screen.Path{0}, true}, {screen.Path{0, 2}, true}, {screen.Path{2}, false}, {screen.Path{2, 0}, true}, {screen.Path{1}, true}} {
		w.ed.Select(w.ed.File().At(c.pick))
		w.Frame()
		if offered("Glow") != c.want || offered("Torch") != c.want || !offered("Slider") {
			t.Errorf("with %v selected, the palette offers effects: %v", w.ed.Selected(), offered("Glow"))
		}
	}
	w.ed.Select(at(w.ed, 0, 2))
	w.Frame()
	colors := w.field(t, "colors")
	if colors.Text() != "#fff3b0, primary" || w.field(t, "stops").Text() != "0, 1" {
		t.Errorf("colors are %q", colors.Text())
	}
	w.Window().Context().RequestFocus(colors)
	w.key(event.KeyEnd, 0)
	for _, r := range ", #f00" {
		w.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyUnknown, r, 0))
	}
	// Three colors need three stops, so the file keeps two until those are
	// gone, and the field what was typed.
	if w.ed.Message() == "" || colors.Text() != "#fff3b0, primary, #f00" {
		t.Errorf("the field has %q, and the message is %q", colors.Text(), w.ed.Message())
	}
	w.Window().Context().ReleaseFocus(colors)
	if err := w.ed.Set("stops", screen.Value{}); err != nil {
		t.Fatal(err)
	}
	if colors.Text() != "#fff3b0, primary" {
		t.Errorf("the field keeps %q", colors.Text())
	}
	for _, f := range allOf[interface {
		widget.Widget
		AccessibilityLabel() string
	}](w.Window().Root()) {
		if strings.HasPrefix(f.AccessibilityLabel(), "width. ") || strings.HasPrefix(f.AccessibilityLabel(), "id. ") {
			t.Errorf("the inspector offers %s", f.AccessibilityLabel())
		}
	}
	w.draw(t, "effect panels")
}

func allOf[T any](w widget.Widget) (found []T) {
	if x, ok := w.(T); ok {
		found = append(found, x)
	}
	for _, c := range w.Children() {
		found = append(found, allOf[T](c)...)
	}
	return found
}

type clockEngine struct{ times []time.Duration }

func (e *clockEngine) Draw(_ *textfx.Text, _ []textfx.Effect, now time.Duration) (*image.RGBA, image.Point) {
	e.times = append(e.times, now)
	return image.NewRGBA(image.Rect(0, 0, 4, 4)), image.Point{}
}

// The preview moves with the clock of the window, and only while something
// in it does.
func TestPreviewAnimates(t *testing.T) {
	engine := &clockEngine{}
	newRenderer, animated := render.NewEffectRenderer, render.EffectsAnimated
	defer func() { render.NewEffectRenderer, render.EffectsAnimated = newRenderer, animated }()
	render.NewEffectRenderer = func() render.EffectRenderer { return engine }
	render.EffectsAnimated = func(all []textfx.Effect) bool {
		_, moves := all[0].(textfx.Move)
		return moves
	}
	now := time.Unix(100, 0)
	w := &window{App: app.New(app.WithClock(func() time.Time { return now })), ed: openEffects(t, `Text { text: "a"; Move { } }`)}
	w.Window().HandleResize(1400, 860)
	w.SetRoot(primitives.Box(New(w.ed, Style{}, nil)))
	step := func() {
		w.Window().ClearAnimationFrame()
		w.draw(t, "")
		now = now.Add(time.Second)
	}
	step()
	for range 2 {
		if !w.Window().NeedsAnimationFrame() {
			t.Fatal("the window rests")
		}
		step()
	}
	if len(engine.times) != 3 || engine.times[2]-engine.times[0] != 2*time.Second {
		t.Errorf("painted at %v", engine.times)
	}
	w.ed.SetText(`Text { text: "a"; Glow { } }`)
	step()
	painted := len(engine.times)
	step()
	if w.Window().NeedsAnimationFrame() || len(engine.times) != painted {
		t.Errorf("a still picture keeps the window busy, painted %d times", len(engine.times)-painted)
	}
}
