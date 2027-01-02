package primitives_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestTextEffects_Sources(t *testing.T) {
	width := func(w *primitives.TextWidget) float32 {
		all := w.CurrentEffects()
		if len(all) == 0 {
			return 0
		}
		return all[0].(textfx.Outline).Width
	}
	text := primitives.Text("a")
	if width(text) != 0 {
		t.Error("a new text has effects")
	}
	list := []textfx.Effect{textfx.Outline{Width: 1}}
	text.Effects(list...)
	list[0] = textfx.Outline{Width: 9}
	if width(text) != 1 {
		t.Error("the text must keep a list of its own")
	}
	text.EffectsFn(func() []textfx.Effect { return []textfx.Effect{textfx.Outline{Width: 2}} })
	if width(text) != 2 {
		t.Error("a function must come before a list")
	}
	sig := state.NewSignal([]textfx.Effect{textfx.Outline{Width: 3}})
	text.EffectsSignal(sig)
	if width(text) != 3 {
		t.Error("a signal must come before a function")
	}
	sig.Set(nil)
	if width(text) != 0 {
		t.Error("a signal without effects must win too")
	}
}

func TestTextEffects_NoLayout(t *testing.T) {
	ctx := widget.NewContext()
	size := func(w *primitives.TextWidget) geometry.Size {
		return w.Layout(ctx, geometry.Loose(geometry.Sz(100, 100)))
	}
	plain, with := primitives.Text("some longer text"), primitives.Text("some longer text").Effects(textfx.Outline{Width: 8})
	if a, b := size(plain), size(with); a != b {
		t.Errorf("effects change the size from %v to %v", a, b)
	}
	widget.LayoutChild(with, ctx, geometry.Loose(geometry.Sz(100, 100)))
	with.ClearRedraw()
	with.Effects(textfx.Outline{Width: 9})
	if !with.NeedsRedraw() || !with.IsLayoutCacheValid() {
		t.Errorf("new effects need a redraw (%v) but no layout (%v)", with.NeedsRedraw(), !with.IsLayoutCacheValid())
	}
}

// A canvas that cannot draw the pictures shows the text without them.
func TestTextEffects_PlainFallback(t *testing.T) {
	canvas := &uitest.MockCanvas{}
	text := primitives.Text("a").Effects(textfx.Outline{Width: 8})
	text.SetBounds(geometry.NewRect(0, 0, 50, 20))
	text.Draw(widget.NewContext(), canvas)
	if len(canvas.Texts) != 1 || canvas.Texts[0].Text != "a" || len(canvas.Images) != 0 {
		t.Errorf("drew %d texts and %d images", len(canvas.Texts), len(canvas.Images))
	}
}

func TestTextEffects_SignalRedraws(t *testing.T) {
	sig := state.NewSignal([]textfx.Effect{textfx.Outline{Width: 3}})
	text := primitives.Text("a").EffectsSignal(sig)
	ctx := widget.NewContext()
	var dirty []widget.Widget
	sched := state.NewScheduler(func(w []widget.Widget) { dirty = append(dirty, w...) })
	ctx.SetScheduler(sched)
	widget.MountTree(text, ctx)
	sig.Set(nil)
	sched.Flush()
	if len(dirty) != 1 {
		t.Errorf("%d widgets are drawn again, want the text", len(dirty))
	}
	widget.UnmountTree(text)
	sig.Set([]textfx.Effect{textfx.Outline{}})
	sched.Flush()
	if len(dirty) != 1 {
		t.Error("a text that was removed still follows its signal")
	}
}
