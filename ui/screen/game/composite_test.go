package game

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math/rand/v2"
	"testing"
	"time"
)

// reference is what composite must equal, from the standard library.
func reference(dst draw.Image, r image.Rectangle, src image.Image, sp image.Point, alpha uint8, op draw.Op) {
	if alpha == 255 {
		draw.Draw(dst, r, src, sp, op)
		return
	}
	draw.DrawMask(dst, r, src, sp, image.NewUniform(color.Alpha{A: alpha}), image.Point{}, op)
}

// All values of a channel above and below, with all alphas of the pixel above.
// Each has some opacities, and each opacity some alphas: all pairs, with a step
// of 1, take minutes.
func TestCompositeAllValues(t *testing.T) {
	step := 51 // of 255, so 0 and 255 are among them
	if testing.Short() {
		step = 255
	}
	size := image.Rect(0, 0, 256, 256)
	for a := range 256 {
		t.Run(fmt.Sprint(a), func(t *testing.T) {
			t.Parallel()
			// Rows of one valid color, and rows of all colors, also invalid ones.
			rows, columns := image.NewRGBA(size), image.NewRGBA(size)
			below := [2]*image.RGBA{image.NewRGBA(size), image.NewRGBA(size)}
			for y := range 256 {
				for x := range 256 {
					rows.SetRGBA(x, y, color.RGBA{uint8(min(y, a)), uint8(y * a / 255), uint8(min(255-y, a)), uint8(a)})
					columns.SetRGBA(x, y, color.RGBA{uint8(x), uint8(x * a / 255), uint8(255 - x), uint8(a)})
					below[0].SetRGBA(x, y, color.RGBA{uint8(x), uint8(x), uint8(255 - x), uint8(x ^ y)})
					below[1].SetRGBA(x, y, color.RGBA{uint8(y), uint8(y), uint8(255 - y), uint8(x ^ y)})
				}
			}
			got, want := image.NewRGBA(size), image.NewRGBA(size)
			for alpha := range 256 {
				if (alpha+a)%step != 0 && alpha != 0 && alpha != 255 {
					continue
				}
				for i, src := range []*image.RGBA{rows, columns} {
					for _, op := range []draw.Op{draw.Over, draw.Src} {
						copy(got.Pix, below[i].Pix)
						copy(want.Pix, below[i].Pix)
						composite(got, size, src, image.Point{}, uint8(alpha), op)
						reference(want, size, src, image.Point{}, uint8(alpha), op)
						if !bytes.Equal(got.Pix, want.Pix) {
							t.Fatalf("opacity %d, op %v differs", alpha, op)
						}
					}
				}
			}
		})
	}
}

// Parts of pictures at odd places, with empty and opaque runs between.
func TestCompositeParts(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	at := func(n int) int { return rng.IntN(n) - n/3 }
	picture := func(valid bool) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 1+rng.IntN(40), 1+rng.IntN(12)).Add(image.Pt(at(20), at(20))))
		for i := 0; i < len(img.Pix); {
			kind, c := rng.IntN(5), color.RGBA{uint8(rng.Uint32()), uint8(rng.Uint32()), uint8(rng.Uint32()), uint8(rng.Uint32())}
			for range 1 + rng.IntN(9) {
				switch kind {
				case 0:
					c = color.RGBA{}
				case 1:
					c = color.RGBA{uint8(rng.Uint32()), uint8(rng.Uint32()), uint8(rng.Uint32()), 255}
				case 2:
					c.R++
				}
				if valid {
					c.R, c.G, c.B = min(c.R, c.A), min(c.G, c.A), min(c.B, c.A)
				}
				if i < len(img.Pix) {
					img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
					i += 4
				}
			}
		}
		if rng.IntN(2) == 0 {
			b := img.Rect
			img = img.SubImage(image.Rect(b.Min.X+rng.IntN(4), b.Min.Y+rng.IntN(3), b.Max.X-rng.IntN(4), b.Max.Y-rng.IntN(3))).(*image.RGBA)
		}
		return img
	}
	n := 200_000
	if testing.Short() {
		n = 20_000
	}
	for i := range n {
		dst, src := picture(false), picture(i%2 == 0)
		want := &image.RGBA{Pix: bytes.Clone(dst.Pix), Stride: dst.Stride, Rect: dst.Rect}
		r := image.Rect(at(40), at(30), at(60), at(40))
		sp := r.Min
		if rng.IntN(2) == 0 {
			sp = image.Pt(at(30), at(30))
		}
		alpha, op := uint8(rng.Uint32()), draw.Op(rng.IntN(2))
		if rng.IntN(4) == 0 {
			alpha = 255
		}
		composite(dst, r, src, sp, alpha, op)
		reference(want, r, src, sp, alpha, op)
		if !bytes.Equal(dst.Pix, want.Pix) {
			t.Fatalf("case %d: %v of %v at %v in %v, opacity %d, op %v differs", i, sp, src.Rect, r, dst.Rect, alpha, op)
		}
	}
}

// The picture of a UI is that of image/draw while screens appear, and where
// only a part changes.
func TestImageComposites(t *testing.T) {
	w := start(t)
	w.Resize(641, 359)
	w.o.Fade = 100 * time.Millisecond
	if err := errors.Join(w.Show("hud"), w.Open("pause"), w.Open("bag")); err != nil {
		t.Fatal(err)
	}
	if err := w.SetHUD(HUD{Opacity: .6}); err != nil {
		t.Fatal(err)
	}
	items := w.items.Get()
	for i := range 12 {
		if i > 7 { // all have appeared
			w.items.Set(items[:5+i%2])
		}
		got, _ := w.Image()
		if i > 8 && (w.Damage().Empty() || w.Damage() == got.Rect) {
			t.Errorf("step %d changes %v", i, w.Damage())
		}
		want, op := image.NewRGBA(got.Rect), draw.Src
		for l := range w.drawn() {
			alpha := min(1, float32(l.shown)/float32(w.o.Fade))
			if l.hud {
				alpha *= .6
			}
			picture, _ := l.window.Draw()
			reference(want, want.Rect, picture, image.Point{}, uint8(255*alpha), op)
			op = draw.Over
		}
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("step %d differs", i)
		}
		w.Step(15 * time.Millisecond)
	}
}

func TestCompositeAllocates(t *testing.T) {
	dst, src := image.NewRGBA(image.Rect(0, 0, 64, 64)), image.NewRGBA(image.Rect(0, 0, 64, 64))
	for _, op := range []draw.Op{draw.Over, draw.Src} {
		if n := testing.AllocsPerRun(10, func() { composite(dst, dst.Rect, src, image.Point{}, 99, op) }); n != 0 {
			t.Errorf("op %v allocates %v times", op, n)
		}
	}
}

// Layers at 1080p: like a screen with panels, and noise, the worst case.
func BenchmarkComposite(b *testing.B) {
	r := image.Rect(0, 0, 1920, 1080)
	panels, noise, dim := image.NewRGBA(r), image.NewRGBA(r), image.NewRGBA(r)
	draw.Draw(dim, r, image.NewUniform(color.RGBA{A: 110}), image.Point{}, draw.Src)
	draw.Draw(panels, image.Rect(100, 100, 900, 900), image.NewUniform(color.RGBA{20, 24, 30, 220}), image.Point{}, draw.Src)
	draw.Draw(panels, image.Rect(200, 200, 800, 500), image.NewUniform(color.RGBA{90, 80, 70, 255}), image.Point{}, draw.Src)
	rng := rand.New(rand.NewPCG(3, 4))
	for i := 0; i < len(noise.Pix); i += 4 {
		a := rng.IntN(256)
		noise.Pix[i], noise.Pix[i+1], noise.Pix[i+2], noise.Pix[i+3] = uint8(rng.IntN(a+1)), uint8(rng.IntN(a+1)), uint8(rng.IntN(a+1)), uint8(a)
	}
	dst := image.NewRGBA(r)
	for _, src := range []struct {
		name string
		*image.RGBA
	}{{"panels", panels}, {"dim", dim}, {"noise", noise}} {
		for _, op := range []draw.Op{draw.Src, draw.Over} {
			for _, alpha := range []uint8{128, 255} {
				name := fmt.Sprintf("%s/%s/%d", src.name, []string{"over", "src"}[op], alpha)
				b.Run(name+"/new", func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						composite(dst, r, src.RGBA, r.Min, alpha, op)
					}
				})
				b.Run(name+"/draw", func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						reference(dst, r, src.RGBA, r.Min, alpha, op)
					}
				})
			}
		}
	}
}

// A HUD, a menu and a page on it at 1080p, where the page appears.
func BenchmarkImageFade(b *testing.B) {
	w := start(b)
	w.Resize(1920, 1080)
	w.o.Fade = time.Hour
	for _, err := range []error{w.Show("hud"), w.Open("pause"), w.Open("bag")} {
		if err != nil {
			b.Fatal(err)
		}
	}
	for l := range w.layers() {
		l.shown = w.o.Fade / 2
	}
	for range 5 {
		w.Image()
	}
	b.ReportAllocs()
	for b.Loop() {
		w.Step(time.Millisecond)
		w.Image()
	}
}
