package screen

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"testing"
	"testing/fstest"
	"time"
)

// Building a screen again does not decode its pictures again, a file that
// changed shows its new picture, and one that nothing shows is let go.
func TestPicturesAreShared(t *testing.T) {
	file := func(c color.Color) *fstest.MapFile {
		img := image.NewRGBA(image.Rect(0, 0, 3, 5))
		for i := range 15 {
			img.Set(i%3, i/3, c)
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		return &fstest.MapFile{Data: b.Bytes()}
	}
	red, blue := color.RGBA{201, 7, 3, 255}, color.RGBA{3, 7, 201, 255}
	files := fstest.MapFS{
		"a.screen": {Data: []byte("Column {\n\tImage { source: \"a.png\" }\n\tImage { source: \"b.png\" }\n\twhen width < 600 { gap: 8 }\n}\n")},
		"a.png":    file(red), "b.png": file(red),
	}
	picture := func(name string) *loadedPicture {
		t.Helper()
		p, err := loadPicture(files, name)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	is := func(p *loadedPicture, c color.Color) bool {
		return color.RGBAModel.Convert(p.Image().At(1, 1)) == c && p.Bounds() == [2]float32{3, 5}
	}
	func() {
		v, err := Load("a.screen", Options{Files: files})
		if err != nil {
			t.Fatal(err)
		}
		p := picture("a.png")
		runtime.GC()
		if picture("a.png") != p || picture("b.png") != p || !is(p, red) {
			t.Error("a picture that a screen shows is decoded again")
		}
		files["a.png"] = file(blue)
		if n := picture("a.png"); n == p || !is(n, blue) || !is(picture("b.png"), red) {
			t.Error("a changed file does not show its new picture")
		}
		runtime.KeepAlive(v)
	}()
	func() {
		p, n := picture("b.png"), 0
		scale := func() *image.RGBA { n++; return image.NewRGBA(image.Rect(0, 0, 6, 10)) }
		a, b := p.Scaled(image.Pt(6, 10), scale), p.Scaled(image.Pt(6, 10), scale)
		if a != b || n != 1 {
			t.Error("widgets of one size scale a picture twice")
		}
		if p.Scaled(image.Pt(3, 4), scale) == a || n != 2 {
			t.Error("another size shows the same picture")
		}
		runtime.KeepAlive(a)
	}()
	files["b.png"] = &fstest.MapFile{Data: []byte("no picture")}
	for range 2 {
		if _, err := loadPicture(files, "b.png"); err == nil {
			t.Error("a broken file has a picture")
		}
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		runtime.GC()
		pictures.Lock()
		n := len(pictures.loaded)
		pictures.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%d pictures stay that nothing shows", n)
		}
	}
}
