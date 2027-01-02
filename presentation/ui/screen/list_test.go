package screen

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func all[T widget.Widget](w widget.Widget) (found []T) {
	if x, ok := w.(T); ok {
		found = append(found, x)
	}
	for _, c := range w.Children() {
		found = append(found, all[T](c)...)
	}
	return found
}

func texts(w widget.Widget) string {
	found := all[*primitives.TextWidget](w)
	s := make([]string, 0, len(found))
	for _, t := range found {
		s = append(s, t.Content())
	}
	return strings.Join(s, " ")
}

// A List follows its items, also inside forms, and their actions belong to
// the row.
func TestList(t *testing.T) {
	used := ""
	row := func(name string) map[string]any {
		return map[string]any{"name": name, "use": func() { used = name }}
	}
	items := state.NewSignal(Items{row("key"), row("map")})
	files := fstest.MapFS{
		"bag.screen":  {Data: []byte(`Bag { items: game.items }`)},
		"Bag.screen":  {Data: []byte("List {\n    property items\n    items: items\n    columns: 2\n    Slot { name: item.name; use: item.use }\n}")},
		"Slot.screen": {Data: []byte("Column {\n    property name\n    property use\n    Text { text: name }\n    Button { id: use; text: \"Use\"; action: use }\n}")},
	}
	s := Open("bag.screen", Options{Files: files, Data: Data{Values: map[string]any{"game.items": items}}})
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	a := app.New()
	a.SetRoot(s)
	a.Frame()
	if got := texts(s); got != "key map" {
		t.Errorf("shows %q", got)
	}
	ctx := a.Window().Context()
	ctx.RequestFocus(all[*button.Widget](s)[1])

	items.Set(Items{row("key"), row("rope"), row("lamp")})
	a.Frame()
	if got := texts(s); got != "key rope lamp" {
		t.Errorf("after a change it shows %q", got)
	}
	buttons := all[*button.Widget](s)
	if !ctx.IsFocused(buttons[1]) {
		t.Error("the focus has left the second row")
	}
	press(a, buttons[1])
	if used != "rope" {
		t.Errorf("used %q", used)
	}

	items.Set(nil)
	a.Frame()
	if got := texts(s); got != "" {
		t.Errorf("without items it shows %q", got)
	}
}

func TestListMistakes(t *testing.T) {
	data := Data{Values: map[string]any{
		"app.items": Items{{"name": "a", "run": func() {}}}, "app.two": Items{{}, {}}, "app.none": Items{}, "app.name": "x",
	}}
	for text, want := range map[string]string{
		`List { items: app.items; Text { text: item.nam } }`:      "there is no value item.nam, did you mean item.name?",
		`List { items: app.items; Button { action: item.ran } }`:  "there is no action item.ran, did you mean item.run?",
		`List { items: app.none; Text { txt: "a" } }`:             "Text has no property txt, did you mean text?",
		`List { items: app.none; Text { text: item.any } }`:       "",
		`List { items: app.two; Text { text: "a"; align: top } }`: "align takes one of left, center, right, start, end, not top",
		`List { items: app.name; Text { text: "a" } }`:            "app.name is a string",
		`List { items: ["a"]; Text { text: "a" } }`:               "items takes the name of a list of items",
		`List { items: app.items }`:                               "List needs one widget inside",
		`Text { text: item.name }`:                                "there is no value item.name",
	} {
		f, err := Parse("a.screen", text)
		if err == nil {
			_, err = Build("a.screen", f, Options{Data: data})
		}
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s\n got %v\nwant %s", text, err, want)
		}
	}
	// An editor shows a few rows without the program.
	f, _ := Parse("a.screen", `List { items: any.items; Text { text: item.name } }`)
	v, err := Build("a.screen", f, Options{Data: Data{Preview: true}})
	if err != nil || texts(v.Root) != "{item.name} {item.name} {item.name}" {
		t.Errorf("preview: %v", err)
	}
}

func TestSafeArea(t *testing.T) {
	f, err := Parse("a.screen", `SafeArea { margin: 0.1; Stack { } }`)
	if err != nil {
		t.Fatal(err)
	}
	v, err := Build("a.screen", f, Options{})
	if err != nil {
		t.Fatal(err)
	}
	widget.LayoutChild(v.Root, widget.NewContext(), geometry.Tight(geometry.Sz(1000, 500)))
	inner := v.WidgetOf(f.Root.Kids()[0]).(interface{ Bounds() geometry.Rect }).Bounds()
	if inner != geometry.NewRect(100, 50, 800, 400) {
		t.Errorf("the child is at %v", inner)
	}
}

// A picture whose name the program changes.
func TestLiveImage(t *testing.T) {
	var file bytes.Buffer
	if err := png.Encode(&file, image.NewRGBA(image.Rect(0, 0, 8, 4))); err != nil {
		t.Fatal(err)
	}
	icon := state.NewSignal("")
	s := Open("a.screen", Options{
		Files: fstest.MapFS{"a.screen": {Data: []byte(`Image { source: game.icon; width: 32; height: 32 }`)}, "key.png": {Data: file.Bytes()}},
		Data:  Data{Values: map[string]any{"game.icon": icon}},
	})
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	a := app.New()
	a.SetRoot(s)
	for name, want := range map[string]int{"key.png": 1, "": 0} {
		icon.Set(name)
		a.Frame()
		if got := len(all[*primitives.ImageWidget](s)); got != want {
			t.Errorf("%q: %d pictures", name, got)
		}
	}
}

// press runs a button with the keyboard.
func press(a *app.App, w widget.Focusable) {
	a.Window().Context().RequestFocus(w.(widget.Widget))
	for _, kind := range []event.KeyEventType{event.KeyPress, event.KeyRelease} {
		a.HandleEvent(event.NewKeyEvent(kind, event.KeyEnter, 0, event.ModNone))
	}
}

// A List keeps the rows of items that are the same, also where they moved,
// and their actions are those of the new items.
func TestListKeepsRows(t *testing.T) {
	used := ""
	row := func(name, use string) map[string]any {
		return map[string]any{"name": name, "use": func() { used = use }}
	}
	items := state.NewSignal(Items{row("a", "a1"), row("b", "b1"), row("c", "c1")})
	f, err := Parse("a.screen", `List { items: app.items; Row { Text { text: item.name }; Button { text: "Use"; action: item.use } } }`)
	if err != nil {
		t.Fatal(err)
	}
	v, err := Build("a.screen", f, Options{Data: Data{Values: map[string]any{"app.items": items}}})
	if err != nil {
		t.Fatal(err)
	}
	a := app.New()
	a.SetRoot(v.Root)
	a.Frame()
	before := all[*primitives.TextWidget](v.Root)

	items.Set(Items{row("a", "a2"), row("x", "x2"), row("c", "c2")})
	a.Frame()
	now := all[*primitives.TextWidget](v.Root)
	if got := texts(v.Root); got != "a x c" {
		t.Fatalf("shows %q", got)
	}
	if now[0] != before[0] || now[1] == before[1] || now[2] != before[2] {
		t.Error("the rows of a and c were made anew, or that of x was not")
	}
	press(a, all[*button.Widget](v.Root)[0])
	if used != "a2" {
		t.Errorf("the kept row did the action of its old item: %q", used)
	}

	items.Set(Items{row("c", "c3"), row("a", "a3")})
	a.Frame()
	if got, moved := texts(v.Root), all[*primitives.TextWidget](v.Root); got != "c a" || moved[0] != before[2] || moved[1] != before[0] {
		t.Errorf("after moving it shows %q, kept %v", got, moved[0] == before[2] && moved[1] == before[0])
	}
	press(a, all[*button.Widget](v.Root)[0])
	if used != "c3" {
		t.Errorf("the moved row did %q", used)
	}
}
