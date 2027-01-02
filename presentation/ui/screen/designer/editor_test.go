package designer

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

const sample = `// Menu
Column {
    gap: 8

    Text { id: title; text: player.name } // live
    Row {
        Button { text: "A"; action: game.a }
        Button { text: "B" }
    }
    Stack {
        width: 200
        height: 100
        Text { text: "c"; anchor: center; x: 4 }
    }
}
`

func open(t *testing.T, text string) *Editor {
	t.Helper()
	e := NewEditor("a.screen", text, screen.Options{Files: fstest.MapFS{
		"Bar.screen": {Data: []byte(`Column { property hp; property title: "x"; Text { text: title }; ProgressBar { value: hp } }`)},
	}})
	if e.Err() != nil {
		t.Fatal(e.Err())
	}
	return e
}

func at(e *Editor, p ...int) *screen.Node { return e.File().At(p) }

func TestChangeAndUndo(t *testing.T) {
	e := open(t, sample)
	calls := 0
	defer e.OnChange(func() { calls++ })()
	e.Select(at(e, 0))
	for _, v := range []float64{10, 20, 30} {
		if err := e.Set("size", screen.NumberValue(v)); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(e.Text(), "size: 30 } // live") || !e.Dirty() || calls != 4 {
		t.Errorf("%d calls\n%s", calls, e.Text())
	}
	if err := e.Set("size", screen.StringValue("x")); err == nil || e.Message() != `size takes a number, not "x"` {
		t.Errorf("a wrong value was taken, message %q", e.Message())
	}
	if at(e, 0).Get("size").Text != "30" {
		t.Error("a refused change did something")
	}
	e.Undo()
	if e.Text() != sample || e.Dirty() || e.CanUndo() {
		t.Errorf("one undo does not take back the whole change:\n%s", e.Text())
	}
	e.Redo()
	if at(e, 0).Get("size").Text != "30" || e.Selected() != at(e, 0) {
		t.Error("redo does not bring it back")
	}
}

func TestStructure(t *testing.T) {
	for _, c := range []struct {
		name   string
		pick   screen.Path
		do     func(e *Editor) error
		want   string // of the outermost widget's children
		picked screen.Path
	}{
		{"delete", screen.Path{0}, (*Editor).Delete, "Row(Button Button) Stack(Text)", screen.Path{0}},
		{"delete the last", screen.Path{2, 0}, (*Editor).Delete, "Text Row(Button Button) Stack", screen.Path{2}},
		{"not the outermost", screen.Path{}, (*Editor).Delete, "Text Row(Button Button) Stack(Text)", screen.Path{}},
		{"duplicate", screen.Path{0}, (*Editor).Duplicate, "Text Text Row(Button Button) Stack(Text)", screen.Path{1}},
		{"cut and paste", screen.Path{0}, func(e *Editor) error { _ = e.Cut(); e.Select(at(e, 0)); return e.Paste() }, "Row(Button Button Text) Stack(Text)", screen.Path{0, 2}},
		{"add in a container", screen.Path{1}, func(e *Editor) error { return e.Add("Divider {}") }, "Text Row(Button Button Divider) Stack(Text)", screen.Path{1, 2}},
		{"add after a widget", screen.Path{1, 0}, func(e *Editor) error { return e.Add("Divider {}") }, "Text Row(Button Divider Button) Stack(Text)", screen.Path{1, 1}},
		{"add with nothing selected", nil, func(e *Editor) error { return e.Add("Divider {}") }, "Text Row(Button Button) Stack(Text) Divider", screen.Path{3}},
		{"wrap", screen.Path{2, 0}, func(e *Editor) error { return e.Wrap("Row") }, "Text Row(Button Button) Stack(Row(Text))", screen.Path{2, 0}},
		{"wrap the outermost", screen.Path{}, func(e *Editor) error { return e.Wrap("Stack") }, "Column(Text Row(Button Button) Stack(Text))", screen.Path{}},
		{"unwrap", screen.Path{1}, (*Editor).Unwrap, "Text Button Button Stack(Text)", screen.Path{1}},
		{"shift down", screen.Path{0}, func(e *Editor) error { return e.Shift(1) }, "Row(Button Button) Text Stack(Text)", screen.Path{1}},
		{"shift up", screen.Path{2}, func(e *Editor) error { return e.Shift(-1) }, "Text Stack(Text) Row(Button Button)", screen.Path{1}},
		{"move", nil, func(e *Editor) error { return e.Move(at(e, 2, 0), at(e, 1), 1) }, "Text Row(Button Text Button) Stack", screen.Path{1, 1}},
		{"next", screen.Path{0}, func(e *Editor) error { e.SelectNext(2); return nil }, "Text Row(Button Button) Stack(Text)", screen.Path{1, 0}},
		{"previous goes around", screen.Path{}, func(e *Editor) error { e.SelectNext(-1); return nil }, "Text Row(Button Button) Stack(Text)", screen.Path{2, 0}},
		{"parent", screen.Path{2, 0}, func(e *Editor) error { e.SelectParent(); return nil }, "Text Row(Button Button) Stack(Text)", screen.Path{2}},
	} {
		e := open(t, sample)
		if c.pick != nil {
			e.Select(e.File().At(c.pick))
		}
		if err := c.do(e); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if got := outline(e.File().Root.Kids()); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
		if got := e.Selected(); got != e.File().At(c.picked) {
			t.Errorf("%s: selected %v", c.name, got)
		}
		if !strings.HasPrefix(e.Text(), "// Menu\n") {
			t.Errorf("%s: the comment is gone", c.name)
		}
	}
}

func outline(all []*screen.Node) string {
	s := make([]string, 0, len(all))
	for _, n := range all {
		in := ""
		if kids := n.Kids(); len(kids) > 0 {
			in = "(" + outline(kids) + ")"
		}
		s = append(s, n.Type+in)
	}
	return strings.Join(s, " ")
}

// A widget that leaves a stack leaves its place there behind, and a copy
// does not take the id along.
func TestMoveAndCopyDetails(t *testing.T) {
	e := open(t, sample)
	if err := e.Move(at(e, 2, 0), at(e, 1), 0); err != nil {
		t.Fatal(err)
	}
	if n := e.Selected(); n.Get("anchor").Kind != screen.NoValue || n.Get("x").Kind != screen.NoValue {
		t.Errorf("got %s", n)
	}
	e.Select(at(e, 0))
	if err := e.Duplicate(); err != nil || e.Selected().Get("id").Kind != screen.NoValue {
		t.Errorf("got %v, %s", err, e.Selected())
	}
}

// Everything in the list can be added, also the forms of the folder.
func TestItems(t *testing.T) {
	e := open(t, sample)
	form := false
	for _, it := range e.Items() {
		form = form || it.Form && it.Name == "Bar"
		if it.Effect {
			e.Select(at(e, 0))
		}
		if err := e.Add(it.Text); err != nil {
			t.Errorf("%s: %v", it.Text, err)
		}
		e.Select(nil)
	}
	if !form {
		t.Error("the form is missing")
	}
	own, common := e.Props(&screen.Node{Type: "Bar"})
	if len(own) != 2 || own[0].Name != "hp" || len(common) == 0 {
		t.Errorf("properties of the form: %v", own)
	}
}

func TestProblems(t *testing.T) {
	e := open(t, `Row { Button { text: "Wide"; width: 300 }; Button { text: "Wide"; width: 300 } }`)
	if len(e.Problems()) != 0 {
		t.Fatalf("got %v", e.Problems())
	}
	e.SetSize(geometry.Sz(500, 300))
	p := e.Problems()
	if len(p) != 1 || p[0].Node != at(e, 1) || p[0].Text != "needs to be 600 wide and has 500" {
		t.Errorf("got %v", p)
	}
}

func TestFileWithMistakes(t *testing.T) {
	e := NewEditor("a.screen", "Column { gap: x }", screen.Options{})
	if e.Err() == nil || e.Set("gap", screen.NumberValue(1)) == nil || e.Add("Text {}") == nil {
		t.Error("want errors")
	}
	e.SetText("Column { gap: 1 }")
	if e.Err() != nil {
		t.Error(e.Err())
	}
	e.SetText("Column {")
	if e.Err() == nil || e.File() != nil || e.Selected() != nil {
		t.Error("want a syntax error")
	}
	e.SelectNext(1)
	e.Undo()
	if e.Err() != nil || !e.Dirty() {
		t.Error("undo does not repair it")
	}
	if e := NewEditor("new.screen", "", screen.Options{}); e.Err() != nil || !e.Dirty() {
		t.Error("an empty file does not start a screen")
	}
}

// A text that is cut off is a problem, unless it may end in "...".
func TestTextThatIsCutOff(t *testing.T) {
	const long = "Use the thing that you hold"
	for src, want := range map[string]string{
		`Column { Button { text: "` + long + `"; width: 90 } }`:                            "Button has no room for all of its text",
		`Column { Button { text: "` + long + `" } }`:                                       "",
		`Column { Text { text: "` + long + `"; width: 90 } }`:                              "",
		`Column { Text { text: "` + long + `"; width: 90; maxLines: 1 } }`:                 "Text has no room for all of its text",
		`Column { Text { text: "` + long + `"; width: 90; maxLines: 1; ellipsis: true } }`: "",
		`Column { Text { text: "` + long + `"; width: 90; height: 20 } }`:                  "Text has no room for all of its text",
	} {
		ed := NewEditor("a.screen", src, screen.Options{})
		if ed.Err() != nil {
			t.Fatal(ed.Err())
		}
		var got []string
		for _, p := range ed.Problems() {
			got = append(got, p.Node.Type+" "+p.Text)
		}
		if s := strings.Join(got, "; "); s != want {
			t.Errorf("%s\n got %s\nwant %s", src, s, want)
		}
	}
}
