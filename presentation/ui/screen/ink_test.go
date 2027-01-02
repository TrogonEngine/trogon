package screen

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// An icon of one gray gets the color, and a picture does not.
func TestInked(t *testing.T) {
	icon := func(c ...color.NRGBA) image.Image {
		img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
		for i, c := range c {
			img.SetNRGBA(i, 1, c)
		}
		return img
	}
	ink := widget.RGBA8(10, 20, 30, 255)
	cream, red := color.NRGBA{255, 243, 217, 255}, color.NRGBA{220, 30, 30, 255}
	half := cream
	half.A = 128
	out := inked(icon(cream, half), ink)
	if c := color.NRGBAModel.Convert(out.At(0, 1)); c != (color.NRGBA{10, 20, 30, 255}) {
		t.Errorf("the icon is %v", c)
	}
	if c := color.NRGBAModel.Convert(out.At(1, 1)).(color.NRGBA); c.A != 128 {
		t.Errorf("its edge is %v", c)
	}
	full := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for i := range full.Pix {
		full.Pix[i] = 255
	}
	for name, img := range map[string]image.Image{
		"red": icon(red), "two": icon(cream, color.NRGBA{20, 20, 20, 255}), "nothing": icon(), "a full picture": full,
	} {
		if inked(img, ink) != img {
			t.Errorf("%s has another color", name)
		}
	}
}

// Building a screen again makes no new picture in another color either.
func TestInkedIsShared(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	img.SetNRGBA(1, 1, color.NRGBA{255, 255, 255, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{"a.png": {Data: b.Bytes()}}
	inked := func(c widget.Color) *loadedPicture {
		t.Helper()
		p, err := loadPicture(files, "a.png")
		if err != nil {
			t.Fatal(err)
		}
		return p.inked(c)
	}
	red, blue := widget.RGBA8(200, 0, 0, 255), widget.RGBA8(0, 0, 200, 255)
	p := inked(red)
	runtime.GC()
	if inked(red) != p {
		t.Error("a picture that is shown is made again")
	}
	if q := inked(blue); q == p || color.NRGBAModel.Convert(q.Image().At(1, 1)) != (color.NRGBA{0, 0, 200, 255}) {
		t.Error("another color shows the same picture")
	}
	runtime.KeepAlive(p)
}
