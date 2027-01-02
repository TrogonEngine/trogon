package desk

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// row returns the middle of a switch in Structure.
func (b *bench) toggleAt(id string, which int) geometry.Point {
	b.Helper()
	p, _ := b.ed.File().PathOf(b.node(id))
	s := b.structure
	for _, r := range s.rows {
		if pathsEqual(r.path, p) {
			x := r.at.Max.X - (float32(2-which)+.5)*switchWidth
			return s.tree.ScreenOrigin().Add(geometry.Pt(x, r.at.Center().Y)).Sub(s.tree.Bounds().Min)
		}
	}
	b.Fatal("no row for ", id)
	return geometry.Point{}
}

func pathsEqual(a, b screen.Path) bool { return within(a, b) && within(b, a) }

func TestLockInStructure(t *testing.T) {
	b := setup(t, harbor)
	was := b.ed.Text()
	b.click(b.toggleAt("title", 2), 0)
	if !strings.Contains(b.ed.Text(), "} // locked: big") {
		t.Fatal(b.ed.Text())
	}
	b.click(b.middle("title"), 0)
	if got := b.selected(); got == "title" {
		t.Fatal("a click took the locked widget")
	}
	b.click(b.toggleAt("go", 2), 0)
	if !strings.Contains(b.ed.Text(), "y: 300 } // locked\n") {
		t.Fatal(b.ed.Text())
	}
	b.Select(screen.Path{1})
	b.frame()
	before := b.ed.Text()
	b.key(event.KeyRight, 0)
	b.key(event.KeyDelete, 0)
	b.drag(b.middle("go"), b.middle("go").Add(geometry.Pt(60, 40)), 0)
	if b.ed.Text() != before {
		t.Fatal("a locked widget changed:\n", b.ed.Text())
	}
	b.click(b.toggleAt("go", 2), 0)
	b.click(b.toggleAt("title", 2), 0)
	if b.ed.Text() != was {
		t.Fatal(b.ed.Text())
	}
	// A container locks what is in it.
	b.click(b.toggleAt("box", 2), 0)
	b.click(b.middle("two"), 0)
	if got := b.selected(); got == "two" || got == "box" {
		t.Fatal("took ", got)
	}
}

func TestHideInStructure(t *testing.T) {
	b := setup(t, harbor)
	was := b.ed.Text()
	b.click(b.toggleAt("go", 1), 0)
	p, _ := b.ed.File().PathOf(b.node("go"))
	if !strings.Contains(b.ed.Text(), "visible: false") || !b.Hidden(p) {
		t.Fatal(b.ed.Text())
	}
	b.click(b.toggleAt("go", 1), 0)
	if b.ed.Text() != was {
		t.Fatal(b.ed.Text())
	}
}

// The eye puts back what a widget was shown by, and hides it also where a
// size of the screen says otherwise.
func TestHideKeepsWhatShows(t *testing.T) {
	b := setup(t, `Column {
    Text {
        id: a
        text: "Paused"
        visible: game.paused
    }
    Text {
        id: b
        text: "Phone"
        visible: false // on large screens
        when width < 2000 {
            visible: true
            style: title
        }
    }
    Text {
        id: c
        text: "Both"
        when width < 600 {
            visible: false
        }
        when width < 2000 {
            visible: game.phone
        }
    }
}
`)
	was := b.ed.Text()
	paths := []screen.Path{{0}, {1}, {2}}
	hidden := func() bool { return b.Hidden(paths[0]) && b.Hidden(paths[1]) && b.Hidden(paths[2]) }
	for range 2 {
		if err := b.SetHidden(paths, true); err != nil || !hidden() {
			t.Fatal("not hidden: ", err, b.ed.Text())
		}
	}
	b.ed.SetSize(geometry.Sz(3000, 720))
	if !hidden() {
		t.Error("still shown on large screens:\n", b.ed.Text())
	}
	b.ed.SetSize(geometry.Sz(1280, 720))
	if err := b.SetHidden(paths, false); err != nil || b.ed.Text() != was {
		t.Fatal("hide and show changed what shows it: ", err, b.ed.Text())
	}

	// What somebody hid by hand is shown at this size, and stays at others.
	b.ed.SetSize(geometry.Sz(3000, 720))
	if err := b.SetHidden(paths[1:2], false); err != nil || b.Hidden(paths[1]) || strings.Contains(b.ed.Text(), "large") || strings.Count(b.ed.Text(), "visible: false") != 1 {
		t.Error(err, b.ed.Text())
	}

	// A hidden widget can become a part, and be shown again.
	files := b.ed.Options().Files.(fstest.MapFS)
	if err := b.SetHidden(paths[:1], true); err != nil {
		t.Fatal(err)
	}
	b.Select(paths[0])
	if err := b.MakePart("Paused", func(text string) error {
		files["ui/Paused.screen"] = &fstest.MapFile{Data: []byte(text)}
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.SetHidden(paths[:1], false); err != nil || b.node("a").Get("visible").Text != "game.paused" {
		t.Error(err, b.ed.Text())
	}
}

func partBench(t *testing.T) (*bench, fstest.MapFS) {
	b := setup(t, harbor)
	files := b.ed.Options().Files.(fstest.MapFS)
	return b, files
}

func TestMakePart(t *testing.T) {
	b, files := partBench(t)
	was := b.ed.Text()
	p, _ := b.ed.File().PathOf(b.node("box"))
	old := b.ed.Rect(b.node("box"))
	b.Select(p)
	if err := b.CheckPart("button"); err == nil {
		t.Error("a name in small letters")
	}
	if err := b.CheckPart("Button"); err == nil {
		t.Error("the name of a widget")
	}
	if err := b.MakePart("StatusBox", func(text string) error {
		files["ui/StatusBox.screen"] = &fstest.MapFile{Data: []byte(text)}
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	b.frame()
	part := string(files["ui/StatusBox.screen"].Data)
	if err := b.ed.Err(); err != nil {
		t.Fatal(err, part)
	}
	for _, want := range []string{`property two: "Two"`, "text: two", "width: 300"} {
		if !strings.Contains(part, want) {
			t.Errorf("no %q in\n%s", want, part)
		}
	}
	if !strings.Contains(b.ed.Text(), "StatusBox { id: box; ") || b.ed.Rect(b.node("box")) != old {
		t.Fatal(b.ed.Rect(b.node("box")), old, b.ed.Text())
	}
	b.undone(was)
	// Two widgets of a Stack keep their places.
	a, _ := b.ed.File().PathOf(b.node("go"))
	c, _ := b.ed.File().PathOf(b.node("stay"))
	b.Select(a, c)
	if err := b.MakePart("Choice", func(text string) error {
		files["ui/Choice.screen"] = &fstest.MapFile{Data: []byte(text)}
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	b.frame()
	if b.ed.Err() != nil || strings.Contains(b.ed.Text(), "Button") {
		t.Fatal(b.ed.Err(), b.ed.Text())
	}
}

// A part means the same as the widgets did, also where the texts, the values
// of the game, of the file and of a row have the same names.
func TestMakePartKeepsValues(t *testing.T) {
	for _, x := range []struct{ name, file, want string }{
		{"value of the game", `Column {
    Column { id: box
        Text { id: score; text: "Score" }
        Text { id: n; text: score }
        ProgressBar { value: health; width: 200 }
        Text { id: health; text: "Health"; when width < 600 { visible: full } }
        Text { id: full; text: "Full" }
    }
}
`, "Score,4711,Health,Full"},
		{"property of the file", `Column {
    property hp: 0.5
    property title: "Bar"
    property width: 40
    Column { id: box
        ProgressBar { value: hp; width: 200; height: width }
        Text { id: hp; text: "Life" }
        Text { text: title; style: title }
    }
}
`, "Life,Bar"},
		{"row of a List", `Column {
    List { items: bag
        Column { id: box
            Text { id: name; text: item.name }
            Text { id: word; text: "Name" }
            List { items: item.in; Text { text: item.name } }
        }
    }
}
`, "Rope,Name,Knot"},
	} {
		b := setup(t, x.file)
		files := b.ed.Options().Files.(fstest.MapFS)
		inGame := func() string {
			t.Helper()
			files["ui/test.screen"] = &fstest.MapFile{Data: []byte(b.ed.Text())}
			v, err := screen.Load("ui/test.screen", screen.Options{Files: files, Look: b.ed.Options().Look, Data: screen.Data{Values: map[string]any{
				"score": "4711", "health": .5, "full": true, "bag": screen.Items{{"name": "Rope", "in": screen.Items{{"name": "Knot"}}}},
			}}})
			if err != nil {
				t.Fatalf("%s: %v\n%s", x.name, err, b.ed.Text())
			}
			widget.LayoutChild(v.Root, widget.NewContext(), geometry.Tight(geometry.Sz(1280, 720)))
			var texts []string
			for _, w := range all[*primitives.TextWidget](v.Root) {
				texts = append(texts, w.AccessibilityLabel())
			}
			return strings.Join(texts, ",")
		}
		if got := inGame(); got != x.want {
			t.Fatalf("%s: shows %q before", x.name, got)
		}
		p, _ := b.ed.File().PathOf(b.node("box"))
		b.Select(p)
		if err := b.MakePart("Box1", func(text string) error {
			files["ui/Box1.screen"] = &fstest.MapFile{Data: []byte(text)}
			return nil
		}, nil); err != nil {
			t.Fatal(x.name, err)
		}
		if got := inGame(); got != x.want {
			t.Errorf("%s: shows %q, want %q\n%s\n%s", x.name, got, x.want, b.ed.Text(), files["ui/Box1.screen"].Data)
		}
		if _, err := screen.Load("ui/Box1.screen", screen.Options{Files: files, Look: b.ed.Options().Look, Data: screen.Data{Preview: true}}); err != nil {
			t.Errorf("%s: the part alone: %v", x.name, err)
		}
	}
}

// A part that the screen cannot use leaves no file behind, which would keep
// its name from being used again.
func TestMakePartRemovesFile(t *testing.T) {
	b, files := partBench(t)
	was := b.ed.Text()
	p, _ := b.ed.File().PathOf(b.node("box"))
	b.Select(p)
	err := b.MakePart("Box1", func(string) error {
		files["ui/Box1.screen"] = &fstest.MapFile{Data: []byte("Column {")}
		return nil
	}, func() error { delete(files, "ui/Box1.screen"); return nil })
	if err == nil || len(files) != 0 || b.ed.Text() != was || b.selected() != "box" {
		t.Error(err, len(files), b.selected(), b.ed.Text())
	}
	if b.ed.Message() == "" {
		t.Error("no message")
	}
}

const sized = `Stack {
    Button { id: go; text: "Go"; x: 400; y: 300; when width < 700 { x: 10; y: 20; height: 60 } }
    Button { id: stay; text: "Stay"; x: 400; y: 400; when width < 700 { x: 10; y: 100 } }
}
`

// at returns where a widget stands on a screen with a width.
func (b *bench) at(id string, width float32) geometry.Rect {
	was := b.ed.Size()
	b.ed.SetSize(geometry.Sz(width, 720))
	b.frame()
	r := b.ed.Rect(b.node(id))
	b.ed.SetSize(was)
	b.frame()
	return r
}

func TestMakePartKeepsPlacesForSizes(t *testing.T) {
	b := setup(t, sized)
	files := b.ed.Options().Files.(fstest.MapFS)
	write := func(text string) error {
		files["ui/GoButton.screen"] = &fstest.MapFile{Data: []byte(text)}
		return nil
	}
	wide, small := b.at("go", 1280), b.at("go", 600)
	b.Select(screen.Path{0}, screen.Path{1})
	if err := b.MakePart("GoButton", write, nil); err == nil || len(files) != 0 {
		t.Fatal("one part of two widgets that move on their own: ", err)
	}
	b.Select(screen.Path{0})
	if err := b.MakePart("GoButton", write, nil); err != nil {
		t.Fatal(err)
	}
	b.frame()
	part := string(files["ui/GoButton.screen"].Data)
	if w, s := b.at("go", 1280), b.at("go", 600); w != wide || s != small {
		t.Errorf("stands at %v and %v, want %v and %v\n%s\n%s", w, s, wide, small, b.ed.Text(), part)
	}
	if strings.Contains(part, "x:") || !strings.Contains(part, "when width < 700 { height: 60 }") {
		t.Errorf("the part has the wrong values for small screens:\n%s", part)
	}
}

func TestWrapKeepsPlacesForSizes(t *testing.T) {
	for _, paths := range [][]screen.Path{{{0}}, {{0}, {1}}} {
		b := setup(t, sized)
		wide, small := b.at("go", 1280), b.at("go", 600)
		b.Select(paths...)
		if err := b.Wrap("Column"); err != nil {
			t.Fatal(err)
		}
		b.frame()
		if w, s := b.at("go", 1280), b.at("go", 600); w.Min != wide.Min || s.Min != small.Min {
			t.Errorf("%d widgets: at %v and %v, want %v and %v\n%s", len(paths), w, s, wide, small, b.ed.Text())
		}
		b.undone(sized)
	}
}

func TestPickButtons(t *testing.T) {
	b := setup(t, harbor)
	var asked []Pick
	b.cfg.Pick = func(p Pick, _ geometry.Point) { asked = append(asked, p) }
	p, _ := b.ed.File().PathOf(b.node("go"))
	b.Select(p)
	b.frame()
	b.press("Choose what it does: When clicked")
	if len(asked) != 1 || asked[0].Kind != PickAction {
		t.Fatal(asked)
	}
	if err := asked[0].Set("open.settings"); err != nil || !strings.Contains(b.ed.Text(), "action: open.settings") {
		t.Fatal(err, b.ed.Text())
	}
}

func TestButtonLooks(t *testing.T) {
	b := setup(t, harbor)
	p, _ := b.ed.File().PathOf(b.node("go"))
	b.Select(p)
	b.frame()
	all := all[*looks](b.Desk)
	if len(all) != 1 {
		t.Fatal("no pictures")
	}
	l := all[0]
	if len(l.drawn) != len(buttonStates) {
		l.update(126)
	}
	seen := map[string]string{}
	for _, x := range l.drawn {
		if x.img == nil {
			t.Fatal("nothing drawn for ", x.name)
		}
		if was := seen[string(x.img.Pix)]; was != "" {
			t.Errorf("%s looks like %s", x.name, was)
		}
		seen[string(x.img.Pix)] = x.name
	}
	if dir := os.Getenv("DESK_PICTURES"); dir != "" {
		b.click(b.toggleAt("title", 2), 0)
		b.click(b.toggleAt("stay", 1), 0)
		b.Select(p)
		b.frame()
		img, _ := b.win.Draw()
		f, err := os.Create(filepath.Join(dir, "desk.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}
