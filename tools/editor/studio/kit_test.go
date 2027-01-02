package studio

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

func exampleStudio(t *testing.T) *studio {
	t.Helper()
	s, err := screenStudio(t, t.TempDir(), "screens/hud.screen", "../examples/minimal/screens/hud.screen", false)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Labels are cut to the width they are given, at any scale, and a label
// that fits is left alone.
func TestLabelsFit(t *testing.T) {
	var l labels
	l.begin()
	const long = "A marker with a much longer name than its row"
	for _, size := range []float64{11, 13, 26} {
		for _, width := range []int{0, 8, 40, 90, 200} {
			got := l.fit(long, size, true, width)
			if l.width(got, size, true) > float64(width) && got != "" {
				t.Fatalf("%q is wider than %d at %g", got, width, size)
			}
			if got != "" && got != long && !strings.HasSuffix(got, "…") {
				t.Fatalf("cut without an ellipsis: %q", got)
			}
		}
		if l.fit(long, size, true, 2000) != long {
			t.Fatal("cut a label that fits")
		}
	}
	// Labels from the last frame survive one more; older ones are dropped.
	k := labelKey{"Play", 13, 0xffffff, true}
	l.get(k)
	l.begin()
	if _, ok := l.old[k]; !ok {
		t.Fatal("label not kept")
	}
	l.begin()
	if _, ok := l.old[k]; ok {
		t.Fatal("unused label kept")
	}
}

// A scaled display gets an overlay at its own resolution, while clicks and
// controls stay in logical points.
func TestScaledOverlay(t *testing.T) {
	s := exampleStudio(t)
	size := image.Pt(1280, 800)
	for _, on := range []bool{false, true} {
		if on {
			s.execute(keyCanvas, false)
		}
		s.paint(size)
		want := append([]button(nil), s.buttons...)
		s.paintAt(size, size.Mul(2))
		if s.layer.Rect.Size() != size.Mul(2) || s.layerSize() != size || len(s.buttons) != len(want) {
			t.Fatal("scaled overlay", s.layer.Rect, s.layerSize(), len(s.buttons))
		}
		for i, b := range s.buttons {
			if b.bounds != want[i].bounds {
				t.Fatal("control moved with the scale", b.bounds, want[i].bounds)
			}
		}
	}
	s.paintAt(size, size.Mul(2))
	if d := s.design.shown(); d.ScaleFactor() != 2 || !d.at.In(image.Rectangle{Max: size}) || d.point(d.at.Min) != geometry.Pt(0, 0) {
		t.Fatal("the screen editor does not follow the scale", d.ScaleFactor(), d.at)
	}
	s.execute(keyCanvas, false)
	s.paintAt(size, size.Mul(2))
	if v := s.viewRect(size); s.layer.RGBAAt(2*v.Min.X+20, 2*v.Min.Y+20).A != 0 {
		t.Fatal("viewport must remain transparent")
	}
}

// Every control stays inside the window and clear of the others at the
// smallest size, so nothing is drawn under another panel.
func TestControlsDoNotOverlap(t *testing.T) {
	s := exampleStudio(t)
	for _, view := range []platform.Key{0, keyFlat, keyCanvas} {
		if view != 0 {
			s.execute(view, false)
		}
		for _, size := range []image.Point{{960, 600}, {1280, 800}, {2560, 1440}} {
			s.paint(size)
			for i, b := range s.buttons {
				if !b.bounds.In(image.Rectangle{Max: size}) || b.bounds.Empty() {
					t.Errorf("view %d at %v: control %d outside: %v", view, size, i, b.bounds)
				}
				for j, o := range s.buttons[:i] {
					if b.bounds.Overlaps(o.bounds) {
						t.Errorf("view %d at %v: controls %d %v and %d %v overlap", view, size, j, o.bounds, i, b.bounds)
					}
				}
			}
		}
	}
}

// Moving the pointer repaints only when it enters or leaves a control.
func TestHover(t *testing.T) {
	s := exampleStudio(t)
	size := image.Pt(1280, 800)
	s.paint(size)
	var play image.Rectangle
	for _, b := range s.buttons {
		if b.key == keyPlay {
			play = b.bounds
		}
	}
	at := play.Min.Add(image.Pt(4, play.Dy()/2))
	plain := s.layer.RGBAAt(at.X, at.Y)
	s.hover(center(viewportRect(size)))
	if s.painted != size {
		t.Fatal("repainted without a control under the pointer")
	}
	s.hover(at)
	if s.painted == size {
		t.Fatal("hover not shown")
	}
	s.paint(size)
	if s.layer.RGBAAt(at.X, at.Y) == plain {
		t.Fatal("hovered button looks the same")
	}
	s.hover(at.Add(image.Pt(3, 0)))
	if s.painted != size {
		t.Fatal("repainted inside the same control")
	}
}

// The switch reaches every view from every other one, and a view that
// cannot close keeps the screen and says why.
func TestViewSwitch(t *testing.T) {
	s := exampleStudio(t)
	size := image.Pt(1280, 800)
	click := func(i int) {
		t.Helper()
		s.paint(size)
		for _, b := range s.buttons {
			if b.field == "view/"+views[i].name {
				s.hit(center(b.bounds), size, false)
				return
			}
		}
		t.Fatal("no switch for", views[i].name)
	}
	for _, i := range []int{1, 2, 0, 2, 1, 0, 0} {
		click(i)
		if s.viewIndex() != i {
			t.Fatal("view", s.viewIndex(), "want", i, s.status)
		}
	}
	click(3) // no character is open, so Studio asks which one
	if s.viewIndex() != 0 || s.sheet == nil || s.sheet.name != "viewfile" {
		t.Fatal(s.viewIndex(), s.status)
	}
	s.closeSheet()
	click(2)
	s.execute(keyPlay, false)
	click(0)
	if s.viewIndex() != 2 || !strings.Contains(s.status, "stop Play") {
		t.Fatal("left a playing screen", s.status)
	}
}

// screenStudio opens Studio on a fresh project with the marker scene, the
// example catalogues and the screen at name, copied from src if given.
func screenStudio(t testing.TB, root, name, src string, recover bool) (*studio, error) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(root, "marker.scene")); err != nil {
		for _, suffix := range []string{"", ".meta"} {
			copyFile(t, "../examples/minimal/scenes/marker.scene"+suffix, filepath.Join(root, "marker.scene"+suffix))
		}
		for _, l := range []string{"en.json", "de.json"} {
			copyFile(t, "../examples/minimal/locale/"+l, filepath.Join(root, "locale", l))
		}
	}
	if src != "" {
		copyFile(t, src, filepath.Join(root, name))
	}
	app := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	s := &studio{root: root, path: "marker.scene", screenPath: name, recover: recover}
	return s, s.Init(app)
}

// A taller settings window should put its space between rows, without
// pushing the bottom section of either sidebar under the commands.
func TestSettingsSpacing(t *testing.T) {
	s, _ := projectPanel(t)
	for _, key := range []platform.Key{platform.KeyComma, platform.KeyPeriod} {
		s.execute(key, true)
		previous := 0
		if s.draft == nil {
			s.page = 7 // Saving & recovery: two switches among five rows
		}
		for _, size := range []image.Point{{960, 600}, {1088, 664}, {1280, 800}} {
			s.paint(size)
			fields := map[string]image.Rectangle{}
			for i, b := range s.buttons {
				if b.bounds.Empty() || !b.bounds.In(image.Rectangle{Max: size}) {
					t.Errorf("%v: %s is outside the window", size, b.field)
				}
				for _, other := range s.buttons[:i] {
					if b.bounds.Overlaps(other.bounds) {
						t.Errorf("%v: %s overlaps %s", size, b.field, other.field)
					}
				}
				fields[b.field] = b.bounds
			}
			if s.draft != nil {
				if fields["project/profiles"].Empty() || fields["project/review"].Empty() {
					t.Error("project commands missing")
				}
				continue
			}
			gap := fields["settings/save-play"].Min.Y - fields["settings/save-blur"].Max.Y
			if gap <= previous || gap < 20 {
				t.Errorf("%v: only %d points between switches", size, gap)
			}
			previous = gap
		}
		s.execute(platform.KeyEscape, false)
	}
}
