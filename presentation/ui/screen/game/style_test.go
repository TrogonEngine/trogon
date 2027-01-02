package game

import (
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/glass"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// What stands on a panel, the focus or a filled button can be read in every
// style, also where the glass is missing.
func TestStylesContrast(t *testing.T) {
	for name, s := range Styles() {
		if err := s.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		p := s.Skin()
		for what, v := range map[string]struct {
			a, b widget.Color
			want float64
		}{
			"text": {p.Ink, p.Ground, 7}, "text on a raised one": {p.Ink, p.Raised, 7}, "text on the focus": {p.On(p.Focus), p.Focus, 4.5},
			"text on a filled button": {p.On(p.Ink), p.Ink, 7}, "focus": {p.Focus, p.Ground, 4.5}, "low": {rgba(s.Low), p.Raised, 3}, "good": {rgba(s.Good), p.Ground, 4.5},
		} {
			if c := contrast(v.a, v.b); c < v.want {
				t.Errorf("%s: %s has a contrast of %.1f, want %.1f", name, what, c, v.want)
			}
		}
	}
}

// What stands on the glass of a style can be read, whatever is behind it.
func TestStylesOverScenes(t *testing.T) {
	for name, s := range Styles() {
		if s.Glass == nil {
			continue
		}
		for _, c := range []color.RGBA{{255, 255, 255, 255}, {0, 0, 0, 255}, {255, 230, 60, 255}, {20, 60, 200, 255}} {
			img := image.NewRGBA(image.Rect(0, 0, 200, 200))
			draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
			glass.Draw(img, glass.Pane{Material: *s.Glass, Bounds: geometry.NewRect(0, 0, 200, 200), Scale: 1, Opacity: 1})
			back := img.RGBAAt(100, 100)
			if v := contrast(rgba(s.Ink), widget.RGBA8(back.R, back.G, back.B, 255)); v < 4.1 {
				t.Errorf("%s over %v has a contrast of %.1f", name, c, v)
			}
		}
	}
}

func TestLoadStyles(t *testing.T) {
	files := fstest.MapFS{}
	for name, s := range map[string]string{
		"neon":    `{"base": "prism", "title": "Neon", "focus": "#7cf5d0", "corner": 12, "glass": {"blur": 2}}`,
		"line":    `{"edge": "#ffffff80", "edgeWidth": 2}`,
		"thick":   `{"edgeWidth": 20}`,
		"deep":    `{"base": "neon", "ground": "#000000"}`,
		"flat":    `{"base": "glass", "glass": null}`,
		"iced":    `{"glass": {"shine": 0.2}}`,
		"glass":   `{"base": "glass", "corner": 3}`,
		"typo":    `{"fokus": "#ffffff"}`,
		"round":   `{"base": "ring"}`,
		"ring":    `{"base": "round"}`,
		"orphan":  `{"base": "nobody"}`,
		"toomuch": `{"corner": 1000}`,
		"broken":  `{`,
		"number":  `{"base": 3}`,
	} {
		files[name+StyleExt] = &fstest.MapFile{Data: []byte(s)}
	}
	all, err := LoadStyles(files)
	for _, want := range []string{"typo.style", "fokus", "round.style", "orphan.style", `"nobody"`, "toomuch.style", "broken.style", "number.style", "thick.style"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not mention %s", err, want)
		}
	}
	for _, name := range []string{"typo", "ring", "round", "orphan", "toomuch", "broken", "number"} {
		if _, ok := all[name]; ok {
			t.Errorf("%s is there with its mistakes", name)
		}
	}
	l := all["line"].Look()
	if b := l.Box["plate"]; b.BorderWidth != 2 || b.BorderColor.A < .49 || b.BorderColor.A > .51 {
		t.Errorf("the edge is %v %v", b.BorderWidth, b.BorderColor)
	}
	prism := glass.Prism()
	prism.Blur = 2
	if s := all["neon"]; s.Title != "Neon" || s.Focus != glass.Hex(0x7CF5D0) || s.Corner != 12 || *s.Glass != prism || s.Ink != glass.Hex(0xFFFFFF) {
		t.Errorf("neon is %+v %+v", s, s.Glass)
	}
	if s := all["deep"]; s.Title != "Deep" || s.Ground != glass.Hex(0) || s.Corner != 12 || s.Glass == all["neon"].Glass {
		t.Errorf("deep is %+v", s)
	}
	if s := all["iced"]; all["flat"].Glass != nil || s.Glass == nil || s.Glass.Shine != .2 || s.Glass.Blur != glass.Regular().Blur {
		t.Errorf("flat has %+v, and iced %+v", all["flat"].Glass, s.Glass)
	}
	if all["glass"].Corner != 3 || all["prism"].Glass.Blur != glass.Prism().Blur {
		t.Error("a file does not replace a style, or changes another one")
	}
	if all, err := LoadStyles(nil); err != nil || len(all) != len(Styles()) {
		t.Errorf("without files there are %d styles, %v", len(all), err)
	}

	// A style that is saved is the same style.
	b, err := json.Marshal(all["neon"])
	if err != nil {
		t.Fatal(err)
	}
	again, err := LoadStyles(fstest.MapFS{"again.style": {Data: b}})
	if s := again["again"]; err != nil || *s.Glass != prism || s.Focus != all["neon"].Focus {
		t.Errorf("it becomes %+v, %v", s, err)
	}
}

func scene(u *UI) *image.RGBA {
	img := image.NewRGBA(image.Rectangle{Max: u.size})
	for y := range u.size.Y {
		for x := range u.size.X {
			v := uint8(40)
			if x/16%2 == 0 {
				v = 220
			}
			img.SetRGBA(x, y, color.RGBA{v, uint8(y / 3), 255 - v, 255})
		}
	}
	return img
}

func over(dst *image.RGBA, u *UI) *image.RGBA {
	if img, _ := u.Image(); img != nil {
		draw.Draw(dst, dst.Rect, img, image.Point{}, draw.Over)
	}
	return dst
}

// settle draws until nothing changes, as a new screen takes some frames.
func settle(u *UI) {
	// A window that was animated asks for a few more frames, 33 ms apart.
	const quiet = 100 * time.Millisecond
	for last := time.Now(); time.Since(last) < quiet; time.Sleep(time.Millisecond) {
		if _, changed := u.Image(); changed {
			last = time.Now()
		}
	}
}

// same reports whether two pictures differ only by rounding.
func same(a, b *image.RGBA) bool {
	for i := range a.Pix {
		if d := int(a.Pix[i]) - int(b.Pix[i]); d < -3 || d > 3 {
			return false
		}
	}
	return true
}

// A style without glass looks the same in all three ways to draw it.
func TestDrawOver(t *testing.T) {
	w := start(t)
	if err := w.Open("pause"); err != nil {
		t.Fatal(err)
	}
	a, b := over(scene(w.UI), w.UI), scene(w.UI)
	w.DrawOver(b)
	if !same(a, b) {
		t.Error("DrawOver and Image show something else")
	}
	if err := w.SetStyle("glass"); err != nil {
		t.Fatal(err)
	}
	a, b = over(scene(w.UI), w.UI), scene(w.UI)
	w.DrawOver(b)
	if same(a, b) {
		t.Error("there is no glass")
	}
	if err := w.SetGlass(glass.Adjust{Solid: true}); err != nil {
		t.Fatal(err)
	}
	a, b = over(scene(w.UI), w.UI), scene(w.UI)
	w.DrawOver(b)
	if !same(a, b) {
		t.Error("solid panels show the game")
	}
	settle(w.UI)
	for _, l := range w.Layers() {
		if l.Changed || !l.Plain || l.Image.Rect.Max != w.size {
			t.Errorf("a layer is %v %v %v", l.Changed, l.Plain, l.Image.Rect)
		}
	}
}

// Glass is where its panel is also if the player has made all larger.
func TestGlassScale(t *testing.T) {
	w := start(t)
	if err := errors.Join(w.Open("pause"), w.SetStyle("glass")); err != nil {
		t.Fatal(err)
	}
	settle(w.UI)
	width := func() float32 {
		l := w.Layers()
		return l[len(l)-1].Panes[0].Bounds.Width()
	}
	before := width()
	w.SetScale(1.5)
	settle(w.UI)
	if after := width(); after < 1.45*before || after > 1.55*before {
		t.Errorf("the panel is %v wide instead of %v", after, 1.5*before)
	}
}

// A frame without changes has no new picture, and a changed glass needs one
// although no screen is made anew.
func TestGlassChangesOnlyLayers(t *testing.T) {
	u := New(Options{Style: "prism", Options: screen.Options{Files: fstest.MapFS{"a.screen": {Data: []byte(`Stack { Column { style: panel; anchor: center; Button { id: ok; text: "Hello" } } }`)}}}})
	if err := u.Open("a"); err != nil {
		t.Fatal(err)
	}
	settle(u)
	if _, changed := u.Image(); changed {
		t.Error("the picture changes by itself")
	}
	view := u.Screen("a").View()
	if err := u.SetGlass(glass.Adjust{Blur: 2, Refraction: .5}); err != nil {
		t.Fatal(err)
	}
	if u.Screen("a").View() != view {
		t.Error("the screen is made anew")
	}
	l := u.Layers()
	if len(l) != 1 || l[0].Changed || len(l[0].Panes) != 1 || l[0].Panes[0].Material.Blur != 2*glass.Prism().Blur || l[0].Panes[0].Material.Refraction != .6 {
		t.Errorf("the layers are %+v", l)
	}
	if u.SetGlass(glass.Adjust{Blur: -1}) == nil || u.Glass().Blur != 2 {
		t.Error("a bad setting is taken")
	}
}

// The player chooses a style from the menu with a gamepad, and the focus
// stays where it was.
func TestStyleMenu(t *testing.T) {
	files := fstest.MapFS{
		"options.screen": {Data: []byte(`Stack { StyleMenu { id: menu } }`)},
		"sunset.style":   {Data: []byte(`{"base": "prism", "title": "Sunset"}`)},
	}
	u := New(Options{Options: screen.Options{Files: files}, Styles: map[string]Style{"mine": {Ink: glass.Hex(0xFFFFFF), Plate: 1}}})
	if err := u.Err(); err != nil || u.Style() != "trogon" {
		t.Fatal(u.Style(), err)
	}
	if got, want := strings.Join(u.Styles(), " "), "trogon aurora blueprint clear contrast ember frosted glass ice light mine neon obsidian paper prism sunset terminal"; got != want {
		t.Errorf("the styles are %s, want %s", got, want)
	}
	if err := u.Open("options"); err != nil {
		t.Fatal(err)
	}
	press := func(b Button) {
		u.Button(b, true)
		u.Button(b, false)
		u.Image()
	}
	for range 15 { // from trogon
		press(Down)
	}
	press(Accept)
	if u.Style() != "sunset" {
		t.Fatalf("the style is %q", u.Style())
	}
	press(Up) // only works from where the focus was
	press(Accept)
	if u.Style() != "prism" {
		t.Errorf("after the next one, the style is %q", u.Style())
	}
	if !u.Focus("menu.blur") {
		t.Fatal("a style of glass has no sliders")
	}
	press(Right)
	if b := u.Glass().Blur; b < 1.05 || b > 1.15 {
		t.Errorf("the blur is %v", b)
	}
	u.Focus("menu.solid")
	press(Accept)
	if !u.Glass().Solid {
		t.Error("the panels are not solid")
	}
	u.o.Data.Actions["glass.reset"]()
	if u.Glass() != glass.AsDesigned() {
		t.Errorf("after a reset, the glass is %+v", u.Glass())
	}
	u.Close() // the menu starts at the chosen style
	if err := u.Open("options"); err != nil {
		t.Fatal(err)
	}
	press(Down)
	press(Accept)
	if u.Style() != "sunset" {
		t.Errorf("below prism is %q", u.Style())
	}
	press(Left) // the other column
	press(Accept)
	if u.Style() == "sunset" {
		t.Error("the other column is out of reach")
	}
	u.o.Data.Actions["style.trogon"]()
	u.Image()
	if u.Style() != "trogon" {
		t.Error("the action does nothing")
	}
	if err := u.Err(); err != nil {
		t.Error(err)
	}
}

// Files of styles that change while the game runs show at once.
func TestWatchStyles(t *testing.T) {
	files := fstest.MapFS{"a.style": {Data: []byte(`{"corner": 5}`)}}
	u := New(Options{Style: "a", Watch: time.Second, Options: screen.Options{Files: files}})
	u.Step(time.Second)
	if u.restyle {
		t.Error("the same file is a new style")
	}
	files["a.style"], files["b.style"] = &fstest.MapFile{Data: []byte(`{"corner": 9}`)}, &fstest.MapFile{Data: []byte(`{}`)}
	u.Step(500 * time.Millisecond)
	if u.o.Look.Box["panel"].Radius != 5 {
		t.Error("it looks too early")
	}
	u.Step(500 * time.Millisecond)
	if u.o.Look.Box["panel"].Radius != 9 || !slices.Contains(u.Styles(), "b") {
		t.Errorf("the corners are %v, and the styles %v", u.o.Look.Box["panel"].Radius, u.Styles())
	}
	files["a.style"] = &fstest.MapFile{Data: []byte(`{"corner": "x"}`)}
	u.Step(time.Second)
	if u.Err() == nil || u.o.Look.Box["panel"].Radius != 9 {
		t.Errorf("after a mistake, the corners are %v, %v", u.o.Look.Box["panel"].Radius, u.Err())
	}
}

// Code can change what the fields of a style cannot, and a file can have such
// a style as its base.
func TestCustom(t *testing.T) {
	red, green := widget.RGBA8(255, 0, 0, 255), widget.RGBA8(0, 255, 0, 255)
	paint := func(c widget.Color) func(*screen.Look, Skin) {
		return func(l *screen.Look, p Skin) {
			if p.Corner != 3 {
				t.Errorf("the skin is %+v", p)
			}
			b := l.Box["panel"]
			b.Paint = func(canvas widget.Canvas, b geometry.Rect) { canvas.DrawRect(b, c) }
			l.Box["panel"] = b
		}
	}
	mine := Paper()
	mine.Custom = paint(red)
	u := New(Options{Style: "mod", Styles: map[string]Style{"mine": mine}, Options: screen.Options{Files: fstest.MapFS{
		"mod.style": {Data: []byte(`{"base": "mine", "focus": "#123456"}`)},
		"a.screen": {Data: []byte(`Stack {
    Column { style: panel; anchor: left; Spacer { width: 100; height: 100 } }
    Column { style: panel; background: "#0000ff"; anchor: right; Spacer { width: 100; height: 100 } }
}`)},
	}}})
	if err := errors.Join(u.Err(), u.Open("a")); err != nil {
		t.Fatal(err)
	}
	left, right := geometry.Pt(40, 360), geometry.Pt(1240, 360)
	settle(u)
	if img, _ := u.Image(); !is(img, left, red) || !is(img, right, widget.RGBA8(0, 0, 255, 255)) {
		t.Errorf("the panels are %v %v", img.RGBAAt(40, 360), img.RGBAAt(1240, 360))
	}
	if err := u.SetStyle("mine"); err != nil {
		t.Fatal(err)
	}
	mine.Custom = paint(green) // the same code with another color
	if err := u.AddStyle("mine", mine); err != nil {
		t.Fatal(err)
	}
	settle(u)
	if img, _ := u.Image(); !is(img, left, green) {
		t.Errorf("the panel is still %v", img.RGBAAt(40, 360))
	}
}

// What is changed in a style stays in it.
func TestStylesAreNew(t *testing.T) {
	a := Ice()
	a.Glass.Blur = 99
	if Ice().Glass.Blur == 99 || Light().Glass.Blur == 99 || Styles()["ice"].Glass.Blur == 99 {
		t.Error("styles share their glass")
	}
}

func TestAddStyle(t *testing.T) {
	u := New(Options{Style: "nobody", Styles: map[string]Style{"bad": {Corner: -1}}})
	if err := u.Err(); err == nil || !strings.Contains(err.Error(), "nobody") || !strings.Contains(err.Error(), "bad") || u.Style() != "trogon" {
		t.Errorf("the style is %q, %v", u.Style(), err)
	}
	s, _ := u.StyleOf("frosted")
	s.Corner, s.Glass.Blur = 7, 3
	if x, _ := u.StyleOf("frosted"); x.Glass.Blur == 3 {
		t.Error("StyleOf gives its own glass away")
	}
	if err := u.AddStyle("frosted", s); err != nil {
		t.Fatal(err)
	}
	if err := u.SetStyle("frosted"); err != nil || u.o.Look.Box["panel"].Glass.Blur != 3 {
		t.Error("the added style does not replace the other one")
	}
	s.Corner = 8
	if err := u.AddStyle("frosted", s); err != nil || u.o.Look.Box["panel"].Radius != 8 {
		t.Error("the style in use does not change")
	}
	if u.AddStyle("x", Style{Plate: 2}) == nil || u.SetStyle("x") == nil {
		t.Error("a bad style is added")
	}
	if _, ok := u.StyleOf("x"); ok {
		t.Error("there is a style x")
	}
}

// A look of the game's own needs none of the styles that the forms use.
func TestBareLook(t *testing.T) {
	names, _ := fs.Glob(Files(nil), "*.screen")
	items := state.NewSignal(screen.Items{{"name": "Key", "icon": "", "count": 1, "use": func() {}}})
	for _, name := range names {
		u := New(Options{Options: screen.Options{Look: &screen.Look{Colors: map[string]widget.Color{"background": widget.ColorRed}}, Data: screen.Data{Preview: true, Values: map[string]any{"items": items}}}})
		if u.Style() != "" {
			t.Errorf("the style is %q", u.Style())
		}
		if err := u.Show(strings.TrimSuffix(name, ".screen")); err != nil {
			t.Error(err)
		}
		if u.o.Look.Colors["background"] != widget.ColorRed {
			t.Error("the look lost its color")
		}
	}
}

// While the player arranges the HUD, the layers have the frames on top.
func TestEditLayers(t *testing.T) {
	w := start(t)
	if err := w.Show("hud"); err != nil {
		t.Fatal(err)
	}
	if !w.EditHUD() {
		t.Skip("the HUD of the test has no parts")
	}
	if l := w.Layers(); len(l) != 3 || !l[0].Changed || !l[2].Changed || l[0].Image.RGBAAt(5, 5).A != 110 {
		t.Fatalf("there are %d layers", len(l))
	}
	if l := w.Layers(); l[0].Changed || l[1].Changed || l[2].Changed {
		t.Error("the layers change by themselves")
	}
	w.Button(Next, true)
	if l := w.Layers(); l[0].Changed || !l[2].Changed {
		t.Error("another part has no frame")
	}
	w.StopEditHUD()
	if l := w.Layers(); len(l) != 1 {
		t.Errorf("there are %d layers afterwards", len(l))
	}
}

// A change behind or on glass draws the whole picture again, and it is the same
// as one made anew. So is the first one after the glass has gone.
func TestGlassImageDamage(t *testing.T) {
	w := start(t)
	w.Resize(1280, 720)
	if err := errors.Join(w.Show("hud"), w.Open("bag"), w.SetStyle("glass")); err != nil {
		t.Fatal(err)
	}
	same := func(what string, all bool) {
		t.Helper()
		img, _ := w.Image()
		if d := w.Damage(); d.Empty() || all != (d == img.Rect) {
			t.Errorf("%s damages %v", what, d)
		}
		got := slices.Clone(img.Pix)
		w.img, w.stale = nil, true
		if fresh, _ := w.Image(); !slices.Equal(got, fresh.Pix) {
			t.Errorf("%s makes another picture than a new one", what)
		}
	}
	same("glass", true)
	w.music.Set(.9)
	w.items.Set(w.items.Get()[:5])
	same("a change with glass", true)
	if err := w.SetStyle("trogon"); err != nil {
		t.Fatal(err)
	}
	same("a style without glass", true)
	for range 5 {
		w.Image()
	}
	w.items.Set(w.items.Get()[:3])
	same("a change without glass", false)
	// The parts of a change that somebody else drew are not lost.
	w.items.Set(w.items.Get()[:2])
	w.Layers()
	same("a change that Layers saw first", false)
}
