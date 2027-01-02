package uiscreen

import (
	"errors"
	"image"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/screen"
)

func TestPicture(t *testing.T) {
	files := fstest.MapFS{
		"ui/hud.screen": {Data: []byte(`Column {
    padding: 100
    Text { text: player.name; size: 40 }
    Label { }
}`)},
		"ui/Label.screen": {Data: []byte(`Text { text: "a form"; size: 40 }`)},
		"ui/bad.screen":   {Data: []byte("Column {\n    Tetx { }\n}")},
	}
	// ink is where the picture is not clear, as parts of its size.
	ink := func(img *image.RGBA) (x0, y0, x1, y1 float64) {
		var r image.Rectangle
		for y := range img.Rect.Dy() {
			for x := range img.Rect.Dx() {
				if img.RGBAAt(x, y).A > 0 {
					r = r.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		w, h := float64(img.Rect.Dx()), float64(img.Rect.Dy())
		return float64(r.Min.X) / w, float64(r.Min.Y) / h, float64(r.Max.X) / w, float64(r.Max.Y) / h
	}
	draw := func(w, h int) *image.RGBA {
		t.Helper()
		img, err := Picture(files, "ui/hud.screen", w, h, screen.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if img.Rect != image.Rect(0, 0, w, h) {
			t.Fatalf("%v, want %d × %d", img.Rect, w, h)
		}
		return img
	}
	full := draw(1280, 720)
	if full.RGBAAt(2, 2).A != 0 || full.RGBAAt(1200, 700).A != 0 {
		t.Error("the picture is not clear where there is nothing")
	}
	x0, y0, x1, y1 := ink(full)
	if x0 < 100./1280 || x0 > 110./1280 || y0 < 100./720 || x1 > .6 || y1 < 180./720 {
		t.Errorf("text at %.3f,%.3f to %.3f,%.3f", x0, y0, x1, y1)
	}
	// The same layout in a small picture.
	a0, b0, a1, b1 := ink(draw(320, 180))
	for _, d := range []float64{a0 - x0, b0 - y0, a1 - x1, b1 - y1} {
		if d > .02 || d < -.02 {
			t.Errorf("at 320 × 180 the text is at %.3f,%.3f to %.3f,%.3f, not %.3f,%.3f to %.3f,%.3f", a0, b0, a1, b1, x0, y0, x1, y1)
			break
		}
	}
	for _, size := range [][2]int{{333, 200}, {1, 1}, {1921, 1079}, {97, 1080}} {
		draw(size[0], size[1])
	}
	if img, err := Picture(files, "ui/hud.screen", 0, 10, screen.Options{}); err != nil || !img.Rect.Empty() {
		t.Errorf("an empty picture: %v, %v", img, err)
	}
	if _, err := Picture(files, "ui/gone.screen", 64, 64, screen.Options{}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing file: %v", err)
	}
	if _, err := Picture(files, "ui/bad.screen", 64, 64, screen.Options{}); err == nil || !strings.Contains(err.Error(), "bad.screen:2") {
		t.Errorf("a mistake in the file: %v", err)
	}
	if _, err := Picture(files, "../hud.screen", 64, 64, screen.Options{}); err == nil {
		t.Error("a path outside the project was read")
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := Picture(files, "ui/hud.screen", 320, 180, screen.Options{}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}
