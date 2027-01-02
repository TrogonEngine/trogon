package studio

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/presentation/ui/core/checkbox"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// layoutAuthor edits a screen through Studio's input, as a person does.
type layoutAuthor struct {
	t    *testing.T
	s    *studio
	size image.Point
}

func (a layoutAuthor) send(pt image.Point, evs ...core.InputEvent) {
	for _, ev := range evs {
		if a.s.design.on {
			a.s.designEvent(ev, pt)
		} else if ev.Kind == core.InputPress && ev.Device == core.DeviceKeyboard {
			a.s.execute(ev.Code, false)
		}
		a.step(0)
	}
}

// step draws and passes the time without input.
func (a layoutAuthor) step(rest time.Duration) {
	if a.s.painted != a.size {
		a.s.paint(a.size)
	}
	a.s.stepDesign(time.Now().Add(rest))
}

func (a layoutAuthor) key(keys ...platform.Key) {
	var down, up []core.InputEvent
	for _, k := range keys {
		down = append(down, core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: k})
		up = append(up, core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: k})
	}
	a.send(image.Pt(640, 400), append(down, up...)...)
}

func (a layoutAuthor) drag(from, to image.Point) {
	move := core.InputEvent{Kind: core.InputPointer, Device: core.DeviceMouse}
	button := core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse, Code: platform.MouseLeft}
	a.send(from, move, button)
	if from != to {
		a.send(from.Add(to).Div(2), move)
		a.send(to, move)
	}
	button.Kind = core.InputRelease
	a.send(to, button)
}

func (a layoutAuthor) click(pt image.Point) { a.drag(pt, pt) }

// find returns the widgets of the view of a type.
func find[T widget.Widget](a layoutAuthor) (all []T) {
	var walk func(widget.Widget)
	walk = func(w widget.Widget) {
		if x, ok := w.(T); ok {
			all = append(all, x)
		}
		for _, c := range w.Children() {
			walk(c)
		}
	}
	walk(a.s.design.shown().App.Window().Root())
	return all
}

// middle returns a point of Studio: the middle of a widget's node on the
// canvas.
func (a layoutAuthor) middle(id string) image.Point {
	a.t.Helper()
	ed, canvas := a.s.design.s.Editor, find[*designer.Canvas](a)[0]
	var at *screen.Node
	ed.File().Root.Walk(func(n *screen.Node) bool {
		if nodeID(n) == id {
			at = n
		}
		return true
	})
	if at != nil {
		b, k := canvas.ScreenBounds(), canvas.Zoom()
		c, size := ed.Rect(at).Center(), ed.Size()
		return a.s.design.editor.at.Min.Add(image.Pt(
			int(b.Min.X+(b.Width()-size.Width*k)/2+c.X*k), int(b.Min.Y+(b.Height()-size.Height*k)/2+c.Y*k)))
	}
	a.t.Fatal("no widget ", id)
	return image.Point{}
}

func copyFile(t testing.TB, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(to), 0o755)
	}
	if err == nil {
		err = os.WriteFile(to, data, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func savePNG(t *testing.T, name string, img image.Image) {
	t.Helper()
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(f, img), f.Close()); err != nil {
		t.Fatal(err)
	}
}

func nodeID(n *screen.Node) string { return n.Get("id").Text }

func designStudio(t *testing.T, root string, recover bool) (layoutAuthor, *core.App, error) {
	t.Helper()
	for _, suffix := range []string{"", ".meta"} {
		copyFile(t, "../examples/minimal/scenes/marker.scene"+suffix, filepath.Join(root, "marker.scene"+suffix))
	}
	app := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	s := &studio{root: root, path: "marker.scene", screenPath: "ui/settings.screen", recover: recover}
	return layoutAuthor{t, s, image.Pt(1280, 800)}, app, s.Init(app)
}

const settings = `Stack {
    Column {
        id: form
        anchor: center
        width: 420
        padding: 24
        gap: 12
        background: surface

        Text { id: title; text: "Mail"; style: heading }
        TextField { id: address; placeholder: "Address"; width: fill }
        Checkbox { id: notify; text: "Tell me about new mail" }
        Button { id: save; text: "Save"; action: mail.save }
    }
}
`

func writeSettings(t *testing.T, root string) string {
	t.Helper()
	path := filepath.Join(root, "ui", "settings.screen")
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(settings), 0o600)); err != nil {
		t.Fatal(err)
	}
	return path
}

// The layout of a program that is not a game is edited with the mouse and
// the keyboard, undone, tried, saved and left.
func TestDesignScreen(t *testing.T) {
	root := t.TempDir()
	path := writeSettings(t, root)
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.s.paint(a.size)
	a.key(keyCanvas)
	d := &a.s.design
	if !d.on {
		t.Fatal(a.s.status)
	}
	a.step(0)
	if c := a.s.layer.RGBAAt(640, 400); c == (color.RGBA{}) {
		t.Error("nothing is drawn")
	}
	if name := os.Getenv("STUDIO_PNG"); name != "" {
		a.click(a.middle("notify"))
		savePNG(t, name, a.s.layer)
	}

	// A change inside the layer has to reach the window.
	layer := a.s.layer
	a.s.changed = image.Rectangle{}
	a.click(a.middle("address"))
	if a.s.layer == layer && a.s.changed != d.editor.at {
		t.Error("the window is not told of the change: ", a.s.changed)
	}

	// Drag the button above the title.
	order := func() (ids string) {
		for _, n := range d.s.File().Root.Kids()[0].Kids() {
			ids += nodeID(n) + " "
		}
		return ids
	}
	top := a.middle("title")
	a.drag(a.middle("save"), top.Sub(image.Pt(0, 8)))
	if order() != "save title address notify " {
		t.Fatal("order after the drag: ", order())
	}
	a.key(platform.KeyLeftControl, platform.KeyZ)
	if order() != "title address notify save " || d.mods != 0 {
		t.Fatal("order after undo: ", order())
	}

	// Letters go to a text field, also those that are keys of Studio.
	a.click(a.middle("title"))
	var entry image.Point
	for _, f := range find[*textfield.Widget](a) {
		if strings.HasPrefix(f.AccessibilityLabel(), "Text. ") {
			c := f.ScreenBounds().Center()
			entry = d.editor.at.Min.Add(image.Pt(int(c.X), int(c.Y)))
		}
	}
	a.click(entry)
	a.key(platform.KeyEnd)
	a.key(keyCanvas)
	a.send(entry, core.InputEvent{Kind: core.InputText, Device: core.DeviceKeyboard, X: 'u'})
	a.key(platform.KeyEnter)
	if !d.on || !strings.Contains(d.s.Text(), `"Mailu"`) {
		t.Fatalf("typed into the field: on %v, %s", d.on, d.s.Text())
	}
	if _, dirty := a.s.title(); !dirty || !a.s.design.dirty {
		t.Error("the title has no star")
	}

	// Try the screen: its own controls work.
	a.key(keyPlay)
	if d.live == nil {
		t.Fatal(a.s.status)
	}
	a.step(0)
	box := find[*checkbox.Widget](a)[0]
	b := box.ScreenBounds().Center()
	k := d.live.ScaleFactor()
	// Every click changes it, beyond what the focus and the pointer do.
	var looks [3][]byte
	for i := range looks {
		a.click(d.live.at.Min.Add(image.Pt(int(float64(b.X)*k), int(float64(b.Y)*k))))
		a.step(time.Second)
		looks[i] = slices.Clone(a.s.layer.Pix)
	}
	if bytes.Equal(looks[0], looks[1]) || !bytes.Equal(looks[0], looks[2]) {
		t.Error("the checkbox of the running screen does not react")
	}
	text := d.s.Text()
	a.key(platform.KeyEscape)
	if d.live != nil || d.s.Text() != text {
		t.Error("Play changed the screen")
	}

	a.key(platform.KeyLeftControl, platform.KeyS)
	if data, _ := os.ReadFile(path); string(data) != text || d.s.Dirty() {
		t.Errorf("%s: saved %s", a.s.status, data)
	}
	a.click(a.middle("title")) // the canvas has the focus
	a.key(keyCanvas)
	if d.on {
		t.Error("U did not leave the view")
	}
	a.key(platform.KeyTab) // the scene has the keys again
}

// A change is in the journal after a moment without input, so that a crash
// does not lose it.
func TestDesignRecovers(t *testing.T) {
	root := t.TempDir()
	writeSettings(t, root)
	a, app, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.s.paint(a.size)
	a.key(keyCanvas)
	a.click(a.middle("save"))
	a.key(platform.KeyDelete)
	a.step(time.Second)
	want := a.s.design.s.Text()
	if strings.Contains(want, "mail.save") {
		t.Fatal("the button is still there")
	}
	if err := errors.Join(a.s.design.s.Close(), a.s.scene.Document.Close(), app.Shutdown()); err != nil {
		t.Fatal(err)
	}

	if _, _, err := designStudio(t, root, false); !errors.Is(err, document.ErrRecovery) {
		t.Errorf("got %v", err)
	}
	a, _, err = designStudio(t, root, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := a.s.design.s; got.Text() != want || !got.Dirty() {
		t.Errorf("recovered %s", got.Text())
	}
}

// A look is changed in the view like the screen: Studio's undo and save are for
// it, and a crash leaves it in the journal.
func TestDesignLook(t *testing.T) {
	root := t.TempDir()
	path := writeSettings(t, root)
	look := filepath.Join(filepath.Dir(path), "Warm.screen")
	holds := func(file, text string) bool {
		data, _ := os.ReadFile(file)
		return strings.Contains(string(data), text)
	}
	for file, text := range map[string]string{path: "Text { id: title; text: \"Hi\"; size: 90; Warm {} }\n", look: "Effects { Glow {} }\n"} {
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, app, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.key(keyCanvas)
	ed := a.s.design.s
	ed.Select(ed.File().Root)
	if err := errors.Join(ed.EditLook("Warm"), ed.Add("Shine {}")); err != nil {
		t.Fatal(err)
	}
	a.key(platform.KeyLeftControl, platform.KeyZ)
	if _, dirty := ed.LookDraft(); dirty {
		t.Error("Ctrl+Z does not take the effect back")
	}
	a.key(platform.KeyLeftControl, platform.KeyY)
	a.key(platform.KeyLeftControl, platform.KeyS)
	if !holds(look, "Shine") || ed.Dirty() || ed.EditLook("Warm") == nil {
		t.Errorf("Ctrl+S does not save it, or ends the editing: %s", a.s.status)
	}
	if err := ed.Add("Outline {}"); err != nil {
		t.Fatal(err)
	}
	a.step(time.Second)
	if err := errors.Join(ed.Close(), a.s.scene.Document.Close(), app.Shutdown()); err != nil { // as in a crash
		t.Fatal(err)
	}
	if a, _, err = designStudio(t, root, true); err != nil {
		t.Fatal(err)
	}
	if d, there := a.s.design.s.LookDraft(); !there || !strings.Contains(d.Text, "Outline") || holds(look, "Outline") {
		t.Errorf("recovered %+v", d)
	}
}

// The window sends the letter of a shortcut too, and no field may get it.
func TestDesignText(t *testing.T) {
	root := t.TempDir()
	writeSettings(t, root)
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.key(keyCanvas)
	field := find[*textfield.Widget](a)[0]
	a.s.design.shown().App.Window().Context().RequestFocus(field)
	key := func(kind core.InputKind, code platform.Key) {
		a.send(image.Pt(640, 400), core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: code})
	}
	letter := func(r rune, held ...platform.Key) {
		for _, k := range held {
			key(core.InputPress, k)
		}
		a.send(image.Pt(640, 400), core.InputEvent{Kind: core.InputText, X: float32(r)})
		for _, k := range held {
			key(core.InputRelease, k)
		}
	}
	letter('z', platform.KeyLeftControl)
	letter('l', platform.KeyLeftSuper)
	letter('a')
	letter('B', platform.KeyLeftShift)
	letter('@', platform.KeyLeftControl, platform.KeyRightAlt) // AltGr on Windows
	if got := field.Text(); got != "aB@" {
		t.Errorf("the field has %q", got)
	}
}

// The example's HUD shows in every language of the project, and saving one
// that does not fit in German says so.
func TestDesignLanguages(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"en", "de"} {
		copyFile(t, "../examples/minimal/locale/"+name+".json", filepath.Join(root, "locale", name+".json"))
	}
	if err := os.MkdirAll(filepath.Join(root, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("../examples/minimal/screens/hud.screen")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "ui/settings.screen")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.key(keyCanvas)
	if err := a.s.design.s.Err(); err != nil {
		t.Fatal(err)
	}
	a.step(0)
	if out := os.Getenv("STUDIO_HUD_PNG"); out != "" {
		savePNG(t, out, a.s.layer)
	}
	var names []string
	for range 4 {
		a.key(platform.KeyLeftControl, platform.KeyL)
		names = append(names, a.s.status)
	}
	if got := strings.Join(names, " "); !strings.Contains(got, "pseudo") || !strings.Contains(got, "de") || !strings.Contains(got, "en") {
		t.Errorf("languages: %s", got)
	}

	a.key(platform.KeyLeftControl, platform.KeyS)
	if want := "Saved    /    ui/settings.screen"; a.s.status != want {
		t.Errorf("got %q", a.s.status)
	}
	if err := a.s.design.s.Change("", func(f *screen.File) *screen.Node {
		var use *screen.Node
		f.Root.Walk(func(n *screen.Node) bool {
			if nodeID(n) == "use" {
				use = n
			}
			return true
		})
		use.Set("width", screen.NumberValue(100))
		return use
	}); err != nil {
		t.Fatal(err)
	}
	a.key(platform.KeyLeftControl, platform.KeyS)
	if !strings.HasPrefix(a.s.status, "Saved    /    Button use ") {
		t.Errorf("got %q", a.s.status)
	}
}

// Without it the window passes on keys, but no letters.
func TestWindowTakesText(t *testing.T) {
	if !new(studio).windowConfig(nil).TextInput {
		t.Error("nobody can type into the fields of the screen view")
	}
}
