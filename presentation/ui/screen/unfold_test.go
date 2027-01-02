package screen

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx/looks"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// What a look consists of can be written into a file, and reads back the same.
func TestUnfold(t *testing.T) {
	a, b := widget.Hex(0x112233), widget.Hex(0x445566).WithAlpha(.4)
	full := textfx.Paint{Colors: []widget.Color{a, b}, Stops: []float32{.25, .5}, Kind: textfx.Contour, Angle: 30, PerLetter: true, Speed: 2}
	list := []looks.Look{{Name: "All", Make: func(size float32, _ looks.Settings) []textfx.Effect {
		return []textfx.Effect{
			textfx.Fill{}, textfx.Fill{Paint: textfx.Solid(b)}, &textfx.Fill{Paint: full},
			textfx.Outline{Width: size / 3, Offset: -1, Soft: 4, Paint: full}, textfx.Outline{},
			textfx.Shadow{X: 1, Y: -2, Blur: 3, Spread: 4, Inner: true, Paint: full},
			textfx.Glow{Size: 1, Strength: 2, Heat: .3, Inner: true, Flicker: .4, Pulse: .5, Speed: 6, Paint: full}, textfx.Glow{Size: 5, Strength: -1, Speed: 1},
			textfx.Bevel{Depth: 1, Round: .2, Light: 3, Elevation: 4, Shine: .5, Sunken: true, Highlight: a, Shade: b, Soft: 6, Mirror: textfx.Paint{Colors: full.Colors, Stops: full.Stops, Speed: 7}},
			textfx.Bevel{Depth: 2, Mirror: textfx.Solid(a)},
			textfx.Extrude{Depth: 1, Angle: 2, Spread: 4, Shade: .3, Paint: textfx.Paint{Colors: full.Colors, Stops: full.Stops, Speed: 2}},
			textfx.Pattern{Figure: textfx.Checks, Size: 1, Amount: .2, Angle: 3, Soft: 4, Speed: 5, Paint: full}, textfx.Pattern{},
			textfx.Shine{Width: 1, Angle: 2, Every: 1500 * time.Millisecond, At: .4, Paint: full},
			textfx.Move{Motion: textfx.Bounce, Size: 1, Speed: -2, Delay: -.3}, textfx.Move{Size: 4, Speed: 1, Delay: .1},
			textfx.Reveal{Entrance: textfx.Focus, Amount: .1, Overlap: 2},
			textfx.Dissolve{Amount: .1, Size: -1, Edge: 3, Seed: 4, Paint: full},
			textfx.Glitch{Size: 1, Speed: 2, Seed: 3}, textfx.Reflection{Height: .1, Gap: 2, Opacity: .3},
			textfx.Trace{Amount: .5, Width: 3, Paint: full}, textfx.Trace{Amount: 1},
			textfx.Wipe{Amount: .5, Angle: 90, Soft: 2, ByLine: true, Paint: full},
			textfx.Liquid{Level: .5, Wave: -1, Speed: 2, Foam: 3, Paint: full},
			textfx.Particles{Grain: textfx.Petals, Amount: .2, Size: 4, Reach: 9, Speed: -1, Inner: true, Seed: 5, Paint: textfx.Paint{Colors: []widget.Color{a, b}}},
			textfx.Veil{Amount: .5, Size: 2, Speed: 3, Seed: 4, Paint: full}, textfx.Veil{Amount: 1},
			textfx.Flame{Height: 5, Heat: .5, Speed: 2, Seed: 3, Paint: full},
			textfx.Lightning{Reach: 5, Width: 1, Amount: -1, Speed: 2, Seed: 3, Paint: full},
			textfx.Echo{Count: 3, X: 1, Y: -2, Grow: 3, Fade: .5, Speed: 2, Paint: full}, textfx.Echo{Count: -1},
			textfx.Rough{Size: 1, Scale: 2, Speed: 3, Seed: 4}, textfx.Pixelate{Size: 3, Hard: true}, textfx.Pixelate{},
			textfx.Move{Motion: textfx.Flip, Size: 4, Speed: 1, Delay: .2, Every: 2 * time.Second}, textfx.Reveal{Entrance: textfx.Swirl, Amount: .5},
		}
	}}}
	for _, k := range append(list, looks.All()...) {
		t.Run(k.Name, func(t *testing.T) {
			lib := NewLibrary()
			lib.RegisterLook(k)
			v := load(t, Options{Library: lib}, "a.screen", `Text { id: t; text: "a"; size: 70; `+k.Name+` { scale: 0.5 } }`)
			nodes, err := v.Unfold(v.File.Root.Kids()[0])
			if err != nil {
				t.Fatal(err)
			}
			src := `Text { id: t; text: "a"; size: 70; `
			for _, n := range nodes {
				src += n.String() + "; "
			}
			got, want := effectsOf(load(t, Options{Library: lib}, "a.screen", src+"}"), "t"), k.Effects(35, "", nil)
			if len(got) != len(want) {
				t.Fatalf("%d effects, want %d", len(got), len(want))
			}
			for i := range want {
				if !alike(written(got[i]), written(want[i])) {
					t.Errorf("%s\n got %+v\nwant %+v", nodes[i], got[i], want[i])
				}
			}
		})
	}

	lib := NewLibrary()
	lib.RegisterLook(looks.Look{Name: "Own", Make: func(float32, looks.Settings) []textfx.Effect { return []textfx.Effect{textfx.Func{}} }})
	v := load(t, Options{Library: lib}, "a.screen", `Text { text: "a"; Own { }; Glow { } }`)
	for i, want := range []string{"Own cannot be taken apart: a Func is made by the program", "Glow is not a look"} {
		if _, err := v.Unfold(v.File.Root.Kids()[i]); err == nil || err.Error() != want {
			t.Errorf("got %v, want %s", err, want)
		}
	}
}

// written returns an effect with what textfx takes for the same.
func written(fx textfx.Effect) reflect.Value {
	switch e := fx.(type) {
	case *textfx.Fill:
		fx = *e
	case textfx.Glow:
		if e.Speed == 0 { // once per second
			e.Speed = 1
		}
		fx = e
	case textfx.Move:
		if e.Speed == 0 {
			e.Speed = 1
		}
		if e.Delay == 0 {
			e.Delay = .1
		}
		fx = e
	case textfx.Extrude:
		e.Paint.Kind, e.Paint.Angle = 0, 0 // mean nothing
		fx = e
	case textfx.Bevel:
		e.Mirror.Kind, e.Mirror.Angle = 0, 0
		fx = e
	}
	return reflect.ValueOf(fx)
}

// alike compares effects, up to the rounding of a file.
func alike(a, b reflect.Value) bool {
	if a.Type() != b.Type() {
		return false
	}
	switch a.Kind() {
	case reflect.Float32:
		return math.Abs(a.Float()-b.Float()) < .003
	case reflect.Struct:
		for i := range a.NumField() {
			if !alike(a.Field(i), b.Field(i)) {
				return false
			}
		}
		return true
	case reflect.Slice:
		for i := range min(a.Len(), b.Len()) {
			if !alike(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return a.Len() == b.Len()
	}
	return reflect.DeepEqual(a.Interface(), b.Interface())
}

// A default that a file sets gives the same effect as none.
func TestDefaultOf(t *testing.T) {
	lib := NewLibrary()
	lib.Register(Type{Name: "Own", Props: []Prop{{Name: "size", Kind: KindNumber}}, Effect: func(*Args) textfx.Effect { return textfx.Glow{} }})
	known := 0
	for _, typ := range lib.Types() {
		if typ.Effect == nil {
			continue
		}
		for _, p := range typ.Props {
			v := typ.DefaultOf(p.Name)
			if v.Kind == NoValue {
				continue
			}
			known++
			src := "Text { text: \"a\"; " + typ.Name + " { " + p.Name + ": " + v.String() + " } }"
			f, err := Parse("a.screen", src)
			if err == nil {
				_, err = Build("a.screen", f, Options{Library: lib})
			}
			if err != nil {
				t.Errorf("%s: %v", src, err)
			}
		}
	}
	if known < 60 {
		t.Errorf("only %d defaults are known", known)
	}
	for _, c := range [][3]string{{"Glow", "size", "8"}, {"Glow", "inner", "false"}, {"Fill", "kind", "linear"}, {"Fill", "color", ""}, {"Glow", "nothing", ""}, {"Own", "size", ""}, {"Text", "size", ""}} {
		if got := lib.Type(c[0]).DefaultOf(c[1]).String(); got != c[2] {
			t.Errorf("%s of %s is %q, want %q", c[1], c[0], got, c[2])
		}
	}
}
