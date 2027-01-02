package screen

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

const adaptive = `// A list beside what is chosen, or above it.
Row {
    id: root
    gap: 24

    // Phones, and half a window.
    when width < 600 {
        direction: vertical
        gap: 8 // tight
    }

    when width < 400 and portrait { padding: 4 }

    Column { id: list; width: 25%; when width < 600 { width: fill }; height: 100 }
    TextField { id: name; width: fill }
}
`

func TestWhen_Format(t *testing.T) {
	f, err := Parse("a.screen", adaptive)
	if err != nil {
		t.Fatal(err)
	}
	if got := Format(f); got != adaptive {
		t.Errorf("got:\n%s\nwant:\n%s", got, adaptive)
	}
	c := f.Root.Clone()
	c.Items[2].When.Values.Set("gap", NumberValue(9))
	c.Items[2].When.Tests[0].Name = "height"
	if got := Format(f); got != adaptive {
		t.Error("a clone shares a block")
	}
	f.Root.Set("align", NameValue("center"))
	if got := Format(f); !strings.Contains(got, "gap: 24\n    align: center\n") {
		t.Errorf("a new value goes before the blocks:\n%s", got)
	}
}

func TestWhen_Mistakes(t *testing.T) {
	for src, want := range map[string]string{
		`Row { when width { gap: 8 } }`:                        "1:18: expected < or > after width, found {",
		`Row { when size < 3 { gap: 8 } }`:                     "1:12: when takes width, height, portrait or landscape, not size",
		`Row { when width < fill { gap: 8 } }`:                 "1:20: width is compared with a number, such as 600",
		`Row { when portrait { Text {} } }`:                    "1:23: when has only values, such as gap: 8; for other widgets give them visible",
		`Row { when portrait { property a: 1 } }`:              "1:23: a property is declared outside of when",
		`Row { when portrait { id: a } }`:                      "1:23: a widget has the same id at all sizes",
		`Row { when portrait { gap: 8`:                         "1:7: when has no closing }",
		`Row { when width < 600 { gpa: 8 } }`:                  "1:26: Row has no property gpa, did you mean gap?",
		`Row { when width < 400 and height < 400 { gpa: 8 } }`: "Row has no property gpa",
		`Row { when width > 900 and portrait { gpa: 8 } }`:     "Row has no property gpa",
		`Row { when height > 1500 and landscape { gpa: 8 } }`:  "Row has no property gpa",
		`Row { when width > 5.2 and width < 5.3 { gpa: 8 } }`:  "Row has no property gpa",
		`Row { when height >= 900 { gap: wide } }`:             "1:33: gap takes a number, not wide",
		`Row { when portrait { gap: 8; gap: 9 } }`:             "1:31: gap is set twice",
		`Row { width: -5% }`:                                   "1:16: expected ; or a new line, found %",
		`Row { gap: 5% }`:                                      "1:12: gap takes a number, not 5%",
		`Column { Card { when width < 600 { title: 3 } } }`:    "1:43: text takes a text, not 3",
		`Column { Card { when width < 600 { titel: "x" } } }`:  "1:36: Card has no property titel, did you mean title?",
		`Column { Narrow {} }`:                                 "Narrow.screen:1:34: gap takes a number, not wide",
	} {
		files := fstest.MapFS{"a.screen": {Data: []byte(src)},
			"Card.screen":   {Data: []byte(`Text { property title: "Card"; text: title }`)},
			"Narrow.screen": {Data: []byte(`Column { when width < 300 { gap: wide } }`)}}
		_, err := Load("a.screen", Options{Files: files})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %s", src, err, want)
		}
	}
}

func TestWhen_Wins(t *testing.T) {
	v := build1(t, `Row { when width > 100 { gap: 1 }; gap: 24; when landscape { gap: 2 }; when height > 900 { gap: 3 } }`, geometry.Sz(800, 600))
	if got := v.Root.(*primitives.SizedWidget).Child().(*primitives.BoxWidget).Style().Gap; got != 2 {
		t.Errorf("gap is %v, want that of the last block that applies, 2", got)
	}
	for size, want := range map[geometry.Size]bool{{Width: 900, Height: 600}: true, {Width: 800, Height: 900}: false, {Width: 1000, Height: 901}: false, {Width: 90, Height: 60}: false} {
		if v.Suits(size) != want {
			t.Errorf("suits %v: %v", size, !want)
		}
	}
}

func build1(t *testing.T, src string, size geometry.Size) *View {
	t.Helper()
	f, err := Parse("a.screen", src)
	if err != nil {
		t.Fatal(err)
	}
	v, err := Build("a.screen", f, Options{Size: size})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestScreen_Adapts(t *testing.T) {
	s := Open("a.screen", Options{Files: fstest.MapFS{"a.screen": {Data: []byte(adaptive)}}})
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	loads := 0
	s.OnLoad = func(error) { loads++ }
	w := offscreen.NewWindow(s)
	defer w.Close()
	at := func(width, height int) (list, field geometry.Rect) { //nolint:unparam // some sizes only load another layout
		w.Resize(width, height, 1)
		w.Draw()
		return s.View().WidgetOf(s.View().File.Root.Kids()[0]).(interface{ Bounds() geometry.Rect }).Bounds(),
			s.Widget("name").(interface{ Bounds() geometry.Rect }).Bounds()
	}
	list, _ := at(1000, 700)
	if list.Width() != 250 || loads != 0 {
		t.Errorf("the list is %v wide of 1000, want a quarter; %d loads", list.Width(), loads)
	}
	wide := s.View()
	w.Window().FocusManager().Focus(s.Widget("name").(widget.Focusable))
	list, _ = at(500, 700)
	if list.Width() != 500 || s.View() == wide || loads != 1 {
		t.Errorf("the list is %v wide of 500, want all; %d loads", list.Width(), loads)
	}
	if got := w.Window().FocusManager().Focused(); got != s.Widget("name").(widget.Focusable) {
		t.Errorf("the focus is at %T, want the same field", got)
	}
	at(520, 700)
	if loads != 1 {
		t.Error("loaded again without a reason")
	}
	at(800, 700)
	if s.View() != wide || len(s.views) != 2 {
		t.Error("the widgets for the first size are not those from before")
	}
	at(390, 700)
	if s.View() == wide || len(s.views) != 3 {
		t.Error("both blocks apply, and the view is another one")
	}
}

func TestScreen_ResizeReportsChangedForm(t *testing.T) {
	form := &fstest.MapFile{Data: []byte("Text {}")}
	files := fstest.MapFS{
		"a.screen":    {Data: []byte("Row { when width < 500 { gap: 5 }; Card {} }")},
		"Card.screen": form,
	}
	s := Open("a.screen", Options{Files: files})
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	old := s.View()
	var reported error
	s.OnLoad = func(err error) { reported = err }
	form.Data = []byte("Text { unknown: 2 }")
	s.suit(nil, geometry.Sz(300, 300))
	if s.Err() == nil || reported == nil || s.View() != old {
		t.Fatal("invalid form was not reported or replaced a working view")
	}
	form.Data = []byte("Text {}")
	s.suit(nil, geometry.Sz(300, 300))
	if s.Err() != nil || reported != nil || s.View() == old {
		t.Fatal("corrected form did not resize successfully")
	}
}

func TestScreen_AdaptsInside(t *testing.T) {
	// Without a place of its own a screen is measured for several sizes.
	s := Open("a.screen", Options{Files: fstest.MapFS{"a.screen": {Data: []byte(`Column { anchor: center; Text { id: a; text: "a"; when width < 400 { size: 30 } } }`)}}})
	w := offscreen.NewWindow(primitives.HBox(primitives.Text("beside"), s))
	defer w.Close()
	for _, width := range []int{900, 300, 900} {
		w.Resize(width, 300, 1)
		frames := 0
		for again := true; again && frames < 10; frames++ {
			_, again = w.Draw()
		}
		if frames > 3 { // one for the size, one for the new widgets, and one without changes
			t.Errorf("at %d it takes %d frames until the screen rests", width, frames)
		}
	}
}

func TestList_When(t *testing.T) {
	items := state.NewSignal(Items{{"name": "a"}})
	o := Options{Size: geometry.Sz(300, 300), Data: Data{Values: map[string]any{"rows": items}},
		Files: fstest.MapFS{"a.screen": {Data: []byte(`List { items: rows; Text { text: item.name; size: 10; when width < 400 { size: 20 } } }`)}}}
	v, err := Load("a.screen", o)
	if err != nil {
		t.Fatal(err)
	}
	items.Set(Items{{"name": "b"}, {"name": "c"}})
	if len(v.tests) != 1 {
		t.Errorf("%d tests, want 1", len(v.tests))
	}
	if n := len(v.Sizes()); n != 4 || !slices.Contains(v.Sizes(), geometry.Sz(399, 300)) {
		t.Errorf("sizes are %v", v.Sizes())
	}
}

// What was hidden shows the values of now, in the first picture.
func TestScreen_AdaptsWithNewValues(t *testing.T) {
	items, title := state.NewSignal(Items{{"name": "a"}}), state.NewSignal("one")
	s := Open("a.screen", Options{Data: Data{Values: map[string]any{"rows": items, "title": title}}, Files: fstest.MapFS{"a.screen": {Data: []byte(
		`Column { when width < 400 { gap: 1 }; Text { id: title; text: title }; List { id: rows; items: rows; Text { text: item.name } } }`)}}})
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	w := offscreen.NewWindow(s)
	defer w.Close()
	for i, width := range []int{900, 300, 900, 300, 900} {
		names := Items{}
		for n := range i + 1 {
			names = append(names, map[string]any{"name": strings.Repeat("x", n+1)})
		}
		items.Set(names)
		title.Set(strings.Repeat("y", i+1))
		w.Resize(width, 300, 1)
		w.Draw()
		rows := s.Widget("rows").Children()
		if len(rows) != i+1 {
			t.Fatalf("step %d shows %d rows, want %d", i, len(rows), i+1)
		}
		if got := rows[i].(interface{ Bounds() geometry.Rect }).Bounds(); got.IsEmpty() {
			t.Errorf("step %d: the last row has no place", i)
		}
		if got := s.Widget("title").(*primitives.TextWidget).Content(); len(got) != i+1 {
			t.Errorf("step %d: the title is %q", i, got)
		}
	}
}
