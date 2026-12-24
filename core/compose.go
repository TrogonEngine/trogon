package core

import (
	"math"
	"unicode/utf8"
)

// ComposeCode is the Code of an [InputCompose] event.
type ComposeCode uint16

const (
	// ComposeBegin starts a new preedit, replacing the previous one. X and
	// Y are the cursor's start and end as UTF-8 byte offsets in it, or both
	// -1 when the input method shows no cursor. The preedit's runes follow
	// as ComposeRune events.
	ComposeBegin ComposeCode = iota
	// ComposeRune appends the Unicode scalar in X to the preedit.
	ComposeRune
	// ComposeEnd ends the composition because the input method committed
	// it. The committed text follows as InputText.
	ComposeEnd
	// ComposeCancel ends the composition without committing anything.
	ComposeCancel
	// ComposeDelete asks the field to delete X UTF-8 bytes before its
	// caret and Y bytes after it.
	ComposeDelete

	composeCodes
)

// composeValid reports whether an InputCompose event's code and values are
// in range. Offsets are whole numbers that float32 holds exactly.
func (ev InputEvent) composeValid() bool {
	whole := func(v float32, lo float32) bool {
		return v >= lo && v <= 1<<24 && float32(math.Trunc(float64(v))) == v
	}
	switch ComposeCode(ev.Code) {
	case ComposeBegin:
		return whole(ev.X, -1) && whole(ev.Y, -1) && (ev.X < 0) == (ev.Y < 0) && ev.X <= ev.Y
	case ComposeRune:
		return ev.X >= 0 && ev.X <= utf8.MaxRune && float32(rune(ev.X)) == ev.X && utf8.ValidRune(rune(ev.X))
	case ComposeEnd, ComposeCancel:
		return true
	case ComposeDelete:
		return whole(ev.X, 0) && whole(ev.Y, 0)
	}
	return false
}

// ComposeEvents returns the events that show text as the preedit with the
// cursor from start to end (UTF-8 byte offsets, or both -1 for none).
func ComposeEvents(text string, start, end int) []InputEvent {
	evs := make([]InputEvent, 0, 1+utf8.RuneCountInString(text))
	evs = append(evs, InputEvent{Kind: InputCompose, Device: DeviceKeyboard, Code: uint16(ComposeBegin), X: float32(start), Y: float32(end)})
	for _, r := range text {
		evs = append(evs, InputEvent{Kind: InputCompose, Device: DeviceKeyboard, Code: uint16(ComposeRune), X: float32(r)})
	}
	return evs
}

// Composition rebuilds the preedit from InputCompose events. The zero value
// is no composition.
type Composition struct {
	// Active is true from a ComposeBegin to the ComposeEnd or
	// ComposeCancel that closes it.
	Active bool
	// Text is the preedit, and CursorStart and CursorEnd its cursor in
	// UTF-8 bytes, both -1 when hidden. They are clamped into Text.
	Text                   string
	CursorStart, CursorEnd int
}

// Apply updates c from ev and reports what ev was. Non-compose events
// return ComposeNone and leave c unchanged. ComposeDelete leaves c as it
// is: the field applies it.
func (c *Composition) Apply(ev InputEvent) ComposeCode {
	if ev.Kind != InputCompose {
		return ComposeNone
	}
	code := ComposeCode(ev.Code)
	switch code {
	case ComposeBegin:
		*c = Composition{Active: true, CursorStart: int(ev.X), CursorEnd: int(ev.Y)}
	case ComposeRune:
		if c.Active {
			c.Text += string(rune(ev.X))
		}
	case ComposeEnd, ComposeCancel:
		*c = Composition{}
	}
	return code
}

// Cursor returns the cursor clamped into Text, and whether it is shown.
func (c *Composition) Cursor() (start, end int, shown bool) {
	if c.CursorStart < 0 {
		return len(c.Text), len(c.Text), false
	}
	return min(c.CursorStart, len(c.Text)), min(c.CursorEnd, len(c.Text)), true
}

// ComposeNone is what [Composition.Apply] returns for other events.
const ComposeNone ComposeCode = math.MaxUint16
