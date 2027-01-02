package designer

import (
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

const twoSizes = `Row {
    gap: 24
    when width < 600 { direction: vertical; gap: 8 }
    Text { text: "a" }
    Text { text: "b"; size: 40 }
}
`

func number(n float64) screen.Value { return screen.NumberValue(n) }

func TestScope(t *testing.T) {
	e := openMetal(t, twoSizes)
	has := func(want string) {
		t.Helper()
		if !strings.Contains(e.Text(), want) {
			t.Errorf("no %q in\n%s", want, e.Text())
		}
	}
	root, b := screen.Path{}, screen.Path{1}
	e.Select(e.File().At(root))
	must(t, e.Set("gap", number(30)))
	has("gap: 30\n    when width < 600 { direction: vertical; gap: 8 }")

	// At a small size, what shows is what changes.
	e.SetSize(geometry.Sz(480, 640))
	if got := e.PropertyValue(e.Selected(), "gap").Num(); got != 8 {
		t.Errorf("the gap shows as %v", got)
	}
	must(t, e.Set("gap", number(9)))
	has("gap: 30\n    when width < 600 { direction: vertical; gap: 9 }")
	must(t, e.Set("gap", screen.Value{}))
	has("gap: 30\n    when width < 600 { direction: vertical }")
	must(t, e.Set("gap", number(31)))
	has("gap: 31\n    when width < 600 { direction: vertical }")

	// A new block, of a widget that has none, and a step of undo for it.
	e.SetSize(geometry.Sz(1280, 720))
	must(t, e.SetScope("width<600"))
	if e.Scope() != "width < 600" || e.Size().Width >= 600 {
		t.Fatalf("the scope is %q at %v", e.Scope(), e.Size())
	}
	e.Select(e.File().At(b))
	before := e.Text()
	must(t, e.Set("size", number(20)))
	has(`Text { text: "b"; size: 40; when width < 600 { size: 20 } }`)
	must(t, e.Set("size", screen.Value{}))
	has(`Text { text: "b"; size: 40 }`)
	must(t, e.Set("id", screen.NameValue("title")))
	has(`Text { id: title; text: "b"; size: 40 }`)
	e.Undo()
	e.Undo()
	if e.Text() != before {
		t.Errorf("undo gives\n%s", e.Text())
	}

	// Another size ends it, unless the condition is still true.
	e.SetSize(geometry.Sz(390, 844))
	if e.Scope() == "" {
		t.Error("the scope is gone")
	}
	e.SetSize(geometry.Sz(1280, 720))
	if e.Scope() != "" {
		t.Error("the scope stays at a size without it")
	}
	if e.SetScope("gap < 3") == nil || e.SetScope("width < 3 and width > 5") == nil || e.Scope() != "" {
		t.Error("it takes a condition that cannot be")
	}
}

// Every offered condition has a size, also one that no listed screen has.
func TestScope_Sizes(t *testing.T) {
	e := openMetal(t, "Column {\n    when width > 5000 and portrait { gap: 1 }\n    when height <= 100 and landscape { gap: 2 }\n}\n")
	all := e.Scopes()
	if len(all) != len(usual)+2 {
		t.Errorf("the conditions are %v", all)
	}
	for _, when := range all {
		e.SetSize(geometry.Sz(1280, 720))
		must(t, e.SetScope(when))
		e.Select(e.File().Root)
		must(t, e.Set("padding", number(5)))
		if got := e.PropertyValue(e.Selected(), "padding").Num(); got != 5 || !strings.Contains(e.Text(), "when "+when+" {") {
			t.Errorf("%s shows %v in\n%s", when, got, e.Text())
		}
		e.Undo()
	}
}

// The comments of a block and the other widgets stay.
func TestScope_Comments(t *testing.T) {
	e := openMetal(t, "Column {\n    // phones\n    when width < 600 {\n        gap: 4 // tight\n    }\n    Text { text: \"a\" }\n}\n")
	must(t, e.SetScope("width < 600"))
	e.Select(e.File().Root)
	must(t, e.Set("padding", number(5)))
	must(t, e.Set("gap", screen.Value{}))
	if want := "Column {\n    // phones\n    when width < 600 {\n        padding: 5\n    }\n    Text { text: \"a\" }\n}\n"; e.Text() != want {
		t.Errorf("got\n%s", e.Text())
	}
}

func TestScope_Canvas(t *testing.T) {
	e := openMetal(t, "Stack {\n    Text { text: \"a\"; x: 100; y: 100 }\n}\n")
	w := show(t, e)
	e.Select(e.File().At(screen.Path{0}))
	must(t, e.SetScope("portrait"))
	w.canvas.nudge(geometry.Pt(1, 0), true)
	if !strings.Contains(e.Text(), "x: 100; y: 100; when portrait { x: 110 } }") {
		t.Errorf("got\n%s", e.Text())
	}
	// What the block has is moved on also without a condition.
	must(t, e.SetScope(""))
	w.canvas.nudge(geometry.Pt(1, 1), false)
	if !strings.Contains(e.Text(), "x: 100; y: 101; when portrait { x: 111 } }") {
		t.Errorf("got\n%s", e.Text())
	}
}

func TestScope_Inspector(t *testing.T) {
	e := openMetal(t, twoSizes)
	e.Select(e.File().Root)
	w := show(t, e)
	shown := func(want string) bool {
		found := false
		var walk func(x widget.Widget)
		walk = func(x widget.Widget) {
			d, ok := x.(*dropdown.Widget)
			found = found || ok && d.SelectedValue() == want
			for _, c := range x.Children() {
				walk(c)
			}
		}
		walk(w.Window().Root())
		return found
	}
	if !shown("All sizes") || !shown("1280 × 720") {
		t.Error("the inspector does not say that changes are for all sizes")
	}
	must(t, e.SetScope("width < 600"))
	w.draw(t, "scope")
	if !shown("When width < 600") || !shown("480 × 640 panel") {
		t.Error("the inspector does not say which sizes changes are for")
	}
}
