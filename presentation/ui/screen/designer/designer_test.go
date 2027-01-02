package designer

import (
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gg "github.com/trogonengine/canvas"

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/render"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// window shows an editor as a program would.
type window struct {
	*app.App
	ed     *Editor
	canvas *Canvas
	mouse  geometry.Point
}

func show(t *testing.T, ed *Editor) *window {
	t.Helper()
	w := &window{App: app.New(), ed: ed}
	w.Window().HandleResize(1400, 860)
	w.SetRoot(New(ed, Style{}, nil))
	w.Frame()
	w.canvas = find[*Canvas](w.Window().Root())
	w.draw(t, "")
	return w
}

func find[T widget.Widget](w widget.Widget) (found T) {
	var walk func(w widget.Widget) bool
	walk = func(w widget.Widget) bool {
		if x, ok := w.(T); ok {
			found = x
			return true
		}
		for _, c := range w.Children() {
			if walk(c) {
				return true
			}
		}
		return false
	}
	walk(w)
	return found
}

// draw draws a frame, and saves it if DESIGNER_SHOTS names a folder.
func (w *window) draw(t *testing.T, name string) {
	t.Helper()
	w.Frame()
	dc := gg.NewContext(1400, 860)
	defer func() { _ = dc.Close() }()
	w.Window().DrawTo(render.NewCanvas(dc, 1400, 860))
	dir := os.Getenv("DESIGNER_SHOTS")
	if dir == "" || name == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, dc.Image()); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}

// place returns the window position of a point of the screen.
func (w *window) place(p geometry.Point) geometry.Point {
	at := w.canvas.toCanvas(p).Sub(w.canvas.Bounds().Min)
	return at.Add(w.canvas.ScreenOrigin())
}

func (w *window) send(kind event.MouseEventType, p geometry.Point) {
	buttons := event.ButtonState(0)
	if kind != event.MouseRelease {
		buttons = event.ButtonStateLeft
	}
	w.mouse = p
	w.Window().HandleEvent(event.NewMouseEvent(kind, event.ButtonLeft, buttons, p, p, 0))
}

func (w *window) drag(from, to geometry.Point) {
	w.send(event.MousePress, w.place(from))
	for i := range 4 {
		k := float32(i+1) / 4
		w.send(event.MouseMove, w.place(geometry.Pt(from.X+(to.X-from.X)*k, from.Y+(to.Y-from.Y)*k)))
	}
}

func (w *window) key(k event.Key, mods event.Modifiers) {
	w.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, k, 0, mods))
	w.Window().HandleEvent(event.NewKeyEvent(event.KeyRelease, k, 0, mods))
}

func TestCanvasSelects(t *testing.T) {
	w := show(t, open(t, sample))
	n := at(w.ed, 1, 1)
	p := w.ed.Rect(n).Center()
	w.send(event.MousePress, w.place(p))
	w.send(event.MouseRelease, w.place(p))
	if w.ed.Selected() != n {
		t.Fatalf("selected %v", w.ed.Selected())
	}
	w.draw(t, "selected")
	w.key(event.KeyEscape, 0)
	if w.ed.Selected() != at(w.ed, 1) {
		t.Error("Esc does not select the row")
	}
	w.key(event.KeyDelete, 0)
	if got := outline(w.ed.File().Root.Kids()); got != "Text Stack(Text)" {
		t.Errorf("after Delete: %s", got)
	}
	w.key(event.KeyZ, event.ModCtrl)
	if w.ed.Text() != sample {
		t.Error("Ctrl+Z does not bring it back")
	}
}

func TestCanvasMovesInAStack(t *testing.T) {
	w := show(t, open(t, sample))
	r := w.ed.Rect(at(w.ed, 2, 0))
	w.drag(r.Center(), r.Center().Add(geometry.Pt(21, -11)))
	w.draw(t, "stack")
	w.send(event.MouseRelease, w.mouse)
	n := at(w.ed, 2, 0)
	if n.Get("x").Text != "24" || n.Get("y").Text != "-12" {
		t.Errorf("got %s", n)
	}
	w.key(event.KeyLeft, 0)
	if at(w.ed, 2, 0).Get("x").Text != "23" {
		t.Errorf("after Left: %s", at(w.ed, 2, 0))
	}
	w.ed.Undo()
	w.ed.Undo()
	if w.ed.Text() != sample {
		t.Error("the drag is more than one step of undo")
	}
}

func TestCanvasReordersAndMovesIntoOthers(t *testing.T) {
	w := show(t, open(t, sample))
	text, row := w.ed.Rect(at(w.ed, 0)), w.ed.Rect(at(w.ed, 1, 0))
	w.drag(text.Center(), geometry.Pt(row.Max.X-2, row.Center().Y))
	w.draw(t, "into-row")
	if w.ed.Text() != sample {
		t.Error("the file changes before the release")
	}
	w.send(event.MouseRelease, w.mouse)
	if got := outline(w.ed.File().Root.Kids()); got != "Row(Button Text Button) Stack(Text)" {
		t.Errorf("got %s", got)
	}
	w.ed.Undo()

	stack := w.ed.Rect(at(w.ed, 2))
	w.drag(w.ed.Rect(at(w.ed, 1, 1)).Center(), stack.Min.Add(geometry.Pt(60, 40)))
	w.send(event.MouseRelease, w.mouse)
	n := w.ed.Selected()
	if got := outline(w.ed.File().Root.Kids()); got != "Text Row(Button) Stack(Text Button)" || n.Get("x").Kind != screen.Number {
		t.Errorf("got %s, %s", got, n)
	}
	w.ed.Undo()

	// Below everything in the column is its end.
	w.drag(text.Center(), geometry.Pt(20, 600))
	w.send(event.MouseRelease, w.mouse)
	if got := outline(w.ed.File().Root.Kids()); got != "Row(Button Button) Stack(Text) Text" {
		t.Errorf("got %s", got)
	}
}

func TestCanvasResizes(t *testing.T) {
	w := show(t, open(t, sample))
	w.ed.Select(at(w.ed, 2))
	r := w.ed.Rect(at(w.ed, 2))
	w.drag(r.Max, r.Max.Add(geometry.Pt(42, 18)))
	w.send(event.MouseRelease, w.mouse)
	if n := at(w.ed, 2); n.Get("width").Text != "244" || n.Get("height").Text != "120" {
		t.Errorf("got %s", n)
	}
	w.ed.Undo()
	if w.ed.Text() != sample {
		t.Error("the resize is more than one step of undo")
	}

	// A centered widget grows to both sides, so its edge stays at the
	// pointer.
	w.ed.Select(at(w.ed, 2, 0))
	r = w.ed.Rect(at(w.ed, 2, 0))
	to := geometry.Pt(r.Max.X+40, r.Center().Y)
	w.drag(geometry.Pt(r.Max.X, r.Center().Y), to)
	w.send(event.MouseRelease, w.mouse)
	if got := w.ed.Rect(at(w.ed, 2, 0)).Max.X; got < to.X-Grid || got > to.X+Grid {
		t.Errorf("the edge is at %v, the pointer at %v", got, to.X)
	}
}

// Esc during a drag takes it back.
func TestCanvasCancels(t *testing.T) {
	w := show(t, open(t, sample))
	r := w.ed.Rect(at(w.ed, 2, 0))
	w.drag(r.Center(), r.Center().Add(geometry.Pt(20, 20)))
	w.key(event.KeyEscape, 0)
	w.send(event.MouseRelease, w.mouse)
	if w.ed.Text() != sample {
		t.Errorf("got\n%s", w.ed.Text())
	}
}

// The inspector follows the selection, applies what is typed, and says what
// is wrong with it.
func TestInspector(t *testing.T) {
	w := show(t, open(t, sample))
	w.ed.Select(at(w.ed, 2))
	w.Frame()
	width := w.field(t, "width")
	if got := width.Text(); got != "200" {
		t.Fatalf("width shows %q", got)
	}
	w.Window().Context().RequestFocus(width)
	w.key(event.KeyEnd, 0)
	w.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, event.Key5, '5', 0))
	if got := at(w.ed, 2).Get("width").Text; got != "2005" {
		t.Errorf("width is %s", got)
	}
	w.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyX, 'x', 0))
	if w.ed.Message() == "" || at(w.ed, 2).Get("width").Text != "2005" {
		t.Error("a wrong value is not reported")
	}
	w.draw(t, "inspector")
	background := w.field(t, "background")
	w.Window().Context().RequestFocus(background)
	for _, r := range "#f80" { // the first ones are no color yet
		w.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyUnknown, r, 0))
	}
	if got := at(w.ed, 2).Get("background").Text; got != "#f80" || w.ed.Message() != "" {
		t.Errorf("background is %q, message %q", got, w.ed.Message())
	}
	w.ed.Undo()
	if got := background.Text(); got != "" {
		t.Errorf("after undo, background shows %q", got)
	}
	w.ed.Undo()
	w.Window().Context().ReleaseFocus(width)
	w.ed.SetSize(geometry.Sz(800, 600))
	if got := width.Text(); got != "200" {
		t.Errorf("after undo, width shows %q", got)
	}
	w.ed.Select(nil)
	w.draw(t, "nothing")
}

// A choice shows what the file says, and follows the undo.
func TestInspectorChoice(t *testing.T) {
	w := show(t, open(t, `Text { text: "Hi"; bold: true; antialias: high }`))
	w.ed.Select(w.ed.File().Root)
	w.Frame()
	var got []string
	var walk func(x widget.Widget)
	walk = func(x widget.Widget) {
		if d, ok := x.(*dropdown.Widget); ok {
			got = append(got, d.SelectedValue())
		}
		for _, c := range x.Children() {
			walk(c)
		}
	}
	walk(w.Window().Root())
	if !slices.Contains(got, "true") || !slices.Contains(got, "high") {
		t.Errorf("the inspector shows %q", got)
	}
}

func (w *window) field(t *testing.T, name string) *textfield.Widget {
	t.Helper()
	var found *textfield.Widget
	var walk func(x widget.Widget)
	walk = func(x widget.Widget) {
		if f, ok := x.(*textfield.Widget); ok && strings.HasPrefix(f.AccessibilityLabel(), name+". ") {
			found = f
		}
		for _, c := range x.Children() {
			walk(c)
		}
	}
	walk(w.Window().Root())
	if found == nil {
		t.Fatalf("no field %s", name)
	}
	return found
}

func TestValuesReadBack(t *testing.T) {
	for _, c := range []struct {
		kind screen.Kind
		src  string // as in a file
		want string // as shown
	}{
		{screen.KindText, `"Hello, you"`, "Hello, you"}, {screen.KindText, "player.name", "{player.name}"}, {screen.KindText, `"{} gold"`, "{} gold"},
		{screen.KindNumber, "-1.5", "-1.5"}, {screen.KindNumber, "player.hp", "player.hp"}, {screen.KindSize, "fill", "fill"}, {screen.KindColor, `"#f80"`, "#f80"},
		{screen.KindColor, "primary", "primary"}, {screen.KindSides, "[8, 16]", "8, 16"}, {screen.KindSides, "8", "8"},
		{screen.KindTexts, `["One", "Two words"]`, "One, Two words"}, {screen.KindTexts, "video.modes", "{video.modes}"},
		{screen.KindTexts, `["Port, North", "Pier"]`, `["Port, North", "Pier"]`},
		{screen.KindTexts, `["{player.name}"]`, `["{player.name}"]`},
		{screen.KindTexts, `[" North ", ""]`, `[" North ", ""]`},
		{screen.KindTexts, `[]`, `[]`},
		{screen.KindColors, `["#f80", primary, "#0008"]`, "#f80, primary, #0008"}, {screen.KindNumbers, "[0, 0.5, 1]", "0, 0.5, 1"},
		{screen.KindAny, `"x"`, `"x"`}, {screen.KindAny, "player.hp", "player.hp"},
	} {
		v, err := screen.ParseValue(c.src)
		if err != nil {
			t.Fatal(err)
		}
		shown := showValue(c.kind, v)
		if shown != c.want {
			t.Errorf("%s shows as %q, want %q", c.src, shown, c.want)
		}
		if back, err := readValue(c.kind, shown); err != nil || back.String() != v.String() {
			t.Errorf("%q reads as %s, %v, want %s", shown, back, err, c.src)
		}
	}
	for _, c := range []struct {
		kind       screen.Kind
		typed, src string
	}{
		{screen.KindColors, "#fff, ", `["#fff"]`}, {screen.KindColors, `["#fff", error]`, `["#fff", error]`}, {screen.KindNumbers, "0,.5", "[0, .5]"}, {screen.KindNumbers, " ", ""},
	} {
		if v, err := readValue(c.kind, c.typed); err != nil || v.String() != c.src {
			t.Errorf("%q reads as %s, %v, want %s", c.typed, v, err, c.src)
		}
	}
	if _, err := readValue(screen.KindColors, "#fff, a b"); err == nil {
		t.Error("two words are a color")
	}
	if _, err := readValue(screen.KindSize, "fill; x: 1"); err == nil {
		t.Error("a second property got in")
	}
}

// A change of the file from outside shows, unless it would lose work.
func TestFollowsTheFile(t *testing.T) {
	dir := t.TempDir()
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(dir, "a.screen"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(sample)
	ed, err := Open("a.screen", screen.Options{Files: os.DirFS(dir)})
	if err != nil {
		t.Fatal(err)
	}
	a := app.New()
	saves := 0
	d := New(ed, Style{}, func() { saves++ }).Watch(time.Millisecond)
	a.SetRoot(d)
	wait := func(done func() bool) bool {
		for range 500 {
			a.Frame()
			if done() {
				return true
			}
			time.Sleep(time.Millisecond)
		}
		return false
	}
	write("Text { text: \"new\" }\n")
	if !wait(func() bool { return ed.File().Root.Type == "Text" }) || ed.Dirty() {
		t.Fatal("the change does not show")
	}
	ed.Undo()
	if ed.Text() != sample || !ed.Dirty() {
		t.Error("the change cannot be undone")
	}
	write("Text { text: \"newer\" }\n")
	if wait(func() bool { return ed.Text() != sample }) {
		t.Error("the change overwrites work that is not saved")
	}
	a.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyS, 0, event.ModCtrl))
	if saves != 1 {
		t.Error("Ctrl+S does not save")
	}
}

// Leave room for the scrollbar and keep neighboring inputs distinct even
// when the editor is near its minimum size.
func TestInspectorFieldSpacing(t *testing.T) {
	w := show(t, open(t, sample))
	w.ed.Select(at(w.ed, 2))
	for _, size := range []geometry.Size{geometry.Sz(960, 460), geometry.Sz(1400, 860)} {
		w.Window().HandleResize(int(size.Width), int(size.Height))
		w.draw(t, "")
		top, next := w.field(t, "width"), w.field(t, "height")
		if h := top.Bounds().Height(); h < 30 || next.ScreenOrigin().Y-top.ScreenOrigin().Y-h < 6 {
			t.Errorf("at %v the fields have height %v and start at %v and %v", size, h, top.ScreenOrigin(), next.ScreenOrigin())
		}
		if room := size.Width - top.ScreenOrigin().X - top.Bounds().Width(); room < 16 || room > 20 {
			t.Errorf("at %v the right inset is %v", size, room)
		}
	}
}
