package offscreen_test

import (
	"bytes"
	"image"
	"strconv"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Damage covers what a change painted, and the picture is the same as one
// drawn anew.
func TestWindow_Damage(t *testing.T) {
	for _, direct := range []bool{false, true} {
		t.Run("direct="+strconv.FormatBool(direct), func(t *testing.T) {
			checkWindowDamage(t, direct)
		})
	}
}

func checkWindowDamage(t *testing.T, direct bool) {
	t.Helper()
	tree := func(top string) (widget.Widget, state.Signal[string]) {
		s := state.NewSignal(top)
		return primitives.VBox(
			primitives.Text("").ContentSignal(s).FontSize(20),
			primitives.Sized(primitives.Box(), primitives.Fixed(10), primitives.Fixed(60)),
			primitives.Text("stays").FontSize(20),
		), s
	}
	root, top := tree("one")
	w := offscreen.NewWindow(root)
	defer w.Close()
	w.Direct = direct
	w.Resize(200, 150, 2)
	img, _ := w.Draw()
	if w.Damage() != img.Rect {
		t.Errorf("direct %v: the first picture damages %v", direct, w.Damage())
	}
	for range 5 {
		w.Draw()
	}
	if _, changed := w.Draw(); changed || !w.Damage().Empty() {
		t.Errorf("direct %v: drew %v, damage %v without a change", direct, changed, w.Damage())
	}

	top.Set("two")
	img, _ = w.Draw()
	damage := w.Damage()
	if damage.Empty() || damage.Max.Y > 60*2 {
		t.Errorf("direct %v: changing the top text damages %v", direct, damage)
	}
	freshRoot, _ := tree("two")
	fresh := offscreen.NewWindow(freshRoot)
	defer fresh.Close()
	fresh.Direct = direct
	fresh.Resize(200, 150, 2)
	if want, _ := fresh.Draw(); !bytes.Equal(img.Pix, want.Pix) {
		t.Errorf("direct %v: the picture differs from a new one", direct)
	}
	if stays := image.Rect(0, 121, 400, 300); stays.Overlaps(damage) {
		t.Errorf("direct %v: damage %v reaches the text that stays", direct, damage)
	}

	// Drawing the same picture again damages nothing.
	w.RequestRedraw()
	if _, changed := w.Draw(); !changed || !w.Damage().Empty() {
		t.Errorf("direct %v: the same picture drew %v, damage %v", direct, changed, w.Damage())
	}
}
