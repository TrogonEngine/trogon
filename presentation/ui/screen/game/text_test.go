package game

import (
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
)

const nameScreen = `Column {
    anchor: center
    TextField { id: name; value: player.name; width: 300; maxLength: 8; onSubmit: game.save }
    Button { id: ok; text: "OK"; action: back }
}`

type typist struct {
	*UI
	name  state.Signal[string]
	saved int
}

// startTyping opens a screen whose text field has the focus and the text.
func startTyping(t *testing.T, text string, o Options) *typist { //nolint:gocritic // like New
	t.Helper()
	w := &typist{name: state.NewSignal(text)}
	o.Options = screen.Options{
		Files: fstest.MapFS{"name.screen": {Data: []byte(nameScreen)}, "other.screen": {Data: []byte(`Button { id: b; text: "B" }`)}},
		Data: screen.Data{
			Values:  map[string]any{"player.name": w.name},
			Actions: map[string]func(){"game.save": func() { w.saved++ }},
		},
	}
	w.UI = New(o)
	t.Cleanup(w.CloseAll)
	if err := w.Open("name"); err != nil {
		t.Fatal(err)
	}
	w.Image()
	if w.Focused() != "name" {
		t.Fatalf("%q has the focus", w.Focused())
	}
	return w
}

func (w *typist) press(t *testing.T, all ...Button) {
	t.Helper()
	for _, b := range all {
		if !w.Button(b, true) || !w.Button(b, false) {
			t.Errorf("the screen does not take %v", b)
		}
	}
}

func (w *typist) typeText(t *testing.T, text string) {
	t.Helper()
	for _, r := range text {
		if !w.Type(r) {
			t.Errorf("the screen does not take %q", r)
		}
	}
}

// Every edit of a keyboard has a button.
func TestEditButtons(t *testing.T) {
	tests := []struct {
		name, start string
		buttons     []Button
		typed, want string
	}{
		{name: "erase at the end", start: "abc", buttons: []Button{End, Erase}, want: "ab"},
		{name: "erase at the start", start: "abc", buttons: []Button{Home, Erase}, want: "abc"},
		{name: "erase in the middle", start: "abc", buttons: []Button{End, Left, Erase}, want: "ac"},
		{name: "erase everything", start: "ab", buttons: []Button{End, Erase, Erase, Erase}, want: ""},
		{name: "delete at the start", start: "abc", buttons: []Button{Home, Delete}, want: "bc"},
		{name: "delete at the end", start: "abc", buttons: []Button{End, Delete}, want: "abc"},
		{name: "delete in the middle", start: "abc", buttons: []Button{Home, Right, Delete}, want: "ac"},
		{name: "type at the start", start: "bc", buttons: []Button{Home}, typed: "a", want: "abc"},
		{name: "type in the middle", start: "ac", buttons: []Button{Home, Right}, typed: "b", want: "abc"},
		{name: "erase the selection", start: "abc", buttons: []Button{SelectAll, Erase}, want: ""},
		{name: "delete the selection", start: "abc", buttons: []Button{SelectAll, Delete}, want: ""},
		{name: "type over the selection", start: "abc", buttons: []Button{SelectAll}, typed: "xy", want: "xy"},
		{name: "erase a rune of many bytes", start: "日本😀", buttons: []Button{End, Erase}, want: "日本"},
		{name: "delete a rune of many bytes", start: "😀é", buttons: []Button{Home, Delete}, want: "é"},
		{name: "move over runes of many bytes", start: "é😀日", buttons: []Button{End, Left, Left, Erase}, want: "😀日"},
		{name: "the most characters", start: "abcdefgh", buttons: []Button{End}, typed: "i", want: "abcdefgh"},
		{name: "control characters", start: "ab", buttons: []Button{End}, typed: "\b\x7f\r\n\t", want: "ab"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := startTyping(t, tt.start, Options{})
			w.press(t, tt.buttons...)
			w.typeText(t, tt.typed)
			if got := w.name.Get(); got != tt.want {
				t.Errorf("the name is %q, want %q", got, tt.want)
			}
		})
	}
}

// A held Erase goes on erasing, as a held key does.
func TestEraseRepeats(t *testing.T) {
	w := startTyping(t, "abcdef", Options{})
	w.press(t, End)
	w.Button(Erase, true)
	w.Step(repeatAfter + repeatEvery) // two more
	w.Button(Erase, false)
	w.Step(repeatAfter)
	if got := w.name.Get(); got != "abc" {
		t.Errorf("the name is %q", got)
	}
}

// Undo and Redo go to the text field in a menu, Accept submits it, and Up
// and Down leave it.
func TestTextFieldInAMenu(t *testing.T) {
	w := startTyping(t, "", Options{})
	w.typeText(t, "ab")
	w.press(t, Undo)
	if got := w.name.Get(); got != "a" {
		t.Errorf("after Undo the name is %q", got)
	}
	w.press(t, Redo)
	if got := w.name.Get(); got != "ab" {
		t.Errorf("after Redo the name is %q", got)
	}
	w.press(t, Accept)
	if w.saved != 1 {
		t.Errorf("Accept submits %d times", w.saved)
	}
	w.press(t, Down)
	if w.Focused() != "ok" {
		t.Errorf("after Down %q has the focus", w.Focused())
	}
	w.press(t, Erase, Home, End, SelectAll) // they mean nothing to a button
	if got := w.name.Get(); got != "ab" || w.Top() != "name" {
		t.Errorf("the name is %q in %q", got, w.Top())
	}
	w.CloseAll()
	for _, b := range []Button{Erase, Delete, Home, End, SelectAll, Undo, Redo} {
		if w.Button(b, true) || w.Button(b, false) {
			t.Errorf("%v does not go to the game", b)
		}
	}
}

// The edit buttons do not move the parts of the HUD.
func TestEditButtonsInTheHUD(t *testing.T) {
	w := startHUD(t)
	if !w.EditHUD() {
		t.Fatal("nothing to arrange")
	}
	before := w.HUD()
	w.tap(Erase, Delete, Home, End, SelectAll)
	if after := w.HUD(); !reflect.DeepEqual(after, before) {
		t.Errorf("the HUD changed from %+v to %+v", before, after)
	}
}

func TestPaste(t *testing.T) {
	w := startTyping(t, "ab", Options{})
	w.press(t, Home, Right)
	if !w.Paste("x\ny") {
		t.Error("the field does not take the text")
	}
	if got := w.name.Get(); got != "axyb" {
		t.Errorf("the name is %q", got)
	}
	if !w.Paste("12345678") {
		t.Error("the field does not take what fits")
	}
	if got := w.name.Get(); got != "axy1234b" {
		t.Errorf("the name is %q, want the eight that fit", got)
	}
	if w.Paste("z") {
		t.Error("a full field takes more")
	}
	w.press(t, SelectAll)
	if !w.Paste("日本語") || w.name.Get() != "日本語" {
		t.Errorf("over the selection the name is %q", w.name.Get())
	}
	w.press(t, Undo)
	if got := w.name.Get(); got != "axy1234b" {
		t.Errorf("after Undo the name is %q", got)
	}

	w.press(t, Down)
	if w.Paste("x") {
		t.Error("a button takes text")
	}
	w.CloseAll()
	if w.Paste("x") {
		t.Error("the game takes text")
	}
}

// fakeIME records what a text field asks of the input method.
type fakeIME struct {
	enabled  bool
	area     gpucontext.IMECursorArea
	purpose  gpucontext.ContentPurpose
	surround string
	cancels  int
}

func (f *fakeIME) SetIMEEnabled(enabled bool)                  { f.enabled = enabled }
func (f *fakeIME) SetIMECursorArea(a gpucontext.IMECursorArea) { f.area = a }
func (f *fakeIME) SetIMEContentType(p gpucontext.ContentPurpose, _ gpucontext.ContentHint) {
	f.purpose = p
}
func (f *fakeIME) SetIMESurroundingText(s gpucontext.IMESurroundingText) { f.surround = s.Text }
func (f *fakeIME) CancelIME()                                            { f.cancels++ }
func (f *fakeIME) IMECapabilities() gpucontext.IMECapabilities {
	return 0
}

func (w *typist) field(t *testing.T) *textfield.Widget {
	t.Helper()
	f, ok := w.Screen("name").Widget("name").(*textfield.Widget)
	if !ok {
		t.Fatal("no text field")
	}
	return f
}

// An input method composes at the caret, and commits or cancels.
func TestIME(t *testing.T) {
	w := startTyping(t, "a", Options{})
	w.press(t, End)
	if !w.IME(event.NewIMEEvent(event.IMECompositionStart)) ||
		!w.IME(event.NewIMECompositionUpdate("にほ", event.IMERange{Start: 6, End: 6}, event.IMERange{})) {
		t.Fatal("the field does not compose")
	}
	if f := w.field(t); f.CompositionText() != "にほ" || w.name.Get() != "a" {
		t.Errorf("composing %q, the name is %q", f.CompositionText(), w.name.Get())
	}
	w.IME(event.NewIMECompositionEnd("日本"))
	if got := w.name.Get(); got != "a日本" {
		t.Errorf("after the commit the name is %q", got)
	}

	// Back drops what is composed before it closes the menu.
	w.IME(event.NewIMECompositionUpdate("ご", event.IMEHiddenCursor, event.IMERange{}))
	w.press(t, Back)
	if w.Top() != "name" || w.field(t).Composing() || w.name.Get() != "a日本" {
		t.Errorf("after Back: top %q, composing %v, name %q", w.Top(), w.field(t).Composing(), w.name.Get())
	}
	w.press(t, Back)
	if w.Top() != "" {
		t.Error("the second Back does not close the menu")
	}
	if w.IME(event.NewIMEEvent(event.IMECompositionStart)) {
		t.Error("the game composes")
	}
}

// The window of an input method's candidates goes under the caret, in the
// points of the window or else in pixels.
func TestTextInput(t *testing.T) {
	for _, tt := range []struct {
		name   string
		resize func(*UI)
		k      float64 // points of the window for a point of the screen
	}{
		{"pixels", func(u *UI) { u.Resize(2560, 1440) }, 2},
		{"points", func(u *UI) { u.ResizeDPI(2560, 1440, 2) }, 1},
		{"points of a larger UI", func(u *UI) { u.ResizeDPI(2560, 1440, 2); u.SetScale(1.5) }, 1.5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := startTyping(t, "abc", Options{})
			tt.resize(w.UI)
			w.Image()
			in, ok := w.TextInput()
			if !ok || !in.HasCursorArea {
				t.Fatalf("no text input: %v %+v", ok, in)
			}
			b := w.field(t).ScreenBounds()
			a := in.CursorArea
			if a.X < float64(b.Min.X)*tt.k || a.X > float64(b.Max.X)*tt.k || a.Y < float64(b.Min.Y)*tt.k || a.Y+a.Height > float64(b.Max.Y)*tt.k+1 {
				t.Errorf("the caret %+v is outside of the field %v × %v", a, b, tt.k)
			}
			if in.Surrounding.Text != "abc" {
				t.Errorf("around the caret is %q", in.Surrounding.Text)
			}
			w.press(t, Down)
			if _, ok := w.TextInput(); ok {
				t.Error("a button takes text")
			}
		})
	}
}

// The text field that has the focus in the menu on top drives the input
// method.
func TestOptionsIME(t *testing.T) {
	ime := &fakeIME{}
	w := startTyping(t, "abc", Options{IME: ime})
	w.Resize(1280, 720)
	w.Image()
	if !ime.enabled || ime.surround != "abc" || ime.area.Height == 0 {
		t.Errorf("with the focus in the field: %+v", ime)
	}
	if in, _ := w.TextInput(); in.CursorArea != ime.area {
		t.Errorf("the caret is at %+v, not %+v", ime.area, in.CursorArea)
	}
	// The screen has as many points, and its caret stays where it is in them.
	before := ime.area
	w.Resize(2560, 1440)
	w.Image()
	if want := (gpucontext.IMECursorArea{X: 2 * before.X, Y: 2 * before.Y, Width: 2 * before.Width, Height: 2 * before.Height}); ime.area != want {
		t.Errorf("in twice the pixels the caret is at %+v, want %+v", ime.area, want)
	}

	w.IME(event.NewIMECompositionUpdate("に", event.IMEHiddenCursor, event.IMERange{}))
	w.press(t, Back)
	w.Image()
	if ime.cancels != 1 {
		t.Errorf("Back cancels %d times", ime.cancels)
	}

	if err := w.Open("other"); err != nil {
		t.Fatal(err)
	}
	if ime.enabled {
		t.Error("the menu below keeps the input method")
	}
	w.Close()
	if !ime.enabled {
		t.Error("the field does not get the input method back")
	}
	w.press(t, Down)
	if ime.enabled {
		t.Error("a button keeps the input method")
	}
	w.press(t, Up)
	if !ime.enabled {
		t.Error("the field does not take the input method again")
	}
	w.CloseAll()
	if ime.enabled {
		t.Error("the game keeps the input method")
	}
}
