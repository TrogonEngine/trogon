package screen

import (
	"fmt"
	"image"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func effectsOf(v *View, id string) []textfx.Effect {
	return v.Widget(id).(*primitives.TextWidget).CurrentEffects()
}

// Every property of every effect ends up where it belongs.
func TestEffectProperties(t *testing.T) {
	a, b := widget.Hex(0x112233), widget.Hex(0x445566)
	all := textfx.Paint{Colors: []widget.Color{a, b}, Stops: []float32{.25, .5}, Kind: textfx.Contour, Angle: 30, PerLetter: true, Speed: 2}
	sides := textfx.Paint{Colors: all.Colors, Stops: all.Stops, Speed: 2}
	const colors = `colors: ["#112233", "#445566"]; stops: [0.25, 0.5]; `
	const rest = colors + `kind: contour; angle: 30; perLetter: true; speed: 2`
	colorSpeed := strings.Replace(rest, "speed", "colorSpeed", 1)
	tests := []struct {
		src  string
		want textfx.Effect
	}{
		{"Fill { " + rest + " }", textfx.Fill{Paint: all}},
		{"Outline { width: 3; offset: -1; soft: 4; " + rest + " }", textfx.Outline{Width: 3, Offset: -1, Soft: 4, Paint: all}},
		{"Shadow { x: 1; y: 2; blur: 3; spread: 4; inner: true; " + rest + " }", textfx.Shadow{X: 1, Y: 2, Blur: 3, Spread: 4, Inner: true, Paint: all}},
		{"Glow { size: 1; strength: 2; heat: 0.3; inner: true; flicker: 0.4; pulse: 0.5; speed: 6; " + strings.Replace(rest, "speed", "colorSpeed", 1) + " }",
			textfx.Glow{Size: 1, Strength: 2, Heat: .3, Inner: true, Flicker: .4, Pulse: .5, Speed: 6, Paint: all}},
		{`Bevel { depth: 1; round: 0.2; light: 3; elevation: 4; shine: 0.5; sunken: true; highlight: "#112233"; shade: "#445566"; soft: 6; mirror: ["#112233", "#445566"]; mirrorStops: [0.25, 0.5]; mirrorSpeed: 7 }`,
			textfx.Bevel{Depth: 1, Round: .2, Light: 3, Elevation: 4, Shine: .5, Sunken: true, Highlight: a, Shade: b, Soft: 6,
				Mirror: textfx.Paint{Colors: all.Colors, Stops: all.Stops, Speed: 7}}},
		{"Extrude { depth: 1; angle: 2; shade: 0.3; spread: 4; speed: 2; " + colors + " }", textfx.Extrude{Depth: 1, Angle: 2, Shade: .3, Spread: 4, Paint: sides}},
		{"Pattern { figure: checks; size: 1; amount: 0.2; angle: 3; soft: 4; speed: 5; " + strings.NewReplacer("speed", "colorSpeed", "angle", "colorAngle").Replace(rest) + " }",
			textfx.Pattern{Figure: textfx.Checks, Size: 1, Amount: .2, Angle: 3, Soft: 4, Speed: 5, Paint: all}},
		{"Shine { width: 1; angle: 2; every: 1.5; at: 0.4; " + strings.Replace(rest, "angle", "colorAngle", 1) + " }",
			textfx.Shine{Width: 1, Angle: 2, Every: 1500 * time.Millisecond, At: .4, Paint: all}},
		{"Move { motion: bounce; size: 1; speed: 2; delay: 0.3; every: 1.5 }", textfx.Move{Motion: textfx.Bounce, Size: 1, Speed: 2, Delay: .3, Every: 1500 * time.Millisecond}},
		{"Reveal { entrance: focus; amount: 0.1; overlap: 2 }", textfx.Reveal{Entrance: textfx.Focus, Amount: .1, Overlap: 2}},
		{"Dissolve { amount: 0.1; size: 2; edge: 3; seed: 4; " + rest + " }", textfx.Dissolve{Amount: .1, Size: 2, Edge: 3, Seed: 4, Paint: all}},
		{"Glitch { size: 1; speed: 2; seed: 3 }", textfx.Glitch{Size: 1, Speed: 2, Seed: 3}},
		{"Reflection { height: 0.1; gap: 2; opacity: 0.3 }", textfx.Reflection{Height: .1, Gap: 2, Opacity: .3}},
		{"Trace { amount: 0.5; width: 3; " + rest + " }", textfx.Trace{Amount: .5, Width: 3, Paint: all}},
		{"Wipe { amount: 0.5; angle: 90; soft: 2; byLine: true; " + strings.Replace(rest, "angle", "colorAngle", 1) + " }",
			textfx.Wipe{Amount: .5, Angle: 90, Soft: 2, ByLine: true, Paint: all}},
		{"Liquid { level: 0.5; wave: 4; speed: 5; foam: 3; " + colorSpeed + " }", textfx.Liquid{Level: .5, Wave: 4, Speed: 5, Foam: 3, Paint: all}},
		{"Particles { grain: petals; amount: 0.2; size: 4; reach: 9; speed: 3; inner: true; seed: 5; colors: [\"#112233\", \"#445566\"] }",
			textfx.Particles{Grain: textfx.Petals, Amount: .2, Size: 4, Reach: 9, Speed: 3, Inner: true, Seed: 5, Paint: textfx.Paint{Colors: all.Colors, Stops: []float32{}}}},
		{"Veil { amount: 0.5; size: 2; speed: 3; seed: 4; " + colorSpeed + " }", textfx.Veil{Amount: .5, Size: 2, Speed: 3, Seed: 4, Paint: all}},
		{"Flame { height: 5; heat: 0.5; speed: 3; seed: 4; " + colorSpeed + " }", textfx.Flame{Height: 5, Heat: .5, Speed: 3, Seed: 4, Paint: all}},
		{"Lightning { reach: 5; width: 1; amount: 0.2; speed: 3; seed: 4; " + colorSpeed + " }",
			textfx.Lightning{Reach: 5, Width: 1, Amount: .2, Speed: 3, Seed: 4, Paint: all}},
		{"Echo { count: 3; x: 1; y: -2; grow: 4; fade: 0.5; speed: 6; " + colorSpeed + " }", textfx.Echo{Count: 3, X: 1, Y: -2, Grow: 4, Fade: .5, Speed: 6, Paint: all}},
		{"Rough { size: 1; scale: 2; speed: 3; seed: 4 }", textfx.Rough{Size: 1, Scale: 2, Speed: 3, Seed: 4}},
		{"Pixelate { size: 3; hard: true }", textfx.Pixelate{Size: 3, Hard: true}},
	}
	lib := NewLibrary()
	seen := map[string]bool{"Effects": true}
	for _, tt := range tests {
		v := load(t, Options{Library: lib}, "a.screen", `Text { id: t; text: "a"; `+tt.src+" }")
		if got := effectsOf(v, "t"); len(got) != 1 || !reflect.DeepEqual(got[0], tt.want) {
			t.Errorf("%s\n got %+v\nwant %+v", tt.src, got, tt.want)
		}
		f, _ := Parse("", tt.src)
		seen[f.Root.Type] = true
		for _, p := range lib.Type(f.Root.Type).Props {
			if p.Doc == "" {
				t.Errorf("%s.%s is not described", f.Root.Type, p.Name)
			}
			if f.Root.Get(p.Name).Kind == NoValue && p.Name != "color" {
				t.Errorf("%s.%s is not tested", f.Root.Type, p.Name)
			}
		}
	}
	for _, typ := range lib.Types() {
		if typ.IsEffect() && !typ.IsLook() && !seen[typ.Name] {
			t.Errorf("%s is not tested", typ.Name)
		}
	}
}

// An effect without properties shows something, and a 0 in a file is a 0,
// also where textfx takes it for its default.
func TestEffectDefaults(t *testing.T) {
	v := load(t, Options{}, "a.screen", `Text {
		id: t
		Outline { }
		Glow { strength: 0 }
		Glow { }
		Reveal { }
		Move { }
		Fill { color: primary }
		Shadow { color: "#0008" }
		Effects { }
	}`)
	got := effectsOf(v, "t")
	if len(got) != 7 {
		t.Fatalf("%d effects", len(got))
	}
	if w := got[0].(textfx.Outline).Width; w != 2 {
		t.Errorf("outline is %v wide", w)
	}
	if s := got[1].(textfx.Glow).Strength; s >= 0 { // none
		t.Errorf("a glow of strength 0 has %v, want less than 0", s)
	}
	if g := got[2].(textfx.Glow); g.Strength != 0 || g.Size != 8 {
		t.Errorf("got %+v", g)
	}
	if r := got[3].(textfx.Reveal).Amount; r != 1 {
		t.Errorf("a text shows %v", r)
	}
	if m := got[4].(textfx.Move); m.Size == 0 || m.Delay != .1 {
		t.Errorf("got %+v", m)
	}
	if c := got[5].(textfx.Fill).Paint.Colors; len(c) != 1 || c[0] != DefaultLook().Colors["primary"] {
		t.Errorf("got %v", c)
	}
	if c := got[6].(textfx.Shadow).Paint.Colors; len(c) != 1 || c[0].A < .53 || c[0].A > .54 || c[0].R != 0 {
		t.Errorf("got %v", c)
	}
	if fx := load(t, Options{}, "a.screen", `Text { id: t }`); effectsOf(fx, "t") != nil {
		t.Error("a plain text has effects")
	}
}

// The words for motions, entrances and grains are those of textfx, in order.
func TestEffectChoices(t *testing.T) {
	for word, want := range map[string]textfx.Motion{"nod": textfx.Nod, "jitter": textfx.Jitter, "ripple": textfx.Ripple, "grow": textfx.Grow, "shrink": textfx.Shrink,
		"explode": textfx.Explode, "bloom": textfx.Bloom, "jelly": textfx.Jelly, "float": textfx.Float, "flip": textfx.Flip} {
		if motions[want] != word {
			t.Errorf("%s is %s", word, motions[want])
		}
	}
	for word, want := range map[string]textfx.Entrance{"focus": textfx.Focus, "spring": textfx.Spring, "turn": textfx.Turn, "scatter": textfx.Scatter, "swirl": textfx.Swirl} {
		if entrances[want] != word {
			t.Errorf("%s is %s", word, entrances[want])
		}
	}
	for word, want := range map[string]textfx.Grain{"sparkles": textfx.Sparkles, "sparks": textfx.Sparks, "snow": textfx.Snow, "confetti": textfx.Confetti,
		"bubbles": textfx.Bubbles, "dust": textfx.Dust, "petals": textfx.Petals} {
		if grains[want] != word {
			t.Errorf("%s is %s", word, grains[want])
		}
	}
	got := effectsOf(load(t, Options{}, "a.screen", `Text { id: t; Echo { count: 0 }; Echo { }; Liquid { level: 0.5; wave: 0 }; Trace { }; Veil { } }`), "t")
	want := []textfx.Effect{textfx.Echo{Count: -1}, textfx.Echo{}, textfx.Liquid{Level: .5, Wave: -1}, textfx.Trace{Amount: 1}, textfx.Veil{Amount: 1}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("\n got %+v\nwant %+v", got, want)
	}
	for _, count := range []string{"17", "-1", "1.5"} {
		_, err := Load("a.screen", Options{Files: folder("a.screen", "Text { Echo { count: "+count+" } }")})
		if err == nil || !strings.Contains(err.Error(), "count must be a whole number from 0 to 16") {
			t.Errorf("%s: got %v", count, err)
		}
	}
}

// A speed of 0 stands still, and lets the window rest.
func TestEffects_SpeedZero(t *testing.T) {
	for source, animated := range map[string]bool{
		`Glow { pulse: 1; flicker: 1; speed: 0 }`: false,
		`Glow { pulse: 1 }`:                       true,
		`Move { speed: 0 }`:                       false,
		`Move { }`:                                true,
	} {
		v := load(t, Options{}, "a.screen", "Text { id: t; "+source+" }")
		if got := textfx.Animated(effectsOf(v, "t")); got != animated {
			t.Errorf("%s: animated is %v", source, got)
		}
	}
}

// A signal changes the effects, and without one changing they are the same
// list, so that the text need not be painted again.
func TestLiveEffects(t *testing.T) {
	amount, other, tint := state.NewSignal(.25), state.NewSignal(1), state.NewSignal(widget.ColorRed)
	v := load(t, Options{Data: Data{Values: map[string]any{"load.amount": amount, "other": other, "load.tint": tint, "fixed": 3}}}, "a.screen", `Text {
		id: t
		text: other
		Reveal { amount: load.amount }
		Outline { width: fixed; color: load.tint }
		Edge { by: load.amount }
	}`, "Edge.screen", `Effects { property by; Outline { width: 1 }; Shadow { x: by } }`)
	first := effectsOf(v, "t")
	if len(first) != 4 || first[0].(textfx.Reveal).Amount != .25 || first[1].(textfx.Outline).Width != 3 || first[3].(textfx.Shadow).X != .25 {
		t.Fatalf("got %+v", first)
	}
	other.Set(2)
	if again := effectsOf(v, "t"); &again[0] != &first[0] {
		t.Error("nothing changed, and the effects are others")
	}

	text := v.Widget("t").(*primitives.TextWidget)
	ctx := widget.NewContext()
	drawn := 0
	sched := state.NewScheduler(func(w []widget.Widget) { drawn += len(w) })
	ctx.SetScheduler(sched)
	widget.MountTree(v.Root, ctx)
	amount.Set(.5)
	tint.Set(widget.ColorBlue)
	sched.Flush()
	if drawn != 1 {
		t.Errorf("%d widgets are drawn again, want the text", drawn)
	}
	now := text.CurrentEffects()
	if now[0].(textfx.Reveal).Amount != .5 || now[1].(textfx.Outline).Paint.Colors[0] != widget.ColorBlue || now[3].(textfx.Shadow).X != .5 {
		t.Errorf("got %+v", now)
	}
	if first[0].(textfx.Reveal).Amount != .25 {
		t.Error("the old list changed")
	}
	widget.UnmountTree(v.Root)
	drawn = 0
	amount.Set(.75)
	sched.Flush()
	if drawn != 0 {
		t.Error("a text that is gone still follows")
	}
}

func TestEffectForms(t *testing.T) {
	files := []string{"a.screen", `Column {
		LavaText { id: one; text: "GAME OVER"; width: 300 }
		Text { id: two; text: "b"; Glow { }; Lava { hot: "#f00"; deep: 6 }; Fill { } }
		Text { id: three; text: "c"; Fire { } }
		List { items: app.rows; Text { text: item.name; Reveal { amount: item.amount } } }
	}`,
		"LavaText.screen", `Text { property text; id: label; text: text; size: 96; Lava { hot: primary } }`,
		"Lava.screen", `Effects { property hot; property deep: 3; Fire { }; Bevel { depth: deep }; Fill { colors: [hot, "#000"] } }`,
		"Fire.screen", `Glow { property heat: 0.5; heat: heat }`}
	v := load(t, Options{Data: Data{Values: map[string]any{"app.rows": Items{{"name": "x", "amount": .5}, {"name": "y", "amount": 1}}}}}, files...)
	one, two := effectsOf(v, "one.label"), effectsOf(v, "two")
	if len(one) != 3 || len(two) != 5 || len(effectsOf(v, "three")) != 1 {
		t.Fatalf("got %+v and %+v", one, two)
	}
	if one[0].(textfx.Glow).Heat != .5 || one[1].(textfx.Bevel).Depth != 3 || one[2].(textfx.Fill).Paint.Colors[0] != DefaultLook().Colors["primary"] {
		t.Errorf("got %+v", one)
	}
	if two[2].(textfx.Bevel).Depth != 6 || two[3].(textfx.Fill).Paint.Colors[0] != widget.ColorRed {
		t.Errorf("got %+v", two)
	}
	var amounts []float32
	for _, w := range all[*primitives.TextWidget](v.Root) {
		for _, e := range w.CurrentEffects() {
			if r, ok := e.(textfx.Reveal); ok {
				amounts = append(amounts, r.Amount)
			}
		}
	}
	if !reflect.DeepEqual(amounts, []float32{.5, 1}) {
		t.Errorf("rows have %v", amounts)
	}
	if got := strings.Join(v.Files(), " "); got != "Fire.screen Lava.screen LavaText.screen" {
		t.Errorf("files %s", got)
	}

	// On its own, a file of effects shows them on its name.
	for _, name := range []string{"Lava.screen", "Fire.screen"} {
		o := Options{Files: folder(files...)}
		src := strings.Replace(files[5], "property hot;", `property hot: "#f00";`, 1)
		if name == "Fire.screen" {
			src = files[7]
		}
		f, err := Parse(name, src)
		if err != nil {
			t.Fatal(err)
		}
		v, err := Build(name, f, o)
		if err != nil {
			t.Fatal(err)
		}
		text := all[*primitives.TextWidget](v.Root)
		if len(text) != 1 || text[0].Content() != strings.TrimSuffix(name, Ext) || len(text[0].CurrentEffects()) == 0 {
			t.Errorf("%s shows %d texts", name, len(text))
		}
		if v.WidgetOf(f.Root) != v.Root || v.NodeOf(v.Root) != f.Root {
			t.Errorf("%s: the text does not stand for the file", name)
		}
	}
}

// A program adds an effect of its own, which follows its values too.
func TestOwnEffect(t *testing.T) {
	lib := NewLibrary()
	made := 0
	lib.Register(Type{Name: "Plasma", Props: []Prop{{Name: "power", Kind: KindNumber, Live: true}, {Name: "tint", Kind: KindColor}},
		Effect: func(a *Args) textfx.Effect {
			made++
			power := a.Number("power", 1)
			tint, _ := a.Color("tint")
			if power < 0 {
				a.Failf("power", "power must be 0 or more")
			}
			return textfx.Func{Reach: power, Animated: true, Color: func(p textfx.Pixel) widget.Color { return tint.WithAlpha(power * p.U) }}
		}})
	power := state.NewSignal(float32(2))
	o := Options{Library: lib, Data: Data{Values: map[string]any{"power": power}}}
	v := load(t, o, "a.screen", `Text { id: t; Plasma { power: power; tint: "#f00" } }`)
	first := effectsOf(v, "t")
	before := made
	if again := effectsOf(v, "t"); &again[0] != &first[0] || made != before {
		t.Error("the same values must give the same function")
	}
	if f := first[0].(textfx.Func); f.Reach != 2 || f.Color(textfx.Pixel{U: .25}) != widget.ColorRed.WithAlpha(.5) {
		t.Errorf("got %+v", f)
	}
	power.Set(-1) // after the check nothing can be reported, and nothing breaks
	if f := effectsOf(v, "t")[0].(textfx.Func); f.Reach != -1 {
		t.Errorf("got %+v", f)
	}
	o.Files = folder("a.screen", `Text { Plasma { power: -1 } }`)
	if _, err := Load("a.screen", o); err == nil || !strings.Contains(err.Error(), "a.screen:1:24: power must be 0 or more") {
		t.Errorf("got %v", err)
	}
	if !strings.Contains(lib.Reference(), "### Plasma") {
		t.Error("the reference lacks it")
	}
}

// engine notes how smooth the texts are that it paints.
type engine map[string]textfx.Antialias

func (e engine) Draw(t *textfx.Text, _ []textfx.Effect, _ time.Duration) (*image.RGBA, image.Point) {
	e[fmt.Sprint(len(t.Letters))] = t.Antialias
	return nil, image.Point{}
}

func TestAntialias(t *testing.T) {
	old := render.NewEffectRenderer
	defer func() { render.NewEffectRenderer = old }()
	e := engine{}
	render.NewEffectRenderer = func() render.EffectRenderer { return e }
	for _, tt := range []struct {
		settings primitives.TextSettings
		want     engine
	}{
		{primitives.TextSettings{}, engine{"1": textfx.High, "4": textfx.High}},
		{primitives.TextSettings{Antialias: textfx.Off}, engine{"1": textfx.High, "3": textfx.Off, "4": textfx.High}},
	} {
		clear(e)
		v := load(t, Options{}, "a.screen", `Column {
			Text { text: "H"; antialias: high }
			Text { text: "HH"; antialias: normal }
			Text { text: "HHH" }
			Button { text: "HHHH"; antialias: high }
			Button { text: "HHHHH"; antialias: normal }
		}`)
		offscreen.NewRenderer(400, 300, offscreen.WithTextSettings(tt.settings)).Render(v.Root)
		if !maps.Equal(e, tt.want) {
			t.Errorf("%+v: painted %v, want %v", tt.settings, e, tt.want)
		}
	}
}
