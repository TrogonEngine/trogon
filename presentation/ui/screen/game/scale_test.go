package game

import (
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

func TestUI_SetScale(t *testing.T) {
	files := fstest.MapFS{"menu.screen": {Data: []byte(`Column { Button { id: ok; text: "OK"; width: 50%; when width < 900 { width: fill } } }`)}}
	u := New(Options{Options: screen.Options{Files: files}})
	if err := u.Open("menu"); err != nil {
		t.Fatal(err)
	}
	width := func() float32 {
		img, _ := u.Image()
		if img.Rect.Max != u.size {
			t.Errorf("the picture is %v, want %v", img.Rect.Max, u.size)
		}
		return u.Screen("menu").Widget("ok").(interface{ Bounds() geometry.Rect }).Bounds().Width()
	}
	for _, x := range []struct {
		width, height int
		scale, want   float32
	}{
		{1280, 720, 1, 640},
		{3840, 2160, 1, 640}, // the same on every display
		{3840, 2160, 1.5, 853},
		{1920, 1080, 1.25, 512},
		{1080, 1920, 1, 405},
		{1920, 1080, -3, 640}, // means 1
	} {
		u.Resize(x.width, x.height)
		u.SetScale(x.scale)
		if got := width(); got != x.want {
			t.Errorf("%d x %d at %v: the button is %v wide, want %v", x.width, x.height, x.scale, got, x.want)
		}
	}
}

type testDisplay struct {
	w, h  int
	ratio float64
}

func (d *testDisplay) FramebufferSize() (int, int) { return d.w, d.h }
func (d *testDisplay) ScaleFactor() float64        { return d.ratio }

func TestDisplayDPI(t *testing.T) {
	d := &testDisplay{900, 600, 1}
	calls := 0
	files := fstest.MapFS{"menu.screen": {Data: []byte(`AutoGrid { minCellWidth: 300
		Button { id: first; text: "A" }
		Button { id: second; text: "B"; action: pick }
		Button { id: third; text: "C" }
	}`)}}
	u := New(Options{Display: d, Options: screen.Options{Files: files, Data: screen.Data{Actions: map[string]func(){"pick": func() { calls++ }}}}})
	if err := u.Open("menu"); err != nil {
		t.Fatal(err)
	}
	pos := func() geometry.Rect {
		img, _ := u.Image()
		if img.Bounds().Dx() != d.w || img.Bounds().Dy() != d.h {
			t.Fatal(img.Bounds())
		}
		return u.Screen("menu").Widget("second").(interface{ Bounds() geometry.Rect }).Bounds()
	}
	if r := pos(); r.Min.X != 300 || r.Min.Y != 0 {
		t.Fatal(r)
	}
	d.ratio = 2
	u.Step(0)
	r := pos()
	if r.Min.X != 0 || r.Min.Y == 0 || r.Width() != 450 {
		t.Fatal(r)
	}
	u.Pointer(r.Center().X*2, r.Center().Y*2)
	u.Click(true)
	u.Click(false)
	if calls != 1 {
		t.Fatal("missed high-DPI click", calls)
	}
	d.w, d.h, d.ratio = 1125, 750, 1.25
	if r := pos(); r.Min.X != 300 || r.Min.Y != 0 {
		t.Fatal(r)
	}
	u.SetScale(2)
	if r := pos(); r.Min.X != 0 || r.Min.Y == 0 {
		t.Fatal(r)
	}
	d.w, d.h = 0, 0
	u.Step(0)
	if u.size.X != 1125 || u.size.Y != 750 {
		t.Fatal("lost display when minimized", u.size)
	}
}
