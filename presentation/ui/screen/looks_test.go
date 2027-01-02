package screen

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx/looks"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// withLook returns a library with a look that is an outline of a tenth of the
// font size, and a fill.
func withLook() *Library {
	l := NewLibrary()
	l.RegisterLook(looks.Look{Name: "Brass", Doc: "A test look.", Make: func(size float32, _ looks.Settings) []textfx.Effect {
		return []textfx.Effect{textfx.Outline{Width: size / 10}, textfx.Fill{}}
	}})
	return l
}

// widths returns the widths of the outlines, and -1 for other effects.
func widths(all []textfx.Effect) []float32 {
	var w []float32
	for _, e := range all {
		if o, ok := e.(textfx.Outline); ok {
			w = append(w, o.Width)
		} else {
			w = append(w, -1)
		}
	}
	return w
}

func TestLooks(t *testing.T) {
	scale := state.NewSignal(1.0)
	o := Options{Library: withLook(), Data: Data{Values: map[string]any{"scale": scale}}}
	v := load(t, o, "a.screen", `Column {
		Text { id: plain; text: "a"; size: 50; Brass { } }
		Text { id: mixed; text: "a"; size: 50; Glow { }; Brass { scale: scale }; Outline { width: 1 } }
		Text { id: none; text: "a"; size: 50; Brass { scale: 0 } }
		Text { id: styled; text: "a"; style: display; Brass { } }
		Button { id: button; text: "a"; size: large; Brass { scale: 10 } }
		Text { id: form; text: "a"; size: 50; Both { by: scale } }
	}`, "Both.screen", `Effects { property by; Brass { scale: by }; Glow { } }`)
	expect := func(id string, want ...float32) {
		t.Helper()
		if got := widths(effectsOf(v, id)); !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", id, got, want)
		}
	}
	expect("plain", 5, -1)
	expect("mixed", -1, 5, -1, 1)
	expect("none")
	expect("styled", DefaultLook().Text["display"].Size/10, -1)
	expect("form", 5, -1, -1)
	scale.Set(2)
	expect("mixed", -1, 10, -1, 1)
	expect("form", 10, -1, -1)
	scale.Set(-1)
	expect("mixed", -1, 1)

	// The look grows with the text of a button, and with a size that the
	// program changes.
	size := DefaultLook().Button.(button.LayoutMetrics).ButtonFontSize(button.Large)
	want := widget.PaintOverflow(button.New(button.Effects(textfx.Outline{Width: size})))
	if got := widget.PaintOverflow(v.Widget("button")); got != want {
		t.Errorf("the outline of the button reaches %v outside, want %v", got, want)
	}
	text := v.Widget("plain").(*primitives.TextWidget)
	before := text.CurrentEffects()
	if again := text.CurrentEffects(); &again[0] != &before[0] {
		t.Error("nothing changed, and the effects are others")
	}
	text.FontSize(80)
	expect("plain", 8, -1)
}

// A form or a type of the program wins over a look with its name.
func TestLooks_Names(t *testing.T) {
	lib := withLook()
	form := `Effects { Brass { scale: 2 }; Outline { width: 1 } }`
	for name, tt := range map[string]struct {
		files []string
		want  []float32
	}{
		"look":             {nil, []float32{5, -1}},
		"form":             {[]string{"Brass.screen", `Effects { Outline { width: 3 } }`}, []float32{3}},
		"form with a look": {[]string{"Brass.screen", form}, []float32{10, -1, 1}},
	} {
		v := load(t, Options{Library: lib}, append([]string{"a.screen", `Text { id: t; text: "a"; size: 50; Brass { } }`}, tt.files...)...)
		if got := widths(effectsOf(v, "t")); !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %v, want %v", name, got, tt.want)
		}
	}
	// The file of that form on its own.
	v := load(t, Options{Library: lib}, "Brass.screen", form)
	if got := widths(all[*primitives.TextWidget](v.Root)[0].CurrentEffects()); !slices.Equal(got, []float32{19.2, -1, 1}) {
		t.Errorf("the form on its own has %v", got)
	}

	lib.Register(Type{Name: "Brass", Effect: func(*Args) textfx.Effect { return textfx.Outline{Width: 9} }})
	lib.RegisterLook(looks.Look{Name: "Brass", Make: func(float32, looks.Settings) []textfx.Effect { return nil }})
	lib.RegisterLook(looks.Look{Name: "Glow", Make: func(float32, looks.Settings) []textfx.Effect { return nil }})
	if lib.Type("Brass").IsLook() || lib.Type("Glow").IsLook() {
		t.Error("a look took the place of a type")
	}
}

func TestLooks_Mistakes(t *testing.T) {
	for src, want := range map[string]string{
		`Text { Bras { } }`:                                             "there is no widget Bras, did you mean Brass?",
		`Text { Brass { scale: -1 } }`:                                  "scale cannot be less than 0",
		`Text { Brass { width: 1 } }`:                                   "Brass has no property width",
		`Text { Brass { Glow { } } }`:                                   "Brass cannot have anything inside",
		`Column { Brass { } }`:                                          "Brass is an effect, and stands only inside a Text or a Button",
		`Text { antialias: best }`:                                      "antialias takes one of normal, high, off",
		`Text { Bevel { mirror: "#fff" } }`:                             "mirror takes a list of colors",
		`Text { Bevel { mirror: ["#fff", "#000"]; mirrorStops: [0] } }`: "mirrorStops needs a number for each of the colors",
	} {
		_, err := Load("a.screen", Options{Library: withLook(), Files: folder("a.screen", src)})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %s", src, err, want)
		}
	}
	doc := withLook().Reference()
	if !strings.Contains(doc, "## Looks") || !strings.Contains(doc, "### Brass\n\nA test look.") {
		t.Error("the reference does not list the look")
	}
}

// tin is a look with one option of each kind, and effects that show them.
var tin = looks.Look{
	Name: "Tin", Doc: "A metal.", Group: "Metal",
	Options: []looks.Option{
		{Name: "shine", Doc: "How bright it is.", Kind: looks.Number, Min: 0, Max: 2, Default: float32(.5)},
		{Name: "rim", Kind: looks.Color, Default: widget.ColorBlack},
		{Name: "dents", Kind: looks.Switch, Default: false},
		{Name: "finish", Kind: looks.Choice, Choices: []string{"matte", "polished"}, Default: "matte"},
	},
	Presets: []looks.Preset{{Name: "new"}, {Name: "old", Doc: "With dents.", Settings: looks.Settings{"shine": float32(.1), "dents": true}}},
	Make: func(size float32, s looks.Settings) []textfx.Effect {
		e := textfx.Outline{Width: s["shine"].(float32), Offset: size, Paint: textfx.Solid(s["rim"].(widget.Color))}
		if s["dents"].(bool) {
			e.Soft = 1
		}
		if s["finish"] == "polished" {
			e.Soft += 2
		}
		return []textfx.Effect{e}
	},
}

func TestLookOptions(t *testing.T) {
	lib := NewLibrary()
	lib.RegisterLook(tin)
	shine, rim := state.NewSignal(1.5), state.NewSignal(widget.ColorRed)
	v := load(t, Options{Library: lib, Data: Data{Values: map[string]any{"shine": shine, "app.rim": rim}}}, "a.screen", `Column {
		Text { id: plain; size: 10; Tin { } }
		Text { id: old; size: 10; Tin { preset: old } }
		Text { id: over; size: 10; Tin { preset: old; shine: 0; dents: false; finish: polished; rim: "#f00"; scale: 2 } }
		Text { id: live; size: 10; Tin { preset: old; shine: shine; rim: app.rim } }
		Text { id: form; size: 10; Worn { much: shine } }
	}`, "Worn.screen", `Tin { property much; preset: old; shine: much }`)
	check := func(id string, shine, size, soft float32, rim widget.Color) {
		t.Helper()
		want := []textfx.Effect{textfx.Outline{Width: shine, Offset: size, Soft: soft, Paint: textfx.Solid(rim)}}
		if got := effectsOf(v, id); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", id, got, want)
		}
	}
	check("plain", .5, 10, 0, widget.ColorBlack)
	check("old", .1, 10, 1, widget.ColorBlack)
	check("over", 0, 20, 2, widget.ColorRed)
	check("live", 1.5, 10, 1, widget.ColorRed)
	check("form", 1.5, 10, 1, widget.ColorBlack)
	shine.Set(7) // a value of the program is kept within the limits
	rim.Set(widget.ColorBlue)
	check("live", 2, 10, 1, widget.ColorBlue)
	check("form", 2, 10, 1, widget.ColorBlack)

	if k := lib.Type("Tin").TextLook(); k == nil || k.Group != "Metal" || lib.Type("Glow").TextLook() != nil {
		t.Errorf("got the look %v", k)
	}
	doc := lib.Reference()
	for _, want := range []string{
		"### Tin\n\nA metal. Group: Metal.",
		"| `preset` | new, old | Settings that go together. old: With dents. The default is new. |",
		"| `shine` | a number, or a value's name | How bright it is. From 0 to 2. The default is 0.5. |",
		"| `rim` | a color such as \"#ff8800\", or a value's name | The default is #000000. |",
		"| `dents` | true or false | The default is false. |",
		"| `finish` | matte, polished | The default is matte. |",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the reference lacks %s", want)
		}
	}
	for src, want := range map[string]string{
		"shine: 3":        "shine must be from 0 to 2, not 3",
		"shine: -0.5":     "shine must be from 0 to 2, not -0.5",
		"preset: ancient": "preset takes one of new, old",
		"finish: wet":     "finish takes one of matte, polished",
		"dents: 1":        "dents takes true or false",
		"shiny: 1":        "did you mean shine?",
	} {
		_, err := Load("a.screen", Options{Library: lib, Files: folder("a.screen", "Text { Tin { "+src+" } }")})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %s", src, err, want)
		}
	}
}

// A look that cannot be used is a mistake of the program.
func TestRegisterLook_Panics(t *testing.T) {
	option := func(o looks.Option) func(*looks.Look) {
		return func(k *looks.Look) { k.Options = append(slices.Clone(k.Options), o) }
	}
	for name, change := range map[string]func(*looks.Look){
		`an option called "preset"`:                         option(looks.Option{Name: "preset", Kind: looks.Switch, Default: true}),
		`an option called "scale"`:                          option(looks.Option{Name: "scale", Kind: looks.Number, Max: 1, Default: float32(1)}),
		`an option called "shine"`:                          option(looks.Option{Name: "shine", Kind: looks.Switch, Default: true}),
		`an option called "two b"`:                          option(looks.Option{Name: "two b", Kind: looks.Switch, Default: true}),
		`an option called ""`:                               option(looks.Option{Kind: looks.Switch, Default: true}),
		`an option glow that cannot have its default, 2`:    option(looks.Option{Name: "glow", Kind: looks.Number, Max: 1, Default: float32(2)}),
		`an option blur that cannot have its default, 1`:    option(looks.Option{Name: "blur", Kind: looks.Number, Max: 1, Default: 1}),
		`an option side that cannot have its default, left`: option(looks.Option{Name: "side", Kind: looks.Choice, Default: "left"}),
		`a preset called "new"`:                             func(k *looks.Look) { k.Presets = append(slices.Clone(k.Presets), looks.Preset{Name: "new"}) },
		`has no Make`:                                       func(k *looks.Look) { k.Make = nil },
	} {
		func() {
			defer func() {
				if got := fmt.Sprint(recover()); !strings.Contains(got, "screen: the look Tin ") || !strings.Contains(got, name) {
					t.Errorf("got %s, want %s", got, name)
				}
			}()
			k := tin
			change(&k)
			NewLibrary().RegisterLook(k)
		}()
	}
}
