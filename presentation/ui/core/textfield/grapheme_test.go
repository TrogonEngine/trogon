package textfield_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"

	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
)

// Backspace, Delete and the arrows step over whole user-perceived
// characters: a letter with a combining accent, an emoji with a skin tone
// or joined by ZWJ, a flag.
func TestEditByGraphemeCluster(t *testing.T) {
	clusters := []string{"e\u0301", "👍🏽", "👩\u200d💻", "🇧🇷", "क्ष"}
	for _, c := range clusters {
		text := "a" + c + "b"
		field := func() (*textfield.Widget, widget.Context) {
			tf := textfield.New(textfield.InitialValue(text))
			tf.SetBounds(geometry.NewRect(0, 0, 300, 48))
			tf.SetFocused(true)
			return tf, widget.NewContext()
		}
		cRunes := len([]rune(c))

		tf, ctx := field()
		pressKey(tf, ctx, event.KeyLeft, event.ModNone) // before b
		pressKey(tf, ctx, event.KeyBackspace, event.ModNone)
		if tf.Text() != "ab" || tf.CursorPosition() != 1 {
			t.Errorf("%q: backspace left %q, cursor %d", c, tf.Text(), tf.CursorPosition())
		}

		tf, ctx = field()
		pressKey(tf, ctx, event.KeyHome, event.ModNone)
		pressKey(tf, ctx, event.KeyRight, event.ModNone) // after a
		pressKey(tf, ctx, event.KeyDelete, event.ModNone)
		if tf.Text() != "ab" || tf.CursorPosition() != 1 {
			t.Errorf("%q: delete left %q, cursor %d", c, tf.Text(), tf.CursorPosition())
		}

		tf, ctx = field()
		pressKey(tf, ctx, event.KeyHome, event.ModNone)
		pressKey(tf, ctx, event.KeyRight, event.ModNone)
		pressKey(tf, ctx, event.KeyRight, event.ModNone)
		if got := tf.CursorPosition(); got != 1+cRunes {
			t.Errorf("%q: right stopped at %d, want %d", c, got, 1+cRunes)
		}
		pressKey(tf, ctx, event.KeyLeft, event.ModNone)
		if got := tf.CursorPosition(); got != 1 {
			t.Errorf("%q: left stopped at %d, want 1", c, got)
		}
	}
}
