package screen

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/core/slider"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func folder(files ...string) fstest.MapFS {
	m := fstest.MapFS{}
	for i := 0; i < len(files); i += 2 {
		m[files[i]] = &fstest.MapFile{Data: []byte(files[i+1])}
	}
	return m
}

func load(t *testing.T, o Options, files ...string) *View {
	t.Helper()
	o.Files = folder(files...)
	v, err := Load(files[0], o)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func layout(v *View, w, h float32) {
	widget.LayoutChild(v.Root, widget.NewContext(), geometry.Tight(geometry.Sz(w, h)))
}

func TestMistakes(t *testing.T) {
	data := Data{
		Values:  map[string]any{"player.hp": state.NewSignal(1.0), "player.name": state.NewSignal("Ada"), "player.rows": Items{}, "fixed": 3},
		Actions: map[string]func(){"game.resume": func() {}},
		Text:    func(k string) (string, bool) { return "Resume", k == "menu.resume" },
	}
	for _, c := range []struct{ src, want string }{
		{`Colum { }`, "a.screen:1:1: there is no widget Colum, did you mean Column?"},
		{`Column { pading: 3 }`, "a.screen:1:10: Column has no property pading, did you mean padding?"},
		{"Column {\n    gap: wide\n}", "a.screen:2:10: gap takes a number, not wide"},
		{`Column { align: centre }`, "a.screen:1:17: align takes one of start, center, end, stretch, not centre, did you mean center?"}, //nolint:misspell // the mistake it finds
		{`Column { gap: 1; gap: 2 }`, "a.screen:1:18: gap is set twice"},
		{`Column { style: panl }`, "a.screen:1:17: there is no container style panl, did you mean panel?"},
		{`Text { style: titel }`, "a.screen:1:15: there is no text style titel, did you mean title?"},
		{`Text { color: primry }`, "a.screen:1:15: there is no color primry, did you mean primary?"},
		{`Text { text: player.hq }`, "a.screen:1:14: there is no value player.hq, did you mean player.hp?"},
		{`Text { text: "a"; textKey: "menu.resume" }`, "a.screen:1:28: use text or textKey, not both"},
		{`Text { textKey: "menu.rsume" }`, `a.screen:1:17: there is no text for "menu.rsume"`},
		{`Text { text: "a"; format: "gold" }`, "a.screen:1:27: format needs {} where the value goes"},
		{`Text { Text { } }`, "a.screen:1:8: Text takes only effects inside, such as Shadow, and Text is a widget"},
		{`Button { Text { } }`, "a.screen:1:10: Button takes only effects inside, such as Shadow, and Text is a widget"},
		{`Icon { Text { } }`, "a.screen:1:8: Icon cannot have widgets inside"},
		{`Column { Shadow { } }`, "a.screen:1:10: Shadow is an effect, and stands only inside a Text or a Button"},
		{`Shadow { Glow { } }`, "a.screen:1:10: Shadow cannot have anything inside"},
		{`Scroll { Fire { } }`, "a.screen:1:10: Fire is an effect, and stands only inside a Text or a Button"},
		{`List { items: player.rows; Shadow { } }`, "a.screen:1:28: Shadow is an effect, and stands only inside a Text or a Button"},
		{`Text { Effects { Glow { }; Button { } } }`, "a.screen:1:28: Effects takes only effects inside, such as Shadow, and Button is a widget"},
		{`Text { Bar { hp: 1 } }`, "a.screen:1:8: Text takes only effects inside, such as Shadow, and Bar is a widget"},
		{`Text { weight: 1200 }`, "a.screen:1:16: weight is from 1 to 1000, such as 400 for regular and 700 for bold"},
		{`Text { wrap: 1 }`, "a.screen:1:14: wrap takes true or false, not 1"},
		{`Text { Shadw { } }`, "a.screen:1:8: there is no widget Shadw, did you mean Shadow?"},
		{`Text { Shadow { width: 3 } }`, "a.screen:1:17: Shadow has no property width"},
		{`Text { Shadow { id: a } }`, "a.screen:1:17: Shadow has no property id"},
		{`Text { Fire { heat: 1; anchor: top } }`, "a.screen:1:24: Fire has no property anchor"},
		{`Text { Fire { } }`, "a.screen:1:8: Fire needs heat"},
		{`Text { Fire { heat: "x" } }`, `a.screen:1:21: heat takes a number, not "x"`},
		{`Text { Fire { heat: 1; Glow { } } }`, "a.screen:1:24: Fire cannot have anything inside"},
		{`Text { LoopFire { } }`, "contains itself"},
		{`Text { Glow { strength: player.hq } }`, "a.screen:1:25: there is no value player.hq, did you mean player.hp?"},
		{`Text { Glow { speed: player.hp } }`, "a.screen:1:22: speed takes a number, not player.hp"},
		{`Text { Fill { colors: "#fff" } }`, `a.screen:1:23: colors takes a list of colors, not "#fff"`},
		{`Text { Fill { colors: [] } }`, "a.screen:1:23: colors takes a list of colors, not []"},
		{`Text { Fill { colors: ["#fff", primry] } }`, "a.screen:1:32: there is no color primry, did you mean primary?"},
		{`Text { Fill { colors: ["#fff", "red"] } }`, `a.screen:1:32: colors takes a color such as "#ff8800", not "red"`},
		{`Text { Fill { color: "#fff"; colors: ["#fff"] } }`, "a.screen:1:38: use color or colors, not both"},
		{`Text { Fill { colors: ["#fff", "#000"]; stops: [0, "1"] } }`, `a.screen:1:48: stops takes a list of numbers, not [0, "1"]`},
		{`Text { Fill { colors: ["#fff", "#000"]; stops: [0] } }`, "a.screen:1:48: stops needs a number for each of the colors, 2 instead of 1"},
		{`Text { Fill { colors: ["#fff", "#000"]; stops: [1, 0] } }`, "a.screen:1:48: stops must go up, from 0 to 1"},
		{`Text { Glitch { seed: 0.5 } }`, "a.screen:1:23: seed must be a whole number from 0"},
		{`Scroll { }`, "a.screen:1:1: Scroll needs one widget inside, and has 0"},
		{`Button { action: game.resum }`, "a.screen:1:18: there is no action game.resum, did you mean game.resume?"},
		{`Slider { value: player.name }`, "a.screen:1:17: value takes a number, and player.name is a "},
		{`Slider { value: fixed }`, "a.screen:1:17: fixed cannot be changed, and value would change it"},
		{`Slider { min: 2 }`, "a.screen:1:1: max must be greater than min"},
		{`Column { width: -1 }`, "a.screen:1:17: width cannot be less than 0"},
		{`Column { id: a; Text { id: a } }`, "the id a is used twice"},
		{`Column { Bar { } }`, "a.screen:1:10: Bar needs hp"},
		{`Column { Bar { hp: "x" } }`, `a.screen:1:20: value takes a number, not "x"`},
		{`Column { Bar { hp: 1; hq: 1 } }`, "a.screen:1:23: Bar has no property hq, did you mean hp?"},
		{`Column { Loop { } }`, "contains itself"},
		{`Column { a { } }`, "a.screen:1:10: "},
		{`Column { Text { property x: 1 } }`, "a.screen:1:17: a property is declared in the outermost widget of a file"},
		{`Image { source: "no.png" }`, "a.screen:1:17: cannot show no.png"},
		{`Icon { name: "seting" }`, `a.screen:1:14: there is no icon "seting"`},
		{`Column { property size; gap: size }`, "size needs a default to be shown on its own"},
	} {
		_, err := Load("a.screen", Options{Data: data, Files: folder("a.screen", c.src,
			"Bar.screen", `ProgressBar { property hp; value: hp }`, "Loop.screen", `Column { Loop { } }`,
			"Fire.screen", `Effects { property heat; Glow { heat: heat } }`, "LoopFire.screen", `Effects { LoopFire { }; LoopFire { } }`)})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s\n got %v\nwant %s", c.src, err, c.want)
		}
	}
}

func TestAllMistakesAreReported(t *testing.T) {
	_, err := Load("a.screen", Options{Files: folder("a.screen", "Column {\n gap: x\n Tex { }\n Text { size: \"a\" }\n}")})
	var e Errors
	if !errors.As(err, &e) || len(e) != 3 || e[0].Pos.Line != 2 || e[2].Pos.Line != 4 {
		t.Fatalf("got %v", err)
	}
}

// A name of a program works in both directions: what it shows follows the
// value, and what the user changes goes back to it.
func TestLiveValues(t *testing.T) {
	hp, volume, rich, ran := state.NewSignal(3), state.NewSignal(0.5), state.NewSignal(false), 0
	v := load(t, Options{Data: Data{
		Values:  map[string]any{"hp": hp, "volume": volume, "rich": rich},
		Actions: map[string]func(){"go": func() { ran++ }},
	}}, "a.screen", `Column {
		Text { id: hp; text: hp; format: "{} HP" }
		Text { id: gold; text: "gold"; visible: rich }
		Slider { id: volume; value: volume }
		Button { id: go; text: "Go"; action: go }
	}`)
	text := v.Widget("hp").(*primitives.TextWidget)
	layout(v, 400, 300)
	if got := text.AccessibilityLabel(); got != "3 HP" {
		t.Errorf("text is %q", got)
	}
	hp.Set(4)
	if got := text.AccessibilityLabel(); got != "4 HP" {
		t.Errorf("text is %q after the value changed", got)
	}
	s := v.Widget("volume").(*slider.Widget)
	key := func(w widget.Widget, k event.Key) {
		ctx := widget.NewContext()
		ctx.RequestFocus(w)
		w.(interface{ SetFocused(bool) }).SetFocused(true)
		w.Event(ctx, event.NewKeyEvent(event.KeyPress, k, 0, 0))
		w.Event(ctx, event.NewKeyEvent(event.KeyRelease, k, 0, 0))
	}
	key(s, event.KeyEnd)
	if volume.Get() != 1 {
		t.Errorf("volume is %v after End", volume.Get())
	}
	key(v.Widget("go"), event.KeyEnter)
	if ran != 1 {
		t.Errorf("the action ran %d times", ran)
	}
}

func TestForms(t *testing.T) {
	v := load(t, Options{Data: Data{Values: map[string]any{"player.hp": state.NewSignal(0.25)}}},
		"a.screen", `Column {
			Bar { id: one; hp: player.hp; title: "Health"; width: 200 }
			Bar { id: two; hp: 1 }
		}`,
		"Bar.screen", `Column { property hp; property title: "Bar"; Text { id: title; text: title; style: title }; ProgressBar { id: bar; value: hp } }`)
	for id, want := range map[string]string{"one.title": "Health", "two.title": "Bar"} {
		w, ok := v.Widget(id).(*primitives.TextWidget)
		if !ok {
			t.Fatalf("no %s", id)
		}
		if got := w.AccessibilityLabel(); got != want {
			t.Errorf("%s is %q, want %q", id, got, want)
		}
	}
	layout(v, 400, 300)
	one := v.File.Root.Items[0].Child
	if got := v.WidgetOf(one).(interface{ Bounds() geometry.Rect }).Bounds().Width(); got != 200 {
		t.Errorf("the form is %v wide", got)
	}
	if v.NodeOf(v.Widget("one.bar")) != one {
		t.Error("a widget in a form does not lead to the form's node")
	}
}

func TestPreviewNeedsNoProgram(t *testing.T) {
	v := load(t, Options{Data: Data{Preview: true}}, "a.screen", `Column {
		property title
		Text { id: title; text: title }
		Text { id: hp; text: player.hp }
		Slider { value: audio.music }
		Checkbox { text: "x"; checked: video.full }
		TextField { value: player.name }
		Dropdown { items: video.modes; selected: video.mode }
		Button { textKey: "menu.resume"; action: game.resume; enabled: game.ready }
		Text { text: "here"; visible: player.rich }
	}`)
	if got := v.Widget("hp").(*primitives.TextWidget).AccessibilityLabel(); got != "{player.hp}" {
		t.Errorf("text is %q", got)
	}
	layout(v, 400, 600)
}

func TestHiddenWidgetTakesNoSpace(t *testing.T) {
	show := state.NewSignal(false)
	v := load(t, Options{Data: Data{Values: map[string]any{"show": show}}}, "a.screen", `Column {
		gap: 10
		Spacer { id: a; height: 20 }
		Spacer { height: 30; visible: show }
		Spacer { id: c; height: 20 }
	}`)
	c := v.WidgetOf(v.File.Root.Items[3].Child).(*primitives.SizedWidget)
	layout(v, 100, 200)
	if y := c.Position().Y; y != 30 {
		t.Errorf("c is at %v, want 30", y)
	}
}

// Every widget and every choice of the reference can be made and drawn.
func TestEveryWidgetDraws(t *testing.T) {
	var pic bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := range 16 {
		img.Set(i%4, i/4, color.RGBA{255, 0, 0, 255})
	}
	if err := png.Encode(&pic, img); err != nil {
		t.Fatal(err)
	}
	for _, typ := range NewLibrary().Types() {
		for _, p := range append(typ.common(), typ.Props...) {
			values := map[Kind][]string{
				KindNumber: {"0.5"}, KindText: {`"{}"`}, KindKey: {`"k"`}, KindBool: {"true", "false"}, KindChoice: p.Choices,
				KindColor: {`"#f80"`, "primary"}, KindSize: {"30", "fill", "hug"}, KindSides: {"4", "[1, 2]", "[1, 2, 3, 4]"},
				KindTexts: {`["a", "b"]`}, KindColors: {`["#f80", primary]`}, KindNumbers: {"[0.5]"}, KindAction: {"act"}, KindID: {"me"}, KindBoxStyle: {"panel"}, KindTextStyle: {"title"},
			}[p.Kind]
			for _, value := range values {
				src := typ.Name + " { "
				need := map[string]string{"Icon": `name: "close"`, "Image": `source: "p.png"`, "Shape": `path: "M0 0 H9 V9 Z"`}[typ.Name]
				switch {
				case p.Name == "selected" && p.Kind == KindNumber:
					value = "0"
				case p.Name == "minCellWidth", p.Name == "cellWidth", p.Name == "cellHeight", p.Name == "rowHeight":
					value = "32"
				case p.Name == "maxColumns", p.Name == "columns", p.Name == "seed", p.Name == "count", p.Name == "segments":
					value = "3"
				case p.Name == "weight" && typ.Name == "Text":
					value = "600"
				case typ.IsLook() && p.Kind == KindNumber && p.Name != "scale":
					for _, o := range typ.TextLook().Options {
						if o.Name == p.Name {
							value = fmt.Sprint(o.Max)
						}
					}
				case p.Name == "stops":
					src += `color: "#fff"; `
				case p.Name == "mirrorStops":
					src += `mirror: ["#fff"]; `
				case p.Name == "name":
					value = `"close"`
				case p.Name == iconsProp:
					src += `items: ["One","Two","Three"]; cellHeight: 80; `
					value = `["p.png", "", "p.png"]`
				case p.Name == "source":
					value = `"p.png"`
				case p.Name == "path":
					value = `"M0 0 H9 V9 Z"`
				case p.Name == "viewBox":
					src, value = src+need+"; ", "[20, 10]"
				case need != "":
					src += need + "; "
				}
				src += p.Name + ": " + value
				switch typ.Children {
				case OneChild, ManyChildren:
					src += `; Text { text: "x" }`
				case EffectChildren:
					src += `; Shadow { y: 2 }`
				}
				src += " }"
				switch p.Name {
				case "xTarget", "yTarget", "xAlign", "yAlign":
					src = "Relative { Text { id: me }; " + src + " }"
				}
				files := folder("a.screen", src)
				files["p.png"] = &fstest.MapFile{Data: pic.Bytes()}
				v, err := Load("a.screen", Options{Files: files, Data: Data{Preview: true}})
				if err != nil {
					t.Errorf("%s }: %v", src, err)
					continue
				}
				offscreen.NewRenderer(120, 80).Render(v.Root)
			}
		}
	}
}

// Typing opens a searchable menu and finds in it.
func TestDropdown_Searchable(t *testing.T) {
	city := state.NewSignal(-1)
	v := load(t, Options{Data: Data{Values: map[string]any{"app.city": city}}}, "a.screen",
		`Dropdown { id: cities; items: ["Lisbon", "São Paulo", "Porto"]; selected: app.city; searchable: true }`)
	w := offscreen.NewWindow(v.Root)
	defer w.Close()
	w.Resize(300, 400, 1)
	w.Draw()
	window := w.Window()
	window.Context().RequestFocus(v.Widget("cities"))
	for _, r := range "sao" {
		window.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyUnknown, r, 0))
	}
	window.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyEnter, 0, 0))
	if city.Get() != 1 {
		t.Errorf("chose %d", city.Get())
	}
}
