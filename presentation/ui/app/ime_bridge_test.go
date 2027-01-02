package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
)

// fakeIMEController records the IMEController calls the window makes.
type fakeIMEController struct {
	calls []string
}

func (c *fakeIMEController) SetIMEEnabled(enabled bool) {
	c.calls = append(c.calls, fmt.Sprintf("enabled %v", enabled))
}

func (c *fakeIMEController) SetIMECursorArea(a gpucontext.IMECursorArea) {
	c.calls = append(c.calls, fmt.Sprintf("area %g,%g", a.X, a.Y))
}

func (c *fakeIMEController) SetIMEContentType(p gpucontext.ContentPurpose, h gpucontext.ContentHint) {
	c.calls = append(c.calls, fmt.Sprintf("content %s %s", p, h))
}

func (c *fakeIMEController) SetIMESurroundingText(s gpucontext.IMESurroundingText) {
	c.calls = append(c.calls, fmt.Sprintf("surrounding %q %d %d", s.Text, s.Cursor, s.Anchor))
}

func (c *fakeIMEController) CancelIME() { c.calls = append(c.calls, "cancel") }

func (c *fakeIMEController) IMECapabilities() gpucontext.IMECapabilities { return 0 }

// take returns the calls since the last take.
func (c *fakeIMEController) take() []string {
	calls := c.calls
	c.calls = nil
	return calls
}

// imePlatform is a PlatformProvider that is also the IME controller, as
// gogpu's App is.
type imePlatform struct {
	mockPlatformProvider
	fakeIMEController
}

// imeEventSource adds the composition update and the IMEEventSource
// lifecycle callbacks to mockEventSource.
type imeEventSource struct {
	mockEventSource
	onUpdate   func(gpucontext.IMEState)
	onCanceled func()
	onDisabled func()
	onDelete   func(gpucontext.IMEDeleteSurroundingEvent)
}

func (m *imeEventSource) OnIMECompositionUpdate(fn func(gpucontext.IMEState)) { m.onUpdate = fn }
func (m *imeEventSource) OnIMECanceled(fn func())                             { m.onCanceled = fn }
func (m *imeEventSource) OnIMEDisabled(fn func())                             { m.onDisabled = fn }
func (m *imeEventSource) OnIMEDeleteSurrounding(fn func(gpucontext.IMEDeleteSurroundingEvent)) {
	m.onDelete = fn
}

var _ gpucontext.IMEEventSource = (*imeEventSource)(nil)

func newIMEApp(t *testing.T, opts ...textfield.Option) (*App, *textfield.Widget, *imeEventSource, *imePlatform) {
	t.Helper()
	es := &imeEventSource{}
	pp := &imePlatform{}
	a := New(WithEventSource(es), WithPlatformProvider(pp))
	tf := textfield.New(opts...)
	tf.SetBounds(geometry.NewRect(0, 0, 300, 48))
	a.Window().SetRoot(tf)
	return a, tf, es, pp
}

// caretArea is the area call the window should make for tf's caret.
func caretArea(t *testing.T, tf *textfield.Widget) string {
	t.Helper()
	in, ok := tf.IMEInput()
	if !ok || !in.HasCursorArea {
		t.Fatalf("field reports no cursor area (ok %v)", ok)
	}
	return fmt.Sprintf("area %g,%g", in.CursorArea.X, in.CursorArea.Y)
}

func wantCalls(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("IME calls:\n  got  %s\n  want %s", strings.Join(got, "; "), strings.Join(want, "; "))
	}
}

// Platform composition callbacks reach the focused text field as IME events.
func TestIMEBridge_RoutesPlatformEvents(t *testing.T) {
	a, tf, es, _ := newIMEApp(t)
	a.Window().Context().RequestFocus(tf)

	es.onIMECompositionStart()
	if !tf.Composing() {
		t.Fatal("composition start did not reach the focused field")
	}
	pre := "きゅうすい"
	es.onUpdate(gpucontext.IMEState{Composing: true, CompositionText: pre, Cursor: gpucontext.IMETextRange{Start: len(pre), End: len(pre)}})
	if tf.CompositionText() != pre || tf.Text() != "" {
		t.Fatalf("preedit %q value %q, want %q and no value", tf.CompositionText(), tf.Text(), pre)
	}
	es.onUpdate(gpucontext.IMEState{Composing: true, CompositionText: pre, Cursor: gpucontext.IMETextRange{Start: -1, End: -1}})
	if tf.CompositionText() != pre {
		t.Fatalf("hidden-cursor update lost the preedit")
	}
	es.onIMECompositionEnd("給水ポンプ")
	if tf.Text() != "給水ポンプ" || tf.Composing() {
		t.Fatalf("after commit: %q composing %v", tf.Text(), tf.Composing())
	}

	es.onDelete(gpucontext.IMEDeleteSurroundingEvent{Before: len("プ")})
	if tf.Text() != "給水ポン" {
		t.Fatalf("after delete-surrounding: %q, want 給水ポン", tf.Text())
	}
	es.onDelete(gpucontext.IMEDeleteSurroundingEvent{Before: -1})
	if tf.Text() != "給水ポン" {
		t.Fatalf("an invalid delete-surrounding changed the text to %q", tf.Text())
	}

	for _, end := range []func(){es.onCanceled, es.onDisabled} {
		es.onUpdate(gpucontext.IMEState{Composing: true, CompositionText: "ぷ", Cursor: gpucontext.IMETextRange{Start: 3, End: 3}})
		end()
		if tf.Composing() || tf.Text() != "給水ポン" {
			t.Fatalf("after cancel/disable: composing %v text %q", tf.Composing(), tf.Text())
		}
	}
}

// IME events pushed through HandleEvent take the same route, and without a
// focused widget they go nowhere.
func TestIMEBridge_HandleEventAndNoFocus(t *testing.T) {
	a, tf, _, _ := newIMEApp(t)
	w := a.Window()

	w.HandleEvent(event.NewIMECompositionUpdate("か", event.IMERange{Start: 3, End: 3}, event.IMERange{}))
	if tf.Composing() {
		t.Fatal("an unfocused field received a composition")
	}
	w.HandleIMEEvent(nil)

	w.Context().RequestFocus(tf)
	a.HandleEvent(event.NewIMECompositionUpdate("か", event.IMERange{Start: 3, End: 3}, event.IMERange{}))
	if tf.CompositionText() != "か" {
		t.Fatalf("HandleEvent did not deliver the IME event, preedit %q", tf.CompositionText())
	}
}

// A platform without IMEEventSource still delivers composition, and an app
// without an IME controller works with IME events all the same.
func TestIMEBridge_WithoutOptionalInterfaces(t *testing.T) {
	es := &mockEventSource{}
	a := New(WithEventSource(es))
	if a.Window().IMEController() != nil {
		t.Fatal("found an IME controller where there is none")
	}
	tf := textfield.New()
	a.SetRoot(tf)
	a.Window().Context().RequestFocus(tf)
	a.Frame()
	es.onIMECompositionStart()
	es.onIMECompositionEnd("仮名")
	if tf.Text() != "仮名" {
		t.Fatalf("commit without IMEEventSource: %q", tf.Text())
	}
	a.Window().DrawTo(&mockCanvas{})
	a.Window().ClearAfterPaint()
}

// The controller is enabled for a focused text field, kept up to date as its
// text and caret change, and disabled when focus leaves for a widget that
// does not take text.
func TestIMEBridge_ControllerFollowsFocus(t *testing.T) {
	a, tf, _, pp := newIMEApp(t, textfield.InitialValue("ab"))
	w := a.Window()
	ctrl := &pp.fakeIMEController
	if w.IMEController() != gpucontext.IMEController(pp) {
		t.Fatal("the platform provider's IME controller was not found")
	}
	a.Frame()
	wantCalls(t, ctrl.take()) // nothing focused: IME left alone

	w.Context().RequestFocus(tf)
	a.Frame()
	wantCalls(t, ctrl.take(), "enabled true", "content Normal None", `surrounding "ab" 2 2`)

	w.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyUnknown, 'c', event.ModNone))
	wantCalls(t, ctrl.take(), `surrounding "abc" 3 3`)

	// Drawing places the caret; moving it moves the cursor area.
	w.DrawTo(&mockCanvas{})
	atEnd := caretArea(t, tf)
	wantCalls(t, ctrl.take(), atEnd)
	w.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyLeft, 0, event.ModNone))
	w.DrawTo(&mockCanvas{})
	afterB := caretArea(t, tf)
	wantCalls(t, ctrl.take(), `surrounding "abc" 2 2`, afterB)
	if atEnd == afterB {
		t.Errorf("cursor area did not move with the caret: %s", afterB)
	}

	// Nothing changed: nothing sent.
	a.Frame()
	w.ClearAfterPaint()
	wantCalls(t, ctrl.take())

	other := newMockWidget()
	w.Context().RequestFocus(other)
	a.Frame()
	wantCalls(t, ctrl.take(), "enabled false")

	w.Context().RequestFocus(tf)
	a.Frame()
	wantCalls(t, ctrl.take(), "enabled true", "content Normal None", `surrounding "abc" 2 2`, afterB)

	w.Context().RequestFocus(nil)
	a.Frame()
	wantCalls(t, ctrl.take(), "enabled false")
}

// Escape during a composition and moving focus away from one cancel it at
// the platform; moving between two text fields keeps IME enabled.
func TestIMEBridge_CancelOnEscapeAndFocusSwitch(t *testing.T) {
	a, tf, es, pp := newIMEApp(t, textfield.InitialValue("ab"))
	w := a.Window()
	ctrl := &pp.fakeIMEController
	pw := textfield.New(textfield.InputTypeOpt(textfield.TypePassword))

	w.Context().RequestFocus(tf)
	a.Frame()
	ctrl.take()

	es.onUpdate(gpucontext.IMEState{Composing: true, CompositionText: "か", Cursor: gpucontext.IMETextRange{Start: 3, End: 3}})
	wantCalls(t, ctrl.take())
	w.HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyEscape, 0, event.ModNone))
	if tf.Composing() {
		t.Fatal("Escape did not cancel the composition")
	}
	wantCalls(t, ctrl.take(), "cancel")

	es.onUpdate(gpucontext.IMEState{Composing: true, CompositionText: "か", Cursor: gpucontext.IMETextRange{Start: 3, End: 3}})
	w.Context().RequestFocus(pw)
	a.Frame()
	wantCalls(t, ctrl.take(), "cancel", "content Password HiddenText|SensitiveData", `surrounding "" 0 0`)
	if tf.Composing() || tf.Text() != "ab" {
		t.Errorf("focus switch left composing %v text %q", tf.Composing(), tf.Text())
	}

	// A programmatic cancel reaches the platform on the next frame.
	w.Context().RequestFocus(tf)
	a.Frame()
	ctrl.take()
	es.onUpdate(gpucontext.IMEState{Composing: true, CompositionText: "か", Cursor: gpucontext.IMETextRange{Start: 3, End: 3}})
	tf.CancelComposition()
	a.Frame()
	wantCalls(t, ctrl.take(), "cancel")
}

// A disabled field with focus is treated as a widget that takes no text.
func TestIMEBridge_DisabledFieldGetsNoIME(t *testing.T) {
	a, tf, _, pp := newIMEApp(t, textfield.Disabled(true))
	a.Window().Context().RequestFocus(tf)
	a.Frame()
	wantCalls(t, pp.take())
}

// Replacing the controller disables IME on the old one and enables it on the
// new one for the focused field.
func TestIMEBridge_SetIMEController(t *testing.T) {
	a, tf, _, pp := newIMEApp(t)
	w := a.Window()
	w.Context().RequestFocus(tf)
	a.Frame()
	pp.take()

	w.SetIMEController(pp) // same controller: no-op
	wantCalls(t, pp.take())

	next := &fakeIMEController{}
	w.SetIMEController(next)
	wantCalls(t, pp.take(), "enabled false")
	wantCalls(t, next.take(), "enabled true", "content Normal None", `surrounding "" 0 0`)
	if w.IMEController() != gpucontext.IMEController(next) {
		t.Error("IMEController() does not report the new controller")
	}

	w.SetIMEController(nil)
	wantCalls(t, next.take(), "enabled false")
	a.Frame()
	wantCalls(t, next.take())
}

func TestFindIMEController(t *testing.T) {
	ctrl := &fakeIMEController{}
	if got := findIMEController(nil, &mockPlatformProvider{}, ctrl); got != gpucontext.IMEController(ctrl) {
		t.Errorf("findIMEController = %v, want the controller", got)
	}
	if got := findIMEController(nil, &mockWindowProvider{}); got != nil {
		t.Errorf("findIMEController = %v, want nil", got)
	}
}
