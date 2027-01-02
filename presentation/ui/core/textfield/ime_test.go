package textfield_test

import (
	"testing"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Geometry of the recording canvas with the default painter: text starts
// at x=12 (horizontal padding) and every rune is 7px wide (14px font * 0.5).
const (
	imeTextX     float32 = 12
	imeRuneWidth float32 = 7
)

func imeSend(tf *textfield.Widget, ctx widget.Context, e *event.IMEEvent) bool {
	return tf.Event(ctx, e)
}

func imeUpdate(tf *textfield.Widget, ctx widget.Context, text string, cursor int) bool {
	return imeSend(tf, ctx, event.NewIMECompositionUpdate(text, event.IMERange{Start: cursor, End: cursor}, event.IMERange{}))
}

func lastDrawnText(t *testing.T, c *recordingCanvas) string {
	t.Helper()
	if len(c.drawTexts) == 0 {
		t.Fatal("no text drawn")
	}
	return c.drawTexts[len(c.drawTexts)-1].text
}

// A CJK composition shows its preedit without touching the value; the commit
// then replaces it with the converted text as a single edit.
func TestIME_CJKPreeditThenCommitIsOneEdit(t *testing.T) {
	var changes []string
	tf, ctx := focusedField(textfield.OnChange(func(s string) { changes = append(changes, s) }))

	if !imeSend(tf, ctx, event.NewIMEEvent(event.IMECompositionStart)) {
		t.Fatal("composition start not consumed")
	}
	if !tf.Composing() {
		t.Fatal("field should be composing after start")
	}
	for _, step := range []string{"き", "きゅ", "きゅう", "きゅうす", "きゅうすい"} {
		imeUpdate(tf, ctx, step, len(step))
	}
	if tf.Text() != "" || len(changes) != 0 {
		t.Fatalf("preedit changed the value: text %q, changes %v", tf.Text(), changes)
	}
	if tf.CompositionText() != "きゅうすい" {
		t.Fatalf("preedit = %q, want きゅうすい", tf.CompositionText())
	}

	canvas := &recordingCanvas{}
	tf.Draw(ctx, canvas)
	if got := lastDrawnText(t, canvas); got != "きゅうすい" {
		t.Errorf("drawn text = %q, want the preedit", got)
	}
	if len(canvas.drawRects) != 1 {
		t.Fatalf("want one underline rect, got %d", len(canvas.drawRects))
	}
	u := canvas.drawRects[0].r
	if u.Min.X != imeTextX || u.Max.X != imeTextX+5*imeRuneWidth || u.Height() != 1 {
		t.Errorf("underline = %v, want x %v..%v, 1px high", u, imeTextX, imeTextX+5*imeRuneWidth)
	}

	if !imeSend(tf, ctx, event.NewIMECompositionEnd("給水ポンプ")) {
		t.Fatal("commit not consumed")
	}
	if tf.Text() != "給水ポンプ" || tf.CursorPosition() != 5 {
		t.Fatalf("after commit: %q cursor %d, want 給水ポンプ cursor 5", tf.Text(), tf.CursorPosition())
	}
	if len(changes) != 1 || changes[0] != "給水ポンプ" {
		t.Fatalf("changes = %v, want one change to 給水ポンプ", changes)
	}
	if tf.Composing() || tf.CompositionText() != "" {
		t.Error("composition should end with the commit")
	}
	if tf.TakeIMECancel() {
		t.Error("a commit must not ask the platform to cancel")
	}

	// One undo step removes the whole commit.
	undoKey(tf, ctx)
	if tf.Text() != "" {
		t.Errorf("undo after commit = %q, want empty", tf.Text())
	}
	pressKey(tf, ctx, event.KeyY, event.ModCtrl)
	if tf.Text() != "給水ポンプ" {
		t.Errorf("redo = %q, want 給水ポンプ", tf.Text())
	}
}

// The preedit is shown at the caret and the IME cursor places the caret
// inside it.
func TestIME_PreeditCursorInTheMiddle(t *testing.T) {
	tf, ctx := focusedField(textfield.InitialValue("ab"))
	pressKey(tf, ctx, event.KeyLeft, event.ModNone) // a|b

	// No start event: an update alone begins a composition.
	imeUpdate(tf, ctx, "かな", len("か"))
	canvas := &recordingCanvas{}
	tf.Draw(ctx, canvas)

	if got := lastDrawnText(t, canvas); got != "aかなb" {
		t.Errorf("drawn text = %q, want aかなb", got)
	}
	if len(canvas.drawLines) != 1 {
		t.Fatalf("want one caret line, got %d", len(canvas.drawLines))
	}
	if x := canvas.drawLines[0].from.X; x != imeTextX+2*imeRuneWidth {
		t.Errorf("caret x = %v, want %v (after a and か)", x, imeTextX+2*imeRuneWidth)
	}
	if tf.Text() != "ab" || tf.CursorPosition() != 1 {
		t.Errorf("value %q cursor %d changed while composing", tf.Text(), tf.CursorPosition())
	}
}

// A hidden IME cursor draws no caret; an invalid one is moved to the end.
func TestIME_HiddenAndInvalidCursor(t *testing.T) {
	tf, ctx := focusedField()
	imeSend(tf, ctx, event.NewIMECompositionUpdate("かな", event.IMEHiddenCursor, event.IMERange{}))
	canvas := &recordingCanvas{}
	tf.Draw(ctx, canvas)
	if len(canvas.drawLines) != 0 {
		t.Errorf("hidden IME cursor drew %d caret lines", len(canvas.drawLines))
	}

	// Byte 1 is inside か: not trusted, the caret goes to the end.
	imeSend(tf, ctx, event.NewIMECompositionUpdate("かな", event.IMERange{Start: 1, End: 1}, event.IMERange{}))
	canvas = &recordingCanvas{}
	tf.Draw(ctx, canvas)
	if len(canvas.drawLines) != 1 || canvas.drawLines[0].from.X != imeTextX+2*imeRuneWidth {
		t.Errorf("invalid cursor: caret lines %v, want one at the preedit end", canvas.drawLines)
	}
}

// The clause being converted gets a heavier underline of its own.
func TestIME_TargetClauseUnderline(t *testing.T) {
	tf, ctx := focusedField()
	text := "給水ぽんぷ"
	target := event.IMERange{Start: 0, End: len("給水")}
	imeSend(tf, ctx, event.NewIMECompositionUpdate(text, target, target))
	canvas := &recordingCanvas{}
	tf.Draw(ctx, canvas)
	if len(canvas.drawRects) != 2 {
		t.Fatalf("want underline and target rects, got %d", len(canvas.drawRects))
	}
	tg := canvas.drawRects[1].r
	if tg.Min.X != imeTextX || tg.Max.X != imeTextX+2*imeRuneWidth || tg.Height() != 2 {
		t.Errorf("target = %v, want the first two runes, 2px high", tg)
	}
}

// A composition with a start but no preedit yet still shows the selection.
func TestIME_EmptyPreeditKeepsSelection(t *testing.T) {
	tf, ctx := focusedField(textfield.InitialValue("abc"))
	pressKey(tf, ctx, event.KeyA, event.ModCtrl)
	imeSend(tf, ctx, event.NewIMEEvent(event.IMECompositionStart))
	canvas := &recordingCanvas{}
	tf.Draw(ctx, canvas)
	if got := lastDrawnText(t, canvas); got != "abc" || len(canvas.drawRects) != 1 {
		t.Errorf("drawn text = %q with %d rects, want abc with its selection", got, len(canvas.drawRects))
	}
}

// Cancel and disable drop the preedit and leave the value alone, without
// asking the platform to cancel what it already ended.
func TestIME_CancelAndDisableRestoreValue(t *testing.T) {
	for _, kind := range []event.IMEEventType{event.IMECanceled, event.IMEDisabled} {
		t.Run(kind.String(), func(t *testing.T) {
			changed := 0
			tf, ctx := focusedField(textfield.InitialValue("給水"), textfield.OnChange(func(string) { changed++ }))
			imeUpdate(tf, ctx, "ぽんぷ", len("ぽんぷ"))
			if !imeSend(tf, ctx, event.NewIMEEvent(kind)) {
				t.Fatal("event not consumed")
			}
			if tf.Text() != "給水" || tf.Composing() || tf.CompositionText() != "" || changed != 0 {
				t.Fatalf("text %q composing %v preedit %q changes %d", tf.Text(), tf.Composing(), tf.CompositionText(), changed)
			}
			if tf.TakeIMECancel() {
				t.Error("a platform cancel must not be echoed back")
			}
			canvas := &recordingCanvas{}
			tf.Draw(ctx, canvas)
			if got := lastDrawnText(t, canvas); got != "給水" {
				t.Errorf("drawn text = %q, want 給水", got)
			}
		})
	}
}

// Committing over a selection replaces it; while composing the preedit is
// drawn in its place.
func TestIME_CommitReplacesSelection(t *testing.T) {
	tf, ctx := focusedField(textfield.InitialValue("給水バルブ"))
	pressKey(tf, ctx, event.KeyLeft, event.ModShift)
	pressKey(tf, ctx, event.KeyLeft, event.ModShift)
	pressKey(tf, ctx, event.KeyLeft, event.ModShift) // select バルブ

	imeUpdate(tf, ctx, "ぽんぷ", len("ぽんぷ"))
	canvas := &recordingCanvas{}
	tf.Draw(ctx, canvas)
	if got := lastDrawnText(t, canvas); got != "給水ぽんぷ" {
		t.Errorf("drawn text = %q, want 給水ぽんぷ", got)
	}
	if tf.Text() != "給水バルブ" {
		t.Errorf("value %q changed while composing", tf.Text())
	}

	imeSend(tf, ctx, event.NewIMECompositionEnd("ポンプ"))
	if tf.Text() != "給水ポンプ" {
		t.Fatalf("after commit: %q, want 給水ポンプ", tf.Text())
	}
	if start, end := tf.Selection(); start != end || tf.CursorPosition() != 5 {
		t.Errorf("selection %d-%d cursor %d, want collapsed at 5", start, end, tf.CursorPosition())
	}
	undoKey(tf, ctx)
	if tf.Text() != "給水バルブ" {
		t.Errorf("undo = %q, want 給水バルブ", tf.Text())
	}
}

// A commit that changes nothing reports no change: control characters are
// dropped and a full field takes no more text.
func TestIME_CommitWithoutChange(t *testing.T) {
	changed := 0
	tf, ctx := focusedField(textfield.InitialValue("ab"), textfield.MaxLength(2), textfield.OnChange(func(string) { changed++ }))
	imeSend(tf, ctx, event.NewIMECompositionEnd("\n\t"))
	imeSend(tf, ctx, event.NewIMECompositionEnd("c"))
	if tf.Text() != "ab" || changed != 0 {
		t.Errorf("text %q changes %d, want ab and none", tf.Text(), changed)
	}
}

// Losing focus cancels the composition and asks the platform to drop it once.
func TestIME_FocusLossCancels(t *testing.T) {
	tf, ctx := focusedField(textfield.InitialValue("給水"))
	imeUpdate(tf, ctx, "ぽんぷ", len("ぽんぷ"))
	tf.SetFocused(false)
	if tf.Composing() || tf.Text() != "給水" {
		t.Fatalf("after blur: composing %v text %q", tf.Composing(), tf.Text())
	}
	if !tf.TakeIMECancel() {
		t.Error("blur during composition should request a platform cancel")
	}
	if tf.TakeIMECancel() {
		t.Error("the cancel request should be taken once")
	}
	tf.SetFocused(false)
	if tf.TakeIMECancel() {
		t.Error("blur without composition must not request a cancel")
	}

	// IME events reach only the focused field.
	if imeUpdate(tf, ctx, "か", len("か")) || tf.Composing() {
		t.Error("an unfocused field took a composition")
	}
}

// Escape and CancelComposition drop the preedit and request a platform cancel.
func TestIME_EscapeAndProgrammaticCancel(t *testing.T) {
	tf, ctx := focusedField(textfield.InitialValue("給水"))
	imeUpdate(tf, ctx, "ぽんぷ", len("ぽんぷ"))
	if !pressKey(tf, ctx, event.KeyEscape, event.ModNone) {
		t.Fatal("Escape during composition not consumed")
	}
	if tf.Composing() || tf.Text() != "給水" || !tf.TakeIMECancel() {
		t.Fatalf("after Escape: composing %v text %q", tf.Composing(), tf.Text())
	}
	if pressKey(tf, ctx, event.KeyEscape, event.ModNone) {
		t.Error("Escape without a composition should not be consumed")
	}

	imeUpdate(tf, ctx, "ぽんぷ", len("ぽんぷ"))
	release := event.NewKeyEvent(event.KeyRelease, event.KeyEscape, 0, event.ModNone)
	tf.Event(ctx, release)
	if !tf.Composing() {
		t.Error("an Escape release should not cancel")
	}
	tf.CancelComposition()
	if tf.Composing() || !tf.TakeIMECancel() {
		t.Error("CancelComposition should drop the preedit and request a cancel")
	}
	tf.CancelComposition()
	if tf.TakeIMECancel() {
		t.Error("CancelComposition without a composition must not request a cancel")
	}
}

// Delete-surrounding removes bytes around the caret as one edit, clamped to
// whole characters.
func TestIME_DeleteSurrounding(t *testing.T) {
	changed := 0
	tf, ctx := focusedField(textfield.InitialValue("abcdef"), textfield.OnChange(func(string) { changed++ }))
	pressKey(tf, ctx, event.KeyHome, event.ModNone)
	for range 3 {
		pressKey(tf, ctx, event.KeyRight, event.ModNone)
	}
	imeSend(tf, ctx, event.NewIMEDeleteSurrounding(1, 2))
	if tf.Text() != "abf" || tf.CursorPosition() != 2 || changed != 1 {
		t.Fatalf("got %q cursor %d changes %d, want abf cursor 2 one change", tf.Text(), tf.CursorPosition(), changed)
	}
	undoKey(tf, ctx)
	if tf.Text() != "abcdef" {
		t.Errorf("undo = %q, want abcdef", tf.Text())
	}

	// Nothing to delete: no edit.
	tf.SetText("")
	imeSend(tf, ctx, event.NewIMEDeleteSurrounding(3, 3))
	if changed != 2 {
		t.Errorf("empty delete reported a change (%d changes)", changed)
	}
}

func TestIME_DeleteSurroundingClampsToRunes(t *testing.T) {
	tf, ctx := focusedField(textfield.InitialValue("あいう"))
	pressKey(tf, ctx, event.KeyLeft, event.ModNone) // あい|う, byte 6
	// 4 bytes back ends inside あ: only い goes. 1 byte forward is inside う:
	// nothing after the caret goes.
	imeSend(tf, ctx, event.NewIMEDeleteSurrounding(4, 1))
	if tf.Text() != "あう" || tf.CursorPosition() != 1 {
		t.Errorf("got %q cursor %d, want あう cursor 1", tf.Text(), tf.CursorPosition())
	}
	// Past both ends of the text.
	imeSend(tf, ctx, event.NewIMEDeleteSurrounding(100, 100))
	if tf.Text() != "" || tf.CursorPosition() != 0 {
		t.Errorf("got %q cursor %d, want empty", tf.Text(), tf.CursorPosition())
	}
}

// With a selection the counts apply outside it and the selection, with its
// direction, is kept.
func TestIME_DeleteSurroundingKeepsSelection(t *testing.T) {
	tf, ctx := focusedField(textfield.InitialValue("abcdef"))
	pressKey(tf, ctx, event.KeyLeft, event.ModNone)
	pressKey(tf, ctx, event.KeyLeft, event.ModNone)
	pressKey(tf, ctx, event.KeyLeft, event.ModShift)
	pressKey(tf, ctx, event.KeyLeft, event.ModShift) // ab[cd]ef, cursor at 2
	imeSend(tf, ctx, event.NewIMEDeleteSurrounding(1, 1))
	if tf.Text() != "acdf" {
		t.Fatalf("got %q, want acdf", tf.Text())
	}
	if start, end := tf.Selection(); start != 1 || end != 3 || tf.CursorPosition() != 1 {
		t.Errorf("selection %d-%d cursor %d, want 1-3 with cursor 1", start, end, tf.CursorPosition())
	}

	tf.SetText("abcdef")
	pressKey(tf, ctx, event.KeyHome, event.ModNone)
	pressKey(tf, ctx, event.KeyRight, event.ModNone)
	pressKey(tf, ctx, event.KeyRight, event.ModNone)
	pressKey(tf, ctx, event.KeyRight, event.ModShift)
	pressKey(tf, ctx, event.KeyRight, event.ModShift) // ab[cd]ef, cursor at 4
	imeSend(tf, ctx, event.NewIMEDeleteSurrounding(1, 1))
	if start, end := tf.Selection(); tf.Text() != "acdf" || start != 1 || end != 3 || tf.CursorPosition() != 3 {
		t.Errorf("got %q selection %d-%d cursor %d, want acdf 1-3 cursor 3", tf.Text(), start, end, tf.CursorPosition())
	}
}

func TestIME_UnknownEventAndDisabledField(t *testing.T) {
	tf, ctx := focusedField()
	if imeSend(tf, ctx, event.NewIMEEvent(event.IMEEventType(99))) {
		t.Error("unknown IME event consumed")
	}
	off, offCtx := focusedField(textfield.Disabled(true))
	if imeUpdate(off, offCtx, "か", len("か")) {
		t.Error("disabled field took a composition")
	}
	if _, ok := off.IMEInput(); ok {
		t.Error("disabled field should not ask for IME")
	}
}

// IMEInput reports the content type, the committed surrounding text with
// byte offsets, and the caret in window coordinates once drawn.
func TestIME_InputState(t *testing.T) {
	tf := textfield.New(textfield.InitialValue("あbc"))
	if _, ok := tf.IMEInput(); ok {
		t.Fatal("unfocused field should not ask for IME")
	}
	tf.SetBounds(geometry.NewRect(10, 20, 300, 48))
	tf.SetScreenOrigin(geometry.Pt(110, 220))
	tf.SetFocused(true)
	ctx := widget.NewContext()
	pressKey(tf, ctx, event.KeyHome, event.ModNone)
	pressKey(tf, ctx, event.KeyRight, event.ModShift) // [あ]bc, cursor after あ

	in, ok := tf.IMEInput()
	if !ok {
		t.Fatal("focused field should ask for IME")
	}
	want := gpucontext.IMESurroundingText{Text: "あbc", Cursor: 3, Anchor: 0}
	if in.Purpose != gpucontext.ContentPurposeNormal || in.Hints != gpucontext.ContentHintNone || in.Surrounding != want {
		t.Errorf("input = %+v, want normal purpose and surrounding %+v", in, want)
	}
	if in.HasCursorArea {
		t.Error("cursor area known before the first draw")
	}

	// The preedit is never part of the surrounding text.
	imeUpdate(tf, ctx, "か", len("か"))
	if in, _ := tf.IMEInput(); in.Surrounding != want {
		t.Errorf("surrounding while composing = %+v, want %+v", in.Surrounding, want)
	}

	tf.Draw(ctx, &recordingCanvas{})
	in, _ = tf.IMEInput()
	// か replaces the selected あ, so the caret after it is at
	// x = 10+12+7 draw-local, moved by the screen origin offset (100, 200).
	wantX := float64(10 + imeTextX + imeRuneWidth + 100)
	if !in.HasCursorArea || in.CursorArea.X != wantX || in.CursorArea.Y <= 220 || in.CursorArea.Height <= 0 || in.CursorArea.Width <= 0 {
		t.Errorf("cursor area = %+v (has %v), want x %v below y 220", in.CursorArea, in.HasCursorArea, wantX)
	}
}

func TestIME_InputPurposes(t *testing.T) {
	tests := []struct {
		typ     textfield.InputType
		purpose gpucontext.ContentPurpose
		hints   gpucontext.ContentHint
	}{
		{textfield.TypeText, gpucontext.ContentPurposeNormal, gpucontext.ContentHintNone},
		{textfield.TypeSearch, gpucontext.ContentPurposeNormal, gpucontext.ContentHintNone},
		{textfield.TypeEmail, gpucontext.ContentPurposeEmail, gpucontext.ContentHintNone},
		{textfield.TypeNumber, gpucontext.ContentPurposeNumber, gpucontext.ContentHintNone},
		{textfield.TypePassword, gpucontext.ContentPurposePassword, gpucontext.ContentHintHiddenText | gpucontext.ContentHintSensitiveData},
	}
	for _, tt := range tests {
		tf, _ := focusedField(textfield.InitialValue("secret"), textfield.InputTypeOpt(tt.typ))
		in, ok := tf.IMEInput()
		if !ok || in.Purpose != tt.purpose || in.Hints != tt.hints {
			t.Errorf("%s: purpose %s hints %s, want %s %s", tt.typ, in.Purpose, in.Hints, tt.purpose, tt.hints)
		}
		if tt.typ == textfield.TypePassword && in.Surrounding != (gpucontext.IMESurroundingText{}) {
			t.Errorf("password exposed surrounding text %+v", in.Surrounding)
		}
	}
}

// A password field masks the preedit too.
func TestIME_PasswordPreeditMasked(t *testing.T) {
	tf, ctx := focusedField(textfield.InitialValue("ab"), textfield.InputTypeOpt(textfield.TypePassword))
	imeUpdate(tf, ctx, "かな", len("かな"))
	canvas := &recordingCanvas{}
	tf.Draw(ctx, canvas)
	if got := lastDrawnText(t, canvas); got != "••••" {
		t.Errorf("drawn text = %q, want four mask characters", got)
	}
}

// A painter without PaintComposition still gets a visible underline.
func TestIME_FallbackUnderlineForOtherPainters(t *testing.T) {
	p := &testPainter{}
	tf, ctx := focusedField(textfield.PainterOpt(p))
	imeUpdate(tf, ctx, "かな", len("かな"))
	canvas := &recordingCanvas{}
	tf.Draw(ctx, canvas)
	if !p.called || p.state.DisplayText != "かな" || p.state.ShowSelection {
		t.Errorf("painter state = %+v, want the preedit and no selection", p.state)
	}
	if len(canvas.drawRects) != 1 || canvas.drawRects[0].color == (widget.Color{}) {
		t.Fatalf("want one colored fallback underline, got %v", canvas.drawRects)
	}
}

// A long preedit scrolls the field so the caret inside it stays visible.
func TestIME_LongPreeditScrollsToCaret(t *testing.T) {
	tf, ctx := focusedField()
	// 42 runes at 7px is 294px, wider than the 276px content area.
	long := "きゅうすいぽんぷのでんげんをいれてください"
	long += long
	imeUpdate(tf, ctx, long, len(long))
	tf.Draw(ctx, &recordingCanvas{})
	if tf.ScrollOffsetX() >= 0 {
		t.Errorf("scroll offset = %v, want the preedit end scrolled into view", tf.ScrollOffsetX())
	}
}
