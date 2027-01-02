package desk

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

const harbor = `// Notes that stay.
Stack {
    // The title.
    Text { id: title; text: "Harbor"; x: 80; y: 60 } // big
    Button { id: go; text: "Go"; x: 400; y: 300 }
    Button { id: stay; text: "Stay"; x: 600; y: 420 }
    Column {
        id: box
        x: 850
        y: 100
        width: 300
        height: 300
        gap: 12
        Text { id: one; textKey: "hud.health" }
        Text { id: two; text: "Two" }
        Text { id: three; text: "Three" }
    }
}
`

// bench is a desk in a window, driven like a person would.
type bench struct {
	*testing.T
	*Desk
	ed   *designer.Editor
	win  *offscreen.Window
	menu []Command
	says string // title of the menu
}

func setup(t *testing.T, text string) *bench {
	t.Helper()
	look := game.Look()
	b := &bench{T: t, ed: designer.NewEditor("ui/test.screen", text, screen.Options{Files: fstest.MapFS{}, Look: look})}
	if err := b.ed.Err(); err != nil {
		t.Fatal(err)
	}
	b.Desk = New(b.ed, Config{Look: look, Catalogue: func() string { return "locale/en.json" },
		Menu: func(title string, _ geometry.Point, all []Command) { b.says, b.menu = title, all }})
	b.win = offscreen.NewWindow(b.Desk)
	b.win.Resize(1280, 800, 1)
	t.Cleanup(b.win.Close)
	b.frame()
	return b
}

func (b *bench) frame() {
	for range 3 {
		b.win.Draw()
	}
}

func (b *bench) send(e event.Event) { b.win.HandleEvent(e); b.frame() }

func (b *bench) mouse(kind event.MouseEventType, at geometry.Point, mods event.Modifiers) {
	button, held := event.ButtonLeft, event.ButtonStateLeft
	if kind == event.MouseMove {
		button = event.ButtonNone
	}
	if kind == event.MouseRelease {
		held = 0
	}
	b.send(event.NewMouseEvent(kind, button, held, at, at, mods))
}

func (b *bench) drag(from, to geometry.Point, mods event.Modifiers) {
	b.hold(from, to, mods)
	b.mouse(event.MouseRelease, to, mods)
}

func (b *bench) hold(from, to geometry.Point, mods event.Modifiers) {
	b.stage.click = time.Time{} // not a double-click
	b.mouse(event.MousePress, from, mods)
	b.mouse(event.MouseMove, geometry.Pt((from.X+to.X)/2, (from.Y+to.Y)/2), mods)
	b.mouse(event.MouseMove, to, mods)
}

func (b *bench) click(at geometry.Point, mods event.Modifiers) {
	b.stage.click = time.Time{}
	b.mouse(event.MousePress, at, mods)
	b.mouse(event.MouseRelease, at, mods)
}

func (b *bench) key(k event.Key, mods event.Modifiers) {
	b.send(event.NewKeyEvent(event.KeyPress, k, 0, mods))
}

func (b *bench) node(id string) *screen.Node {
	b.Helper()
	var found *screen.Node
	b.ed.File().Root.Walk(func(n *screen.Node) bool {
		if n.Get("id").Text == id {
			found = n
		}
		return true
	})
	if found == nil {
		b.Fatal("no widget ", id, " in\n", b.ed.Text())
	}
	return found
}

// on converts a point of the screen to one of the window.
func (b *bench) on(x, y float32) geometry.Point {
	s := b.stage
	return s.canvas.ScreenOrigin().Add(s.origin()).Add(geometry.Pt(x*s.scale(), y*s.scale()))
}

func (b *bench) middle(id string) geometry.Point {
	c := b.ed.Rect(b.node(id)).Center()
	return b.on(c.X, c.Y)
}

func (b *bench) order() string {
	var ids []string
	b.ed.File().Root.Walk(func(n *screen.Node) bool {
		if id := n.Get("id").Text; id != "" {
			ids = append(ids, id)
		}
		return true
	})
	return strings.Join(ids, " ")
}

// undone checks that one step of undo brings a text back.
func (b *bench) undone(was string) {
	b.Helper()
	if b.ed.Text() == was {
		b.Fatal("nothing has changed")
	}
	b.ed.Undo()
	b.frame()
	if b.ed.Text() != was {
		b.Fatalf("after one undo:\n%s", b.ed.Text())
	}
}

func all[T widget.Widget](root widget.Widget) (found []T) {
	if w, ok := root.(T); ok {
		found = append(found, w)
	}
	for _, c := range root.Children() {
		found = append(found, all[T](c)...)
	}
	return found
}

func (b *bench) button(name string) *button.Widget {
	b.Helper()
	w := buttonsOf(b.Desk)[name]
	for _, it := range all[*item](b.Desk) {
		if it.it.Name == name {
			w = it.Widget
		}
	}
	if w == nil {
		b.Fatal("no button ", name)
	}
	return w
}

func (b *bench) press(name string) { b.Helper(); b.click(b.button(name).ScreenBounds().Center(), 0) }

func (b *bench) selected() string {
	var ids []string
	for _, n := range b.nodes() {
		ids = append(ids, n.Get("id").Text)
	}
	return strings.Join(ids, " ")
}

func TestAddListOrder(t *testing.T) {
	b := setup(t, harbor)
	items := all[*item](b.Desk)
	for i, name := range []string{"Text", "Button", "Image"} {
		if items[i].it.Name != name {
			t.Error(i, items[i].it.Name)
		}
	}
	was := b.ed.Text()
	b.press("Image") // the folder has no picture
	if b.ed.Text() != was || !strings.Contains(b.ed.Message(), "PNG") {
		t.Error("an Image without a picture: ", b.ed.Message())
	}
}

// Every container can be seen after it is added, also those that are 0 points
// high without children, and it is one step of undo.
func TestNewContainersHaveSize(t *testing.T) {
	for _, name := range []string{"AutoGrid", "Column", "Row", "Stack", "Grid", "Wrap", "Hud"} {
		for _, text := range []string{harbor, "Column { }\n"} {
			b := setup(t, text)
			was := b.ed.Text()
			i := slices.IndexFunc(b.palette.items, func(it designer.Item) bool { return it.Name == name })
			b.palette.add(b.palette.items[i], nil)
			b.frame()
			if r := b.ed.Rect(b.ed.Selected()); r.Width() < 40 || r.Height() < 40 {
				t.Errorf("%s is %v", name, r.Size())
			}
			b.undone(was)
		}
	}
}

// A dragged widget shows where it will land, inside or between others.
func TestLandingMark(t *testing.T) {
	b := setup(t, harbor)
	was := b.ed.Text()
	two := b.ed.Rect(b.node("two"))
	b.hold(b.middle("go"), b.on(two.Center().X, two.Min.Y+3), 0)
	l := b.stage.g.land
	if l == nil || l.free || l.index != 1 || l.line.IsEmpty() || !strings.Contains(l.say, "before") {
		t.Fatalf("landing %+v", l)
	}
	if b.stage.cancel(widget.NewContext()); b.ed.Text() != was || b.stage.g != nil {
		t.Fatal("Esc did not end the drag:\n", b.ed.Text())
	}
	b.drag(b.middle("go"), b.on(two.Center().X, two.Min.Y+3), 0)
	if b.order() != "title stay box one go two three" {
		t.Fatal(b.order())
	}
	if n := b.node("go"); n.Get("x").Kind != screen.NoValue {
		t.Error("the place in the Stack stays: ", n)
	}
	b.undone(was)

	// With Ctrl a free widget stays in its container.
	b.drag(b.middle("go"), b.on(900, 300), event.ModNone)
	b.ed.Undo()
	b.frame()
	b.mouse(event.MousePress, b.middle("go"), 0)
	b.mouse(event.MouseMove, b.on(700, 200), event.ModCtrl)
	b.mouse(event.MouseMove, b.on(1000, 200), event.ModCtrl)
	b.mouse(event.MouseRelease, b.on(1000, 200), event.ModCtrl)
	if b.order() != "title go stay box one two three" {
		t.Error("with Ctrl: ", b.order())
	}
}

// A new container counts for all sizes of the screen, and so does the place in
// it, also while changes are for one size.
func TestScopeKeepsPlaceForAllSizes(t *testing.T) {
	b := setup(t, `Stack {
    Column { id: col; x: 80; y: 80; width: 200; height: 200
        Text { id: a; text: "Hello"; width: 180; height: 150 }
    }
    Button { id: go; text: "Go"; x: 600; y: 500; when width < 2000 { x: 700 } }
}
`)
	if err := b.ed.SetScope("width < 2000"); err != nil {
		t.Fatal(err)
	}
	b.frame()
	p, _ := b.ed.File().PathOf(b.node("a"))
	b.Select(p)
	b.drag(b.middle("a"), b.on(700, 300), 0)
	if small, large := b.at("a", 1280), b.at("a", 3000); small.Min.X < 500 || small != large {
		t.Errorf("dropped at %v, and at %v on large screens\n%s", small, large, b.ed.Text())
	}

	if err := b.ed.SetScope("width < 2000"); err != nil {
		t.Fatal(err)
	}
	p, _ = b.ed.File().PathOf(b.node("go"))
	b.Select(p)
	if err := b.Duplicate(); err != nil {
		t.Fatal(err)
	}
	if err := b.Set("id", screen.NameValue("copy")); err != nil {
		t.Fatal(err)
	}
	for _, width := range []float32{1280, 3000} {
		if got := b.at("copy", width).Min.Sub(b.at("go", width).Min); got != geometry.Pt(16, 16) {
			t.Errorf("a copy stands %v from its widget on a screen of %v\n%s", got, width, b.ed.Text())
		}
	}
}

// Esc takes back only what the drag changed, which can be nothing.
func TestEscKeepsEarlierEdit(t *testing.T) {
	b := setup(t, "Stack {\n    Button { id: a; text: \"Aaaa\"; x: 400; y: 304 }\n    Button { id: b; text: \"Aaaa\"; x: 400; y: 480 }\n}\n")
	b.Select(screen.Path{1})
	if err := b.Set("y", screen.NumberValue(560)); err != nil {
		t.Fatal(err)
	}
	edited := b.ed.Text()
	b.Select(screen.Path{0})
	at := b.middle("a")
	b.hold(at, at.Add(geometry.Pt(4.2, 0)), 0) // it snaps to where it was
	if g := b.stage.g; g == nil || g.kind != moving || b.ed.Text() != edited {
		t.Fatal("no drag without a change:\n", b.ed.Text())
	}
	b.key(event.KeyEscape, 0)
	if b.stage.g != nil || b.ed.Text() != edited {
		t.Fatal("Esc took an earlier edit back:\n", b.ed.Text())
	}
	// It is taken back also if the drag ends where it began.
	b.hold(at, at.Add(geometry.Pt(90, 0)), 0)
	b.mouse(event.MouseMove, at.Add(geometry.Pt(1, 0)), 0)
	b.key(event.KeyEscape, 0)
	if b.ed.Text() != edited {
		t.Error("after a longer drag:\n", b.ed.Text())
	}
}

// A copy stands beside its own widgets by name.
func TestDuplicateKeepsTargets(t *testing.T) {
	b := setup(t, `Column {
    Relative { id: r; width: 300; height: 100
        Text { id: name; text: "Name" }
        Text { id: value; text: "7"; xTarget: name; xAlign: rightOf; when width < 600 { yTarget: name; yAlign: below } }
    }
}
`)
	was := b.ed.Text()
	b.Select(screen.Path{0})
	if err := b.Duplicate(); err != nil {
		t.Fatal(err)
	}
	b.frame()
	if b.order() != "r name value name_2" {
		t.Error(b.order())
	}
	if strings.Count(b.ed.Text(), "Target: name_2") != 2 || strings.Count(b.ed.Text(), "Target: name") != 4 {
		t.Error(b.ed.Text())
	}
	b.undone(was)
	// Beside a sibling that is not copied it stays.
	b.Select(screen.Path{0, 1})
	if err := b.Duplicate(); err != nil || strings.Count(b.ed.Text(), "Target: name") != 4 || strings.Contains(b.ed.Text(), "name_2") {
		t.Error(err, b.ed.Text())
	}
}

// Studio calls Undo itself, also with the button of the mouse down.
func TestUndoWaitsForDrag(t *testing.T) {
	for _, text := range []string{harbor, "Column {\n    Button { id: a; text: \"A\" }\n    Button { id: stay; text: \"B\" }\n}\n"} {
		b := setup(t, text)
		p, _ := b.ed.File().PathOf(b.node("stay"))
		b.Select(p)
		if err := b.Duplicate(); err != nil {
			t.Fatal(err)
		}
		b.frame()
		added := b.ed.Text()
		c := b.ed.Rect(b.ed.Selected()).Center()
		to := b.middle("stay").Add(geometry.Pt(0, -12))
		b.hold(b.on(c.X, c.Y), to.Add(geometry.Pt(5, 5)), 0)
		b.Undo()
		b.Undo()
		b.mouse(event.MouseMove, to, 0)
		b.mouse(event.MouseRelease, to, 0)
		b.undone(added)
		if b.Undo(); b.ed.Text() != text {
			t.Error("undo stays off after the drag:\n", b.ed.Text())
		}
	}
}

func TestDragWarnsOfCoveredText(t *testing.T) {
	b := setup(t, harbor)
	was := b.ed.Text()
	to := b.middle("title")
	b.hold(b.middle("go"), to, 0)
	if len(b.stage.g.clash) == 0 {
		t.Error("no warning during the drag")
	}
	b.mouse(event.MouseRelease, to, 0)
	if !strings.Contains(b.ed.Message(), "covers") {
		t.Error("no warning after it: ", b.ed.Message())
	}
	b.undone(was)

	// A click on Add finds a place without text.
	b.press("Text")
	b.press("Text")
	if all := b.clashes(b.Paths(), geometry.Point{}); len(all) > 0 || strings.Contains(b.ed.Message(), "covers") {
		t.Error("a new text covers another: ", all)
	}
}

func TestDragFromAddList(t *testing.T) {
	b := setup(t, harbor)
	was := b.ed.Text()
	from := b.button("Button").ScreenBounds().Center()
	b.drag(from, b.on(200, 500), 0)
	n := b.ed.Selected()
	if n == nil || n.Type != "Button" || n.Get("x").Num() != 200 || n.Get("y").Num() != 500 {
		t.Fatalf("added %v, %s", n, b.ed.Message())
	}
	b.undone(was)
	two := b.ed.Rect(b.node("two"))
	b.drag(from, b.on(two.Center().X, two.Max.Y-3), 0)
	if p := b.Paths(); len(p) != 1 || !slices.Equal(p[0], screen.Path{3, 2}) {
		t.Fatal("landed at ", p)
	}
	b.undone(was)
	b.drag(from, geometry.Pt(from.X, from.Y+60), 0) // back over the list
	if b.ed.Text() != was {
		t.Error("a drop outside the screen adds something")
	}
}

func TestEscapeEndsDragFromAddList(t *testing.T) {
	b := setup(t, harbor)
	was := b.ed.Text()
	from := b.button("Button").ScreenBounds().Center()
	for _, end := range []geometry.Point{b.on(204, 500), from} {
		b.hold(from, b.on(200, 500), 0)
		if b.stage.g == nil {
			t.Fatal("no drag")
		}
		b.key(event.KeyEscape, 0)
		b.mouse(event.MouseMove, end, 0)
		if b.stage.g != nil {
			t.Error("the drag starts again after Escape")
		}
		b.mouse(event.MouseRelease, end, 0)
		if b.ed.Text() != was {
			t.Fatal("a cancelled drag adds something")
		}
	}
	b.drag(from, b.on(200, 500), 0)
	if b.ed.Text() == was {
		t.Error("the next drag adds nothing")
	}
}

func TestGuides(t *testing.T) {
	b := setup(t, harbor)
	was := b.ed.Text()
	go1, stay := b.ed.Rect(b.node("go")), b.ed.Rect(b.node("stay"))
	from := go1.Center()
	b.hold(b.on(from.X, from.Y), b.on(from.X+3, from.Y+stay.Min.Y-go1.Min.Y+4), 0)
	if got := b.ed.Rect(b.node("go")); got.Min.Y != stay.Min.Y {
		t.Errorf("it stands at %v and not at %v", got.Min.Y, stay.Min.Y)
	}
	g := b.stage.g
	if len(g.guides) == 0 || len(g.gaps) == 0 {
		t.Error("no guides or distances: ", g.guides, g.gaps)
	}
	b.mouse(event.MouseRelease, b.on(from.X+3, from.Y+stay.Min.Y-go1.Min.Y+4), 0)
	b.undone(was)
}

func TestSelectSeveral(t *testing.T) {
	b := setup(t, harbor)
	was := b.ed.Text()
	b.click(b.middle("go"), 0)
	b.click(b.middle("stay"), event.ModCtrl)
	if b.selected() != "go stay" {
		t.Fatal("Ctrl+click: ", b.selected())
	}
	if err := b.Set("width", screen.NumberValue(200)); err != nil {
		t.Fatal(err)
	}
	if b.ed.Rect(b.node("go")).Width() != 200 || b.ed.Rect(b.node("stay")).Width() != 200 || b.selected() != "go stay" {
		t.Error("not both have changed: ", b.selected())
	}
	b.undone(was)
	b.Select(screen.Path{1}, screen.Path{2})
	if b.Set("id", screen.NameValue("x")) == nil || b.ed.Text() != was {
		t.Error("two widgets got one name")
	}

	b.Select()
	b.drag(b.on(380, 280), b.on(720, 480), 0)
	if b.selected() != "go stay" {
		t.Fatal("the box selects ", b.selected())
	}
	a, c := b.ed.Rect(b.node("go")).Min, b.ed.Rect(b.node("stay")).Min
	b.drag(b.middle("go"), b.middle("go").Add(geometry.Pt(0, 40)), 0)
	if d, e := b.ed.Rect(b.node("go")).Min.Sub(a), b.ed.Rect(b.node("stay")).Min.Sub(c); d != e || d.Y == 0 {
		t.Error("they moved by ", d, e)
	}
	b.undone(was)

	b.Select(screen.Path{1}, screen.Path{2})
	b.key(event.KeyRight, 0)
	b.undone(was)
	b.Select(screen.Path{1}, screen.Path{2})
	b.key(event.KeyDelete, 0)
	if b.order() != "title box one two three" {
		t.Error("after Del: ", b.order())
	}
	b.undone(was)
	b.Select()
	b.click(b.middle("go"), event.ModCtrl)
	b.click(b.middle("go"), event.ModCtrl)
	if strings.Contains(b.selected(), "go") {
		t.Error("Ctrl+click twice keeps it: ", b.selected())
	}
}

func TestEditTextInPlace(t *testing.T) {
	b := setup(t, harbor)
	was := b.ed.Text()
	twice := func(id string) {
		at := b.middle(id)
		b.click(at, 0)
		b.mouse(event.MousePress, at, 0)
		b.mouse(event.MouseRelease, at, 0)
	}
	twice("title")
	if !b.Typing() {
		t.Fatal("no field opens")
	}
	for _, r := range "Port" {
		b.send(event.NewKeyEvent(event.KeyPress, event.KeyUnknown, r, 0))
	}
	b.key(event.KeyEnter, 0)
	if b.Typing() || b.node("title").Get("text").Text != "Port" || !strings.Contains(b.ed.Text(), "} // big") {
		t.Fatalf("typing %v:\n%s", b.Typing(), b.ed.Text())
	}
	b.undone(was)

	twice("title")
	b.send(event.NewKeyEvent(event.KeyPress, event.KeyUnknown, 'x', 0))
	b.key(event.KeyEscape, 0)
	if b.Typing() || b.ed.Text() != was {
		t.Error("Esc keeps what was typed")
	}

	// Without a way to change the language file it says where the text is.
	twice("one")
	if b.Typing() || !strings.Contains(b.ed.Message(), "locale/en.json") || b.ed.Text() != was {
		t.Fatal("a translated text: ", b.Typing(), b.says)
	}
	b.menu[0].Do()
	if n := b.node("one"); n.Get("textKey").Kind != screen.NoValue || n.Get("text").Kind != screen.String || !b.Typing() {
		t.Error("no fixed text: ", n)
	}
}

func TestRename(t *testing.T) {
	b := setup(t, harbor)
	was := b.ed.Text()
	b.click(b.middle("go"), 0)
	name := func(s string) {
		b.EditName()
		b.frame()
		b.stage.edit.value.Set(s)
		b.Commit()
	}
	name("start button")
	b.node("start_button")
	b.undone(was)
	b.click(b.middle("go"), 0)
	for _, bad := range []string{"1st", "title"} {
		name(bad)
		if b.ed.Text() != was || b.ed.Message() == "" {
			t.Errorf("%q is taken as a name", bad)
		}
		b.stage.close()
	}
}

func TestMenu(t *testing.T) {
	b := setup(t, harbor)
	was := b.ed.Text()
	run := func(name string) {
		t.Helper()
		i := slices.IndexFunc(b.menu, func(c Command) bool { return c.Label == name })
		if i < 0 || b.menu[i].Off {
			t.Fatalf("no %s in %v", name, b.menu)
		}
		b.menu[i].Do()
		b.frame()
	}
	b.MenuAt(b.middle("go"))
	if b.selected() != "go" {
		t.Fatal("the menu is for ", b.selected())
	}
	run("Bring forward")
	if b.order() != "title stay go box one two three" {
		t.Error(b.order())
	}
	b.undone(was)
	b.MenuAt(b.middle("go"))
	run("Copy")
	b.MenuAt(b.middle("two"))
	run("Move later")
	b.undone(was)
	b.MenuAt(b.on(100, 600))
	run("Paste")
	if strings.Count(b.ed.Text(), `text: "Go"`) != 2 || strings.Count(b.ed.Text(), "id: go;") != 1 {
		t.Error("after Paste:\n", b.ed.Text())
	}
	b.undone(was)
	b.Select(screen.Path{1}, screen.Path{2})
	b.MenuAt(b.middle("go"))
	if b.says != "2 widgets selected" {
		t.Error(b.says)
	}
	run("Put in a row")
	if n := b.ed.Selected(); n.Type != "Row" || len(n.Kids()) != 2 || n.Get("x").Num() != 400 {
		t.Error("wrapped: ", n)
	}
	b.undone(was)
	b.MenuAt(b.middle("go"))
	run("Duplicate")
	b.undone(was)
	b.MenuAt(b.middle("go"))
	run("Delete")
	b.undone(was)
}

// The menus are what the formatter would write, and without problems on all
// three devices.
func TestReadyMenus(t *testing.T) {
	for _, m := range readyMenus {
		f, err := screen.Parse(m.name, m.text)
		if err != nil {
			t.Fatal(m.name, err)
		}
		if text := string(screen.Format(f)); text != m.text {
			t.Errorf("%s would be formatted as\n%s", m.name, text)
		}
		b := setup(t, "Stack { }\n")
		was := b.ed.Text()
		b.press(m.name)
		if text := b.ed.Text(); !strings.Contains(text, strings.SplitN(m.text, "\n", 2)[0]) || b.ed.Err() != nil {
			t.Errorf("%s: %v\n%s", m.name, b.ed.Err(), text)
		}
		b.ToggleCompare()
		b.compare.update()
		for i, v := range b.compare.views {
			if len(v.bad) > 0 {
				t.Errorf("%s does not fit on %s: %v", m.name, shapes[i].name, v.bad)
			}
		}
		b.ToggleCompare()
		b.undone(was)
	}
}

func TestCompareSizes(t *testing.T) {
	b := setup(t, harbor)
	b.press("Compare sizes")
	if !b.Comparing() || len(b.compare.views) != 3 {
		t.Fatal("no previews")
	}
	phone, desktop := b.compare.views[0], b.compare.views[2]
	if phone.picture == nil || len(phone.bad) != 5 || len(desktop.bad) != 0 {
		t.Error("what does not fit on the phone and the desktop: ", phone.bad, desktop.bad)
	}
	title := desktop.shown(desktop.ed.Rect(desktop.ed.File().At(screen.Path{0}))).Center()
	at := title.Sub(b.compare.Bounds().Min).Add(b.compare.ScreenOrigin())
	b.click(at, 0)
	if b.selected() != "title" {
		t.Error("a click selects ", b.selected())
	}
	b.mouse(event.MousePress, at, 0)
	if b.Comparing() || b.ed.Size() != shapes[2].size {
		t.Error("a double-click: ", b.Comparing(), b.ed.Size())
	}
}

// The rows have names that people know, and the file keeps its words.
func TestInspector(t *testing.T) {
	b := setup(t, harbor)
	if b.inspector.all == nil {
		t.Fatal("the stock inspector is built in another way, and its own rows show")
	}
	b.click(b.middle("two"), 0)
	b.key(event.KeyEscape, 0) // its Column
	if b.selected() != "box" {
		t.Fatal(b.selected())
	}
	shown := func() (all []string) {
		for _, r := range b.inspector.fields {
			all = append(all, r.prop.Name)
		}
		return all
	}
	few := shown()
	if !slices.Contains(few, "gap") || slices.Contains(few, "shadow") || slices.Contains(few, "maxWidth") {
		t.Error("shown at first: ", few)
	}
	b.inspector.more, b.stale = true, true
	b.SetNeedsRedraw(true)
	b.frame()
	if len(shown()) <= len(few) || !slices.Contains(shown(), "maxWidth") {
		t.Error("shown with more: ", shown())
	}
	if choiceOf("justify", "between") != "Space between" || nameOf("justify") == "justify" {
		t.Error("names")
	}
	b.Set("justify", screen.NameValue("between"))
	if !strings.Contains(b.ed.Text(), "justify: between") {
		t.Error(b.ed.Text())
	}
	for _, f := range all[*textfield.Widget](b.right) {
		if f.AccessibilityLabel() == "" {
			t.Error("a field without a name")
		}
	}
}

// Every word of every choice and property reads like words.
func TestNames(t *testing.T) {
	for _, s := range []string{nameOf("cellWidth"), choiceOf("anchor", "bottomRight"), choiceOf("direction", "both")} {
		if s != "Cell width" && s != "Bottom right" && s != "Both ways" {
			t.Error(s)
		}
	}
}

func TestValuesReadBack(t *testing.T) {
	for _, x := range []struct {
		kind screen.Kind
		text string
	}{{screen.KindText, "a, b"}, {screen.KindText, "{player.name}"}, {screen.KindTexts, "One, Two"}, {screen.KindColor, "#ff8800"}, {screen.KindNumber, "1.5"}} {
		v, err := read(x.kind, x.text)
		if err != nil || show(x.kind, v) != x.text {
			t.Errorf("%q became %q, %v", x.text, show(x.kind, v), err)
		}
	}
}

// Without input nothing is drawn again and again.
func TestIdle(t *testing.T) {
	b := setup(t, harbor)
	b.Select(screen.Path{1}, screen.Path{2})
	b.frame()
	if b.win.Changed() {
		t.Error("several selected widgets keep drawing")
	}
	b.ToggleCompare()
	b.frame()
	if b.win.Changed() {
		t.Error("the previews keep drawing")
	}
}

// A single edit through Studio and through the standalone designer should
// produce identical files. Undo must also restore the conditional comments.
func TestScopedEditMatchesDesigner(t *testing.T) {
	const src = `Column {
    gap: 20
    // Compact screens
    when width < 600 { gap: 5 }
    Text { text: "Hello" }
}
`
	b := setup(t, src)
	standalone := designer.NewEditor("ui/test.screen", src, screen.Options{Files: fstest.MapFS{}, Look: game.Look()})
	for _, ed := range []*designer.Editor{b.ed, standalone} {
		if err := ed.SetScope("width < 600"); err != nil {
			t.Fatal(err)
		}
		ed.Select(ed.File().Root)
	}
	b.Select(screen.Path{})
	before := b.ed.Text()
	if err := b.Set("gap", screen.Value{}); err != nil {
		t.Fatal(err)
	}
	if err := standalone.Set("gap", screen.Value{}); err != nil {
		t.Fatal(err)
	}
	if got := b.ed.Text(); got != standalone.Text() || !strings.Contains(got, "// Compact screens") || strings.Contains(got, "gap: 5") || !strings.Contains(got, "gap: 20") {
		t.Fatalf("Studio:\n%s\ndesigner:\n%s", got, standalone.Text())
	}
	b.Undo()
	if got := b.ed.Text(); got != before {
		t.Fatalf("undo: %s", got)
	}
}
