package designer

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/checkbox"
	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/core/scrollview"
	"github.com/trogonengine/trogon/presentation/ui/core/slider"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx/looks"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/theme/material3"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// metal is a look with options of every kind and two presets.
func metal(name string, color uint32) looks.Look {
	return looks.Look{
		Name: name, Doc: "Polished metal.", Group: "Metal", Tags: []string{"rich", "award"},
		Options: []looks.Option{
			{Name: "color", Doc: "Its color.", Kind: looks.Color, Default: widget.Hex(color)},
			{Name: "shine", Doc: "How bright the edges are.", Kind: looks.Number, Max: 1, Default: float32(.5)},
			{Name: "edge", Doc: "How thick it is.", Kind: looks.Number, Min: 1, Max: 12, Default: float32(5)},
			{Name: "stripes", Doc: "Whether it is striped.", Kind: looks.Switch, Default: false},
			{Name: "finish", Doc: "How smooth it is.", Kind: looks.Choice, Choices: []string{"polished", "brushed", "hammered"}, Default: "polished"},
		},
		Presets: []looks.Preset{
			{Name: "classic", Doc: "As it is."},
			{Name: "rose", Doc: "Pink.", Settings: looks.Settings{"color": widget.Hex(0xF0A0A8), "shine": float32(.7)}},
			{Name: "old", Doc: "Dark and dull.", Settings: looks.Settings{"color": widget.Hex(0x8C6A2E), "shine": float32(.1), "finish": "hammered"}},
		},
		Make: func(size float32, s looks.Settings) []textfx.Effect {
			c := s["color"].(widget.Color)
			all := []textfx.Effect{
				textfx.Outline{Width: size / 16, Paint: textfx.Solid(widget.Hex(0x2A1600))},
				textfx.Fill{Paint: textfx.Solid(c)},
				textfx.Bevel{Depth: size * s["edge"].(float32) / 100, Shine: s["shine"].(float32), Round: .5},
			}
			if s["stripes"].(bool) {
				all = append(all, textfx.Pattern{Size: size / 8, Amount: .4, Paint: textfx.Solid(widget.ColorBlack.WithAlpha(.4))})
			}
			return all
		},
	}
}

// openMetal opens a file with the looks of package looks, in groups, with those
// with options, and with a form of effects.
func openMetal(t *testing.T, text string) *Editor {
	t.Helper()
	lib := screen.NewLibrary()
	lib.RegisterLook(metal("Gold", 0xFFC93C))
	lib.RegisterLook(metal("Copper", 0xD8743B))
	e := NewEditor("a.screen", text, screen.Options{Library: lib, Files: fstest.MapFS{
		"Torch.screen": {Data: []byte(`Effects { property heat: 0.6; Glow { heat: heat; color: "#ff5000" }; Fill { colors: ["#fff3b0", "#ff5000"]; angle: 90 } }`)},
	}})
	if e.Err() != nil {
		t.Fatal(e.Err())
	}
	return e
}

// shoot saves a picture of a window if DESIGNER_SHOTS names a folder.
func shoot(t *testing.T, img image.Image, name string) {
	t.Helper()
	dir := os.Getenv("DESIGNER_SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}

// text of a look in a column, to select with at(e, 0).
func inText(effects string) string {
	return "Column {\n    Text {\n        text: \"Level 3\"\n        size: 60\n" + effects + "    }\n}\n"
}

func TestSetLook(t *testing.T) {
	const pick = "        "
	for _, c := range []struct {
		name, text, look string
		path             screen.Path
		want             string
	}{
		{"to a plain text", inText(""), "Gold", screen.Path{0}, inText(pick + "Gold {}\n")},
		{"over the fill and below the shine", inText(pick + "Fill {}\n" + pick + "Shine {}\n" + pick + "Reveal {}\n"), "Gold", screen.Path{0},
			inText(pick + "Fill {}\n" + pick + "Gold {}\n" + pick + "Shine {}\n" + pick + "Reveal {}\n")},
		{"in place of another", inText(pick + "Glow {}\n\n" + pick + "// Shiny\n" + pick + "Gold { preset: rose; scale: 0.5; edge: 3 } // half\n" + pick + "Shine {}\n"), "Copper", screen.Path{0},
			inText(pick + "Glow {}\n\n" + pick + "// Shiny\n" + pick + "Copper { scale: 0.5 } // half\n" + pick + "Shine {}\n")},
		{"a form has no scale", inText(pick + "Gold { scale: 2 }\n"), "Torch", screen.Path{0}, inText(pick + "Torch {}\n")},
		{"of a form", inText(pick + "Torch { heat: 1 }\n"), "Gold", screen.Path{0}, inText(pick + "Gold {}\n")},
		{"none", inText(pick + "Glow {}\n" + pick + "Gold { edge: 3 }\n"), "", screen.Path{0}, inText(pick + "Glow {}\n")},
		{"the selected of two", inText(pick + "Gold {}\n" + pick + "Gold { edge: 3 }\n"), "Copper", screen.Path{0, 1}, inText(pick + "Gold {}\n" + pick + "Copper {}\n")},
		{"the first of two", inText(pick + "Gold {}\n" + pick + "Copper {}\n"), "Torch", screen.Path{0}, inText(pick + "Torch {}\n" + pick + "Copper {}\n")},
		{"the whole file", "Gold { property deep: 3; edge: deep }\n", "Copper", screen.Path{}, "Copper {\n    property deep: 3\n}\n"},
	} {
		e := openMetal(t, c.text)
		e.Select(e.File().At(c.path))
		if err := e.SetLook(c.look); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if e.Text() != c.want {
			t.Errorf("%s: got\n%s\nwant\n%s", c.name, e.Text(), c.want)
		}
		if n := e.Selected(); n == nil || n != e.File().At(c.path) {
			t.Errorf("%s: selected %v", c.name, n)
		}
		e.Undo()
		if e.Text() != c.text || e.CanUndo() {
			t.Errorf("%s: undo gives\n%s", c.name, e.Text())
		}
	}
	e := openMetal(t, inText(pick+"Gold {}\n"))
	for _, c := range []struct {
		path screen.Path
		look string
		want string
	}{
		{screen.Path{}, "Gold", "select one first"}, {screen.Path{0}, "Glow", "there is no look Glow"}, {screen.Path{0}, "Slider", "there is no look Slider"},
	} {
		e.Select(e.File().At(c.path))
		if err := e.SetLook(c.look); err == nil || !strings.Contains(e.Message(), c.want) || e.CanUndo() {
			t.Errorf("%s: %v", c.look, err)
		}
	}
	e = openMetal(t, "Gold {}\n")
	e.Select(e.File().Root)
	if err := e.SetLook(""); err == nil {
		t.Error("a file without anything")
	}
}

// inspect shows the inspector of an editor in a window in memory.
type inspect struct {
	*offscreen.Window
	ed    *Editor
	panel *lookPanel
	img   *image.RGBA
}

func inspector(t *testing.T, e *Editor, width int) *inspect {
	t.Helper()
	back := screen.DefaultLook().Colors["surface"]
	w := &inspect{ed: e, Window: offscreen.NewWindow(primitives.Sized(primitives.Box(NewInspector(e, Style{})).Background(back), primitives.Fill(), primitives.Fill()))}
	t.Cleanup(w.Close)
	w.Resize(width, 640, 1)
	w.look()
	w.panel = find[*lookPanel](w.App.Window().Root())
	return w
}

// look draws until everything has its picture.
func (w *inspect) look() {
	for range 3 {
		w.img, _ = w.Draw()
	}
	for range 100 {
		if !w.App.Window().HasOverlays() {
			break
		}
		before := len(w.panelPreviews())
		for _, o := range w.App.Window().OverlayContentWidgets() {
			o.(interface{ SetNeedsRedraw(bool) }).SetNeedsRedraw(true)
		}
		w.img, _ = w.Draw()
		if len(w.panelPreviews()) == before {
			break
		}
	}
}

func (w *inspect) panelPreviews() map[string]*preview {
	if w.panel == nil {
		return nil
	}
	return w.panel.previews.kept
}

func (w *inspect) focus(x widget.Widget) { w.App.Window().Context().RequestFocus(x) }

func (w *inspect) keys(keys ...event.Key) {
	w.press(keys...)
	w.look()
}

// press sends keys without a frame after them.
func (w *inspect) press(keys ...event.Key) {
	for _, k := range keys {
		w.App.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, k, 0, 0))
		w.App.Window().HandleEvent(event.NewKeyEvent(event.KeyRelease, k, 0, 0))
	}
}

func (w *inspect) typed(s string) {
	for _, r := range s {
		w.App.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyUnknown, r, 0))
	}
	w.look()
}

// control returns the control of an option, and the button that resets it.
func (w *inspect) control(t *testing.T, name string) (control []widget.Widget, reset *button.Widget) {
	t.Helper()
	for _, r := range w.panel.rows {
		if r.prop.Name != name {
			continue
		}
		var walk func(x widget.Widget)
		walk = func(x widget.Widget) {
			switch x := x.(type) {
			case *button.Widget:
				reset = x
			case *slider.Widget, *textfield.Widget, *checkbox.Widget, *dropdown.Widget:
				control = append(control, x)
			}
			for _, c := range x.Children() {
				walk(c)
			}
		}
		walk(r.widget)
		return control, reset
	}
	t.Fatalf("there is no option %s", name)
	return nil, nil
}

// The picker finds a look by its name, group and tags, shows it on the canvas,
// and puts it into the text in one step.
func TestLookPicker(t *testing.T) {
	countPictures(t)
	text := inText("        Glow {}\n        Gold { edge: 3 }\n")
	e := openMetal(t, text)
	e.Select(at(e, 0))
	w := inspector(t, e, 230)
	canvas := NewCanvas(e)
	redrawn := func() bool {
		is := canvas.NeedsRedraw()
		canvas.ClearRedraw()
		return is
	}
	canvas.Mount(widget.NewContext())
	redrawn()
	fire := func() bool { // whether the canvas shows the look Torch
		v := e.shownRoot()
		found := false
		var walk func(x widget.Widget)
		walk = func(x widget.Widget) {
			if x, ok := x.(*primitives.TextWidget); ok {
				fx := x.CurrentEffects()
				f, isFill := fx[len(fx)-1].(textfx.Fill)
				found = found || isFill && len(f.Paint.Colors) == 2
			}
			for _, c := range x.Children() {
				walk(c)
			}
		}
		walk(v)
		return found
	}

	w.focus(w.panel.card)
	w.keys(event.KeyEnter)
	w.typed("torch")
	if !redrawn() || !fire() || e.Text() != text || e.CanUndo() {
		t.Errorf("the canvas does not show the look, or the file has it: %s", e.Text())
	}
	w.keys(event.KeyEscape)
	if !redrawn() || fire() || e.Text() != text || w.App.Window().HasOverlays() {
		t.Error("Escape does not bring the old one back")
	}
	w.keys(event.KeyEnter)
	w.typed("torch")
	w.keys(event.KeyEnter)
	if want := inText("        Glow {}\n        Torch {}\n"); e.Text() != want {
		t.Errorf("got\n%s", e.Text())
	}
	if e.trial != nil || w.App.Window().HasOverlays() {
		t.Error("the preview goes on")
	}
	e.Undo()
	if e.Text() != text || e.CanUndo() {
		t.Errorf("undo gives\n%s", e.Text())
	}
	// The picker still has the focus.
	for query, want := range map[string]string{"metal": "Metal", "award": "Metal", "cop": "Metal", "tor": formGroup} {
		w.keys(event.KeyEnter)
		w.typed(query)
		w.keys(event.KeyEnter)
		if got := w.panel.items[w.panel.picked.Get()]; got.Group != want {
			t.Errorf("%s finds %s", query, got.Name)
		}
		e.Undo()
	}
	w.typed("none")
	w.keys(event.KeyEnter)
	if want := inText("        Glow {}\n"); e.Text() != want {
		t.Errorf("got\n%s", e.Text())
	}
}

// Only what is in view is painted, and only the highlighted one moves.
func TestLookPreviews(t *testing.T) {
	painted := countPictures(t)
	e := openMetal(t, inText("        Burning {}\n"))
	e.Select(at(e, 0))
	w := inspector(t, e, 300)
	if *painted == 0 || *painted > 1+len(w.panel.swatches) {
		t.Errorf("a closed picker paints %d", *painted)
	}
	w.focus(w.panel.card)
	w.keys(event.KeyEnter, event.KeyHome) // None is highlighted
	if n := len(w.panelPreviews()); n < 8 || n > 25 || n >= len(w.panel.items) {
		t.Errorf("%d of %d looks have a picture", n, len(w.panel.items))
	}
	count := func() int {
		*painted = 0
		for range 5 {
			time.Sleep(2 * time.Millisecond)
			for _, o := range w.App.Window().OverlayContentWidgets() {
				o.(interface{ SetNeedsRedraw(bool) }).SetNeedsRedraw(true)
			}
			w.RequestRedraw() // without the wait for the next tick
			w.Draw()
		}
		return *painted
	}
	if n := count(); n != 0 {
		t.Errorf("at rest %d are painted again", n)
	}
	m := w.panel.menu
	arcade := slices.Index(m.names(), "Arcade") // which moves
	m.mark(arcade)
	m.show()
	w.look()
	if n := count(); n < 2 || n > 5 {
		t.Errorf("%d pictures in 5 frames, want only those of the highlighted look", n)
	}
	before := len(w.panelPreviews())
	w.keys(event.KeyLeft, event.KeyRight)
	if n := len(w.panelPreviews()); n != before {
		t.Errorf("%d pictures, were %d", n, before)
	}
}

// countPictures puts an engine in place that only counts, and is fast.
func countPictures(t *testing.T) *int {
	old, n := render.NewEffectRenderer, new(int)
	t.Cleanup(func() { render.NewEffectRenderer = old })
	render.NewEffectRenderer = func() render.EffectRenderer { return counter{n} }
	return n
}

// counter counts pictures.
type counter struct{ n *int }

func (c counter) Draw(*textfx.Text, []textfx.Effect, time.Duration) (*image.RGBA, image.Point) {
	*c.n++
	return image.NewRGBA(image.Rect(0, 0, 4, 4)), image.Point{}
}

func TestLookPresets(t *testing.T) {
	countPictures(t)
	e := openMetal(t, inText("        Gold { edge: 3; scale: 2 }\n"))
	e.Select(at(e, 0))
	w := inspector(t, e, 230)
	over := func(i int, kind event.MouseEventType) {
		p := w.panel.swatches[i].ScreenOrigin().Add(geometry.Pt(10, 10))
		button, state := event.ButtonLeft, event.ButtonStateLeft
		if kind == event.MouseMove {
			button, state = event.ButtonNone, 0
		}
		w.App.Window().HandleEvent(event.NewMouseEvent(kind, button, state, p, p, 0))
		w.look()
	}
	over(1, event.MouseMove)
	if e.CanUndo() || e.trial == nil || w.panel.said.Get() != "rose" {
		t.Error("a preset under the pointer is not only shown")
	}
	over(0, event.MouseMove)
	if e.trial != nil || w.panel.said.Get() != "classic" {
		t.Error("the preview stays")
	}
	over(1, event.MouseMove)
	over(1, event.MousePress)
	over(1, event.MouseRelease)
	if want := inText("        Gold { scale: 2; preset: rose }\n"); e.Text() != want {
		t.Errorf("got\n%s", e.Text())
	}
	if !w.panel.swatches[1].IsFocused() || w.panel.swatches[0].IsFocusable() {
		t.Error("the chosen one does not have the focus")
	}
	// The first preset is that without a word in the file.
	w.keys(event.KeyRight, event.KeyRight)
	if want := inText("        Gold { scale: 2 }\n"); e.Text() != want {
		t.Errorf("got\n%s", e.Text())
	}
	e.Undo()
	e.Undo()
	w.look()
	if e.CanUndo() || w.panel.preset != 0 {
		t.Error("each is not one step")
	}
}

func TestLookOptions(t *testing.T) {
	countPictures(t)
	e := openMetal(t, inText("        Gold { preset: rose }\n"))
	e.Select(at(e, 0))
	w := inspector(t, e, 230)
	has := func(want string) {
		t.Helper()
		if got := e.Look().String(); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	control := func(name string) []widget.Widget { c, _ := w.control(t, name); return c }

	// A drag is one step, and the number follows.
	shine := control("shine")
	s, field := shine[0].(*slider.Widget), shine[1].(*textfield.Widget)
	if field.Text() != "" {
		t.Errorf("the field shows %q for what the preset has", field.Text())
	}
	send := func(kind event.MouseEventType, x float32) {
		p := s.ScreenOrigin().Add(geometry.Pt(6+(s.Bounds().Width()-12)*x, 9))
		w.App.Window().HandleEvent(event.NewMouseEvent(kind, event.ButtonLeft, event.ButtonStateLeft, p, p, 0))
	}
	send(event.MousePress, .7)
	for _, x := range []float32{.6, .5, .4, .25} {
		send(event.MouseMove, x)
		w.look()
	}
	send(event.MouseRelease, .25)
	has("Gold { preset: rose; shine: 0.25 }")
	if field.Text() != "0.25" {
		t.Errorf("the field shows %q", field.Text())
	}
	e.Undo()
	has("Gold { preset: rose }")
	if e.CanUndo() {
		t.Error("the drag was several steps")
	}
	e.Redo()

	// What the preset has anyway is not written.
	w.focus(s)
	for range 45 {
		w.App.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyRight, 0, 0))
	}
	has("Gold { preset: rose }")

	w.focus(field)
	w.typed("0.9")
	has("Gold { preset: rose; shine: 0.9 }")
	w.keys(event.KeyBackspace)
	w.typed("0") // "0.0"
	w.typed("7")
	has("Gold { preset: rose; shine: 0.07 }")
	w.keys(event.KeyHome)
	w.typed("3")
	has("Gold { preset: rose; shine: 0.07 }")
	if want := "shine must be from 0 to 1, not 30.07"; e.Message() != want {
		t.Errorf("the status says %q, want %q", e.Message(), want)
	}

	w.focus(control("color")[0])
	w.typed("#f0a0a8")
	has("Gold { preset: rose; shine: 0.07 }")
	w.focus(control("stripes")[0])
	w.keys(event.KeySpace)
	has("Gold { preset: rose; shine: 0.07; stripes: true }")
	w.focus(control("finish")[0])
	w.keys(event.KeyEnter, event.KeyDown, event.KeyEnter)
	has("Gold { preset: rose; shine: 0.07; stripes: true; finish: brushed }")

	// Each option goes back, and then all.
	if _, reset := w.control(t, "edge"); reset != nil {
		t.Error("an option without a setting can be reset")
	}
	_, reset := w.control(t, "stripes")
	w.focus(reset)
	w.keys(event.KeySpace)
	has("Gold { preset: rose; shine: 0.07; finish: brushed }")
	if x, ok := control("stripes")[0].(*checkbox.Widget); !ok || !x.IsFocused() {
		t.Error("the focus is gone with the button")
	}
	w.focus(w.panel.resetTool)
	w.keys(event.KeySpace)
	has("Gold { preset: rose }")
	e.Undo()
	has("Gold { preset: rose; shine: 0.07; finish: brushed }")

	// A value of the program moves the slider, not the other way round.
	e.SetText(inText("        Gold { shine: app.shine }\n"))
	w.look()
	if s := control("shine"); s[1].(*textfield.Widget).Text() != "app.shine" || s[0].(*slider.Widget).IsFocusable() {
		t.Error("the slider would replace the name")
	}
	// The properties of a form.
	e.SetText(inText("        Torch {}\n"))
	w.look()
	w.focus(control("heat")[0])
	w.typed("0.2")
	has("Torch { heat: 0.2 }")
}

// The section is that of the selected look, or of the first one.
func TestLook_Several(t *testing.T) {
	countPictures(t)
	e := openMetal(t, inText("        Glow {}\n        Gold {}\n        Copper { edge: 2 }\n"))
	w := inspector(t, e, 230)
	for _, c := range []struct {
		path screen.Path
		want string
	}{{screen.Path{0}, "Gold {}"}, {screen.Path{0, 2}, "Copper { edge: 2 }"}, {screen.Path{0, 1}, "Gold {}"}, {screen.Path{0, 0}, ""}, {screen.Path{}, ""}} {
		e.Select(e.File().At(c.path))
		w.look()
		got := ""
		if n := e.Look(); n != nil {
			got = n.String()
		}
		if got != c.want || w.panel.itemsOf != "" != (c.want != "") {
			t.Errorf("%v: the section is for %q, want %q", c.path, got, c.want)
		}
	}
	e.Select(at(e, 0, 2))
	w.look()
	w.focus(w.panel.swatches[0])
	w.keys(event.KeyEnd)
	if want := inText("        Glow {}\n        Gold {}\n        Copper { preset: old }\n"); e.Text() != want {
		t.Errorf("got\n%s", e.Text())
	}
}

func TestSaveLook(t *testing.T) {
	countPictures(t)
	e := openMetal(t, "Column {\n    property tint: \"#f00\"\n    property deep: 3\n    Text { text: \"a\"; Gold { preset: rose; color: tint; edge: deep; shine: 0.1; scale: 2 } }\n}\n")
	before := e.Text()
	e.Select(at(e, 0))
	if err := e.SaveLook("MyGold"); err == nil {
		t.Error("it saves without a place")
	}
	w := inspector(t, e, 230)
	if shows(w, w.panel.savedTool) {
		t.Error("the button shows, and nothing can be saved")
	}
	files := canSave(e)
	e.Refresh()
	for name, want := range map[string]string{
		"": "needs a name", "myGold": "starts with a capital letter", "My Gold": "only letters and digits", "Gold": "already something called Gold",
		"GOLD": "already something", "Torch": "already something", "Slider": "already something", "A": "already something",
	} {
		if err := e.SaveLook(name); err == nil || !strings.Contains(err.Error(), want) || len(files) != 1 {
			t.Errorf("%q: got %v, want %s", name, err, want)
		}
	}

	w.look()
	w.focus(w.panel.savedTool)
	w.keys(event.KeySpace)
	field := find[*textfield.Widget](w.panel.save)
	if field == nil || field.Text() != "MyGold" || !field.IsFocused() {
		t.Fatal("it does not ask for the name")
	}
	w.keys(event.KeyEscape)
	if w.panel.naming != nil || len(files) != 1 || e.Selected() != at(e, 0) {
		t.Error("Escape does not leave the name")
	}
	w.focus(w.panel.savedTool)
	w.keys(event.KeySpace)
	field = find[*textfield.Widget](w.panel.save)
	field.SetText("gold")
	w.keys(event.KeyEnter)
	if got := w.panel.why.Get(); !strings.Contains(got, "capital") || w.panel.naming == nil {
		t.Errorf("a wrong name says %q", got)
	}
	w.typed("x")
	if w.panel.why.Get() != "" {
		t.Error("the reason stays")
	}
	field.SetText("RoseGold")
	w.keys(event.KeyEnter)
	want := "Effects {\n    property tint: \"#f00\"\n    property deep: 3\n    Gold { preset: rose; color: tint; edge: deep; shine: 0.1; scale: 2 }\n}\n"
	if got := files["RoseGold.screen"]; got == nil || string(got.Data) != want {
		t.Fatalf("got %s, want\n%s", got, want)
	}
	if w.panel.naming != nil || !strings.Contains(e.Text(), "        RoseGold { tint: tint; deep: deep }\n") {
		t.Errorf("the text does not have it, or the question stays: %s", e.Text())
	}
	e.Undo()
	if e.Text() != before || e.CanUndo() {
		t.Errorf("undo gives %s", e.Text())
	}
	e.Redo()
	if i := slices.IndexFunc(w.panel.items, func(it Item) bool { return it.Name == "RoseGold" }); i < 0 || w.panel.items[i].Group != formGroup {
		t.Error("the new look is not in the list")
	}
	if got := e.freeName("RoseGold"); got != "RoseGold2" {
		t.Errorf("the next name is %s", got)
	}

	// The value of a row is only known in the list.
	e.SetText("List { items: app.rows; Text { text: item.name; Gold { shine: item.x } } }")
	e.Select(at(e, 0))
	if err := e.SaveLook("Other"); err == nil || !strings.Contains(err.Error(), "only a list has") {
		t.Errorf("got %v", err)
	}
}

// Tab reaches every control, and the panel scrolls to it.
func TestInspector_Keyboard(t *testing.T) {
	countPictures(t)
	e := openMetal(t, inText("        Gold { shine: 0.2 }\n"))
	e.Select(at(e, 0))
	w := inspector(t, e, 230)
	w.focus(w.panel.card)
	view := find[*scrollview.Widget](w.App.Window().Root())
	reached := 0
	for range 40 {
		w.keys(event.KeyTab)
		x, r := focusIn(view.Content(), geometry.Point{})
		if x == nil {
			break
		}
		reached++
		_, y := view.ScrollOffset()
		if r.Min.Y < y || r.Max.Y > y+view.ViewportSize().Height {
			t.Errorf("a %T at %v is out of view at %v", x, r, y)
		}
		if x == w.panel.card {
			break
		}
	}
	if reached < 20 {
		t.Errorf("Tab reaches %d controls", reached)
	}
}

func TestPalette_Search(t *testing.T) {
	e := openMetal(t, inText(""))
	e.Select(at(e, 0))
	w := offscreen.NewWindow(NewPalette(e, Style{}))
	defer w.Close()
	w.Resize(230, 400, 1)
	w.Draw()
	names := func() []string { return texts(w.App.Window().Root()) }
	before := len(names())
	field := find[*textfield.Widget](w.App.Window().Root())
	w.App.Window().Context().RequestFocus(field)
	for _, r := range "par" {
		w.App.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyUnknown, r, 0))
	}
	if got := names(); len(got) == 0 || got[1] != "Particles" || len(got) >= before {
		t.Errorf("found %v", got)
	}
	w.App.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyEnter, 0, 0))
	if n := at(e, 0).Kids(); len(n) != 1 || n[0].Type != "Particles" {
		t.Errorf("Enter adds %v", n)
	}
	if field != find[*textfield.Widget](w.App.Window().Root()) || !field.IsFocused() {
		t.Error("the field has lost the focus")
	}
}

// texts returns what a panel writes.
func texts(w widget.Widget) (all []string) {
	canvas, ctx := &uitest.MockCanvas{}, widget.NewContext()
	size := widget.LayoutChild(w, ctx, geometry.Tight(geometry.Sz(230, 2000)))
	w.(interface{ SetBounds(geometry.Rect) }).SetBounds(geometry.FromPointSize(geometry.Point{}, size))
	w.Draw(ctx, canvas)
	for _, c := range canvas.Texts {
		all = append(all, c.Text)
	}
	return all
}

// jade is a look with colors of its own, such as a program for design has.
func jade() Style {
	hex := widget.Hex
	t := material3.NewDark(hex(0x45d6b5))
	c := &t.Colors
	c.Primary, c.OnPrimary, c.Background, c.Surface, c.SurfaceVariant = hex(0x45d6b5), hex(0x131517), hex(0x0c0d0f), hex(0x1b1e21), hex(0x272b2f)
	c.SurfaceContainer, c.SurfaceContainerHigh, c.SurfaceContainerHighest = hex(0x131517), hex(0x272b2f), hex(0x32373c)
	c.OnBackground, c.OnSurface, c.OnSurfaceVariant, c.Outline, c.OutlineVariant = hex(0xeef0f1), hex(0xeef0f1), hex(0x9aa1a8), hex(0x363b40), hex(0x2a2e32)
	return Style{Look: screen.MaterialLook(t)}
}

// Pictures to look at.
func TestShots(t *testing.T) {
	if os.Getenv("DESIGNER_SHOTS") == "" {
		t.Skip("draws pictures to look at")
	}
	for _, c := range []struct {
		name  string
		style Style
		width float32
		scale float32
	}{{"dark-230-2x", Style{}, 230, 2}, {"jade-300-2x", jade(), 300, 2}, {"jade-230-1x", jade(), 230, 1}, {"dark-300-1x", Style{}, 300, 1}} {
		e := openMetal(t, `Column { padding: 24; gap: 12; Text { text: "Level 3"; size: 96; Gold { preset: rose; shine: 0.8 } }; Row { Button { text: "Play" }; Slider {} }; Stack { ProgressBar {} } }`)
		canSave(e)
		e.Select(at(e, 0))
		s := c.style.withDefaults()
		side := func(w widget.Widget) widget.Widget {
			return primitives.Sized(primitives.Box(primitives.Expanded(w)).Background(s.color("surface")), primitives.Fixed(c.width), primitives.Fill())
		}
		w := &inspect{ed: e, Window: offscreen.NewWindow(primitives.HBox(side(NewPalette(e, c.style)), primitives.Expanded(NewCanvas(e)), side(NewInspector(e, c.style))).CrossAlign(primitives.CrossAxisStretch))}
		w.Resize(int(2*c.width)+420, 760, float64(c.scale))
		w.look()
		w.panel = find[*lookPanel](w.App.Window().Root())
		shot := func(name string) { shoot(t, w.img, c.name+"-"+name) }
		shot("closed")
		w.focus(w.panel.card)
		w.keys(event.KeyEnter)
		shot("open")
		w.panel.menu.filter(2)
		w.look()
		w.keys(event.KeyHome, event.KeyRight, event.KeyDown)
		shot("group")
		w.panel.menu.filter(0)
		w.typed("copp")
		shot("search")
		w.typed("zzz")
		shot("empty")
		w.keys(event.KeyEscape)
		w.focus(w.panel.savedTool)
		w.keys(event.KeySpace)
		w.look()
		w.keys(event.KeyEnd)
		find[*textfield.Widget](w.panel.save).SetText("Gold")
		w.keys(event.KeyEnter)
		shot("save")
		e.Select(at(e, 2))
		w.look()
		shot("stack")
		e.Select(at(e, 1, 1))
		w.look()
		shot("slider")
		w.Close()
	}
	e := openMetal(t, inText("        Gold {}\n"))
	e.Select(at(e, 0))
	w := show(t, e)
	p := find[*lookPanel](w.Window().Root())
	w.Window().Context().RequestFocus(p.card)
	w.key(event.KeyEnter, 0)
	for range 10 {
		w.draw(t, "")
	}
	w.draw(t, "picker-editor")
}

// shows reports whether a widget has a place in the panel.
func shows(w *inspect, x interface{ Bounds() geometry.Rect }) bool {
	w.look()
	return !x.Bounds().IsEmpty()
}

func buttons(w widget.Widget) (all []*button.Widget) {
	if b, ok := w.(*button.Widget); ok {
		all = append(all, b)
	}
	for _, c := range w.Children() {
		all = append(all, buttons(c)...)
	}
	return all
}
