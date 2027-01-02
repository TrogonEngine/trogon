package textfx

import (
	"bytes"
	"image"
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// twoBoxes is a text of two letters, 30 x 40 pixels each, that stand at 10 and
// at 50. Their pixels have the coverage cover.
func twoBoxes(cover uint8) *Text {
	t := boxText(10, 20, 40, 60)
	s := boxText(10, 20, 40, 60).Letters[0]
	s.Mask.Rect = s.Mask.Rect.Add(image.Pt(40, 0))
	s.Baseline.X += 40
	t.Letters = append(t.Letters, s)
	for _, l := range t.Letters {
		for i, v := range l.Mask.Pix {
			if v != 0 {
				l.Mask.Pix[i] = cover
			}
		}
	}
	return t
}

// near reports whether two colors are the same but for a few steps.
func near(a, b [4]uint8, steps int) bool {
	for i := range a {
		if d := int(a[i]) - int(b[i]); d > steps || d < -steps {
			return false
		}
	}
	return true
}

// A letter that fades in is the whole letter with less alpha.
func TestInnerEffectsFade(t *testing.T) {
	text := boxText(20, 10, 80, 70)
	for _, e := range []Effect{
		Shadow{Inner: true, Y: 2, Blur: 4}, Shadow{Inner: true, X: 3, Spread: 2},
		Glow{Inner: true, Size: 6, Paint: solid(0xff0000)},
	} {
		full, at := paint(t, text, 0, Fill{Paint: solid(0x204060)}, e)
		half, _ := paint(t, text, 0, Fill{Paint: solid(0x204060)}, e, Reveal{Amount: 0.5})
		for _, p := range []image.Point{{50, 40}, {22, 40}, {50, 12}, {79, 69}} {
			want := pixelAt(full, at, p.X, p.Y)
			for i, v := range want {
				want[i] = uint8(float32(v)*0.5 + 0.5)
			}
			if got := pixelAt(half, at, p.X, p.Y); !near(got, want, 2) {
				t.Errorf("%+v at %v: %v, want %v", e, p, got, want)
			}
		}
	}
}

// A shadow keeps the colors of its letter wherever it falls.
func TestPerLetterShadow(t *testing.T) {
	p := colors(Linear, 0, 0xff0000, 0x0000ff)
	p.PerLetter = true
	text := twoBoxes(255)
	img, at := paint(t, text, 0, Shadow{Y: 50, Paint: p})
	moved, to := paint(t, text, 0, Shadow{X: 20, Y: 50, Paint: p})
	for _, x := range []int{12, 25, 38, 52, 65, 78} {
		want := pixelAt(img, at, x, 90)
		if got := pixelAt(moved, to, x+20, 90); want[3] != 255 || !near(got, want, 1) {
			t.Errorf("shadow of %d = %v, want %v", x, got, want)
		}
	}
}

// Letters so faint that they have no edge still are who they are.
func TestFaintLetters(t *testing.T) {
	text := twoBoxes(120)
	p := colors(Linear, 0, 0xff0000, 0x0000ff)
	p.PerLetter = true
	img, at := paint(t, text, 0, Fill{Paint: p})
	if a, b := pixelAt(img, at, 12, 40), pixelAt(img, at, 52, 40); a[0] < 90 || !near(a, b, 1) {
		t.Errorf("the letters begin with %v and %v", a, b)
	}
	img, at = paint(t, text, 0, Fill{}, Reveal{Amount: 0.5})
	if a, b := pixelAt(img, at, 25, 40), pixelAt(img, at, 65, 40); a[3] != 120 || b[3] != 0 {
		t.Errorf("alpha of the letters = %d and %d, want 120 and 0", a[3], b[3])
	}
}

// Where a bevel ends, the surface turns to the light on its way. That is no
// place for a bright spot.
func TestBevelHasNoLine(t *testing.T) {
	const back = 0x40
	for _, round := range []float32{0, 0.5, 1} {
		for step := range 10 {
			text := boxText(20, 10+float64(step)/10, 80, 70)
			img, at := paint(t, text, 0, Fill{Paint: solid(back * 0x010101)}, Bevel{Depth: 8, Round: round, Light: -90, Shine: 0.9})
			last := pixelAt(img, at, 50, 14)[0]
			for y := 15; y < 24; y++ {
				v := pixelAt(img, at, 50, y)[0]
				if round == 0 && v > last+2 {
					t.Errorf("round %g, edge at %d.%d: the light grows from %d to %d at %d", round, 10, step, last, v, y)
				}
				last = v
			}
			if last < back || last > back+1 {
				t.Errorf("the flat surface is %d, want %d", last, back)
			}
		}
	}
}

// A figure that grows must not jump, and is everywhere in the end.
func TestPatternGrows(t *testing.T) {
	for f := Stripes; f <= Noise; f++ {
		for _, size := range []float32{3, 12, 40} {
			for _, soft := range []float32{0, 2} {
				var last [100]float32
				for step := 1; step <= 1000; step++ {
					amount := smooth(float32(step) / 1000)
					at := figure(Pattern{Figure: f, Amount: amount}, 0, size, soft)
					for i := range last {
						v := at(float32(i%10)/5, float32(i/10)/5)
						if d := v - last[i]; d > 0.25 || d < -0.25 || step == 1000 && v < 0.9999 {
							t.Fatalf("figure %d of %g with soft %g goes from %g to %g at amount %g", f, size, soft, last[i], v, amount)
						}
						last[i] = v
					}
				}
			}
		}
	}
}

// Light adds to what the letters show, also if something else came between.
func TestLightAddsUp(t *testing.T) {
	text := boxText(20, 10, 80, 70)
	red, blue := Fill{Paint: solid(0xff0000)}, solid(0x0000ff)
	line := Outline{Width: 3, Paint: solid(0x00ff00)}
	for _, e := range []Effect{
		Shine{Width: 60, At: 0.4, Paint: blue}, Glow{Inner: true, Size: 20, Paint: blue},
		Bevel{Depth: 12, Highlight: widget.RGBA8(0, 0, 255, 255)},
	} {
		want, at := paint(t, text, 0, line, red, e)
		for i, effects := range [][]Effect{{red, line, e}, {red, Func{Color: func(p Pixel) widget.Color { return p.Below }}, e}} {
			got, to := paint(t, text, 0, effects...)
			for x := 21; x < 79; x++ {
				if a, b := pixelAt(want, at, x, 25), pixelAt(got, to, x, 25); !near(a, b, 2) {
					t.Fatalf("%T, list %d: pixel %d = %v, want %v", e, i, x, b, a)
				}
			}
		}
	}
}

// The front of a board looks at the eye, so it has no shade.
func TestFrontHasNoShade(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	for _, fill := range []Effect{clear0, Fill{}} {
		for _, angle := range []float32{90, 0} {
			img, at := paint(t, text, 0, Extrude{Depth: 8, Angle: angle, Spread: 6, Shade: 1, Paint: solid(0xff0000)}, fill)
			for _, p := range []image.Point{{45, 16}, {26, 40}, {45, 63}, {63, 40}, {28, 18}} {
				if got := pixelAt(img, at, p.X, p.Y); got != [4]uint8{255, 0, 0, 255} {
					t.Errorf("angle %g: the front at %v is %v", angle, p, got)
				}
			}
		}
		// The side below is in the dark, from its first pixel on.
		img, at := paint(t, text, 0, Extrude{Depth: 8, Angle: 90, Shade: 1, Paint: solid(0xff0000)}, fill)
		for y := 60; y < 68; y++ {
			if got := pixelAt(img, at, 45, y); got[0] > 2 || got[3] != 255 {
				t.Errorf("the side at %d is %v", y, got)
			}
		}
	}
}

// A shape that lets light through is not cut where the effects end.
func TestInnerShadowSpread(t *testing.T) {
	text := boxText(0, 0, 100, 60)
	for _, spread := range []float32{0, -10, -30} {
		img, at := paint(t, text, 0, Fill{Paint: solid(0xffffff)}, Shadow{Inner: true, X: 20, Spread: spread})
		dark := 0
		for x := range 100 {
			if pixelAt(img, at, x, 30)[0] < 128 {
				dark++
			}
		}
		if want := max(20+int(spread), 0); dark != want {
			t.Errorf("spread %g: the shadow is %d wide, want %d", spread, dark, want)
		}
	}
}

// What moves still does so in small steps after days.
func TestSmoothForever(t *testing.T) {
	const frame = 16 * time.Millisecond
	text := boxText(20, 10, 80, 70)
	change := func(at time.Duration) float64 {
		effects := []Effect{Fill{Paint: solid(0)}, Pattern{Figure: Noise, Size: 12, Speed: 1, Paint: solid(0xffffff)}}
		a, _ := paint(t, text, at, effects...)
		b, _ := paint(t, text, at+frame, effects...)
		var sum float64
		for i, v := range a.Pix {
			sum += math.Abs(float64(v) - float64(b.Pix[i]))
		}
		return sum / float64(len(a.Pix))
	}
	usual := change(time.Second)
	for _, at := range []time.Duration{4096*time.Second - frame/2, 8192*time.Second - frame/2, 1 << 31 * time.Second, 1 << 32 * time.Second} {
		if got := change(at); got < usual/2 || got > usual*2 {
			t.Errorf("a step after %v is %.2f, want about %.2f", at, got, usual)
		}
	}

	last := -1.0
	for i := range 20 {
		var now float64
		paint(t, text, 1000*24*time.Hour+time.Duration(i)*time.Millisecond, Fill{}, Func{Color: func(p Pixel) widget.Color {
			if p.X == 50.5 && p.Y == 40.5 {
				now = p.Time
			}
			return widget.Color{}
		}})
		if now <= last {
			t.Fatalf("the time goes from %f to %f", last, now)
		}
		last = now
	}
}

// Whatever a Renderer has kept, it paints the same as a new one.
func TestKeptIsFresh(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 9))
	texts := []*Text{textOf(t, "Sage", 24, 1.5), textOf(t, "Rx 8", 20, 2)}
	var r Renderer
	kept := 0
	v := [6]float32{6, 2, 3, 4, 1, 10}
	var order []int
	for i := range 400 {
		v[random.IntN(len(v))] = random.Float32() * 12
		two := colors(Linear, v[0]*30, 0xff0000, uint32(v[5]))
		effects := []Effect{
			Shadow{X: v[0], Y: v[1], Blur: v[2], Spread: v[3] - 5}, Shadow{Inner: true, X: v[1], Blur: v[4], Spread: v[3] - 5},
			Extrude{Depth: v[0], Angle: v[3] * 30, Spread: v[4], Paint: solid(0xff00ff), Shade: 1},
			Glow{Size: v[2] * 4, Paint: two}, Glow{Inner: true, Size: v[5]},
			Fill{Paint: two}, Bevel{Depth: v[4], Light: v[3] * 30},
			Pattern{Figure: Noise, Size: v[5], Amount: v[0] / 12, Angle: v[1]},
			Dissolve{Amount: 0.3, Size: v[5], Seed: uint32(v[4])},
			Outline{Width: v[2] * 3}, Move{Size: v[4]}, Reveal{Amount: v[3] / 12, Entrance: Entrance(i % 6), Overlap: 2},
		}
		if i%10 == 0 {
			order = random.Perm(len(effects))[:1+random.IntN(6)]
		}
		list := effects
		effects = nil
		for _, at := range order {
			effects = append(effects, list[at])
		}
		text, now := texts[i/20%2], time.Duration(i/4)*100*time.Millisecond
		before := r.field
		got, at := r.Draw(text, effects, now)
		if r.field == before {
			kept++
		}
		var fresh Renderer
		want, to := fresh.Draw(text, effects, now)
		if (got == nil) != (want == nil) || got != nil && (at != to || got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix)) {
			t.Fatalf("step %d: %+v differs", i, effects)
		}
	}
	if kept < 100 {
		t.Errorf("only %d of 400 fields were kept", kept)
	}
}

// An animation of the reach pays for a new field only now and then.
func TestFieldStays(t *testing.T) {
	text := textOf(t, "Sage", 30, 2)
	var r Renderer
	fields := 0
	var last *field
	for i := range 100 {
		v := float32(i) / 5
		r.Draw(text, []Effect{Shadow{X: -v, Y: v, Blur: 8}, Outline{Width: 2 + v}}, 0)
		if r.field != last {
			fields++
		}
		last = r.field
	}
	if fields > 6 {
		t.Errorf("%d fields for 100 frames", fields)
	}
}

// A mask may be used again for something else once a picture is done.
func TestMaskUsedAgain(t *testing.T) {
	a, b := boxText(30, 20, 60, 60), boxText(30, 20, 60, 60)
	var r, fresh Renderer
	move := Move{Size: 4}
	r.Draw(a, []Effect{move}, 0)
	clear(a.Letters[0].Mask.Pix)
	got, _ := r.Draw(b, []Effect{move}, 100*time.Millisecond)
	want, _ := fresh.Draw(b, []Effect{move}, 100*time.Millisecond)
	if got == nil || !bytes.Equal(got.Pix, want.Pix) {
		t.Error("the letters still have the old mask")
	}
}

// A board must not show around an outline that ends where its front does.
func TestOutlineHidesTheFront(t *testing.T) {
	text := shapeText(100, 80, circle(50.3, 35.6, 15.4))
	board := Extrude{Depth: 6, Angle: 90, Spread: 5, Paint: solid(0xff0000)}
	line := Outline{Width: 5, Paint: solid(0x0000ff)}
	alone, at := paint(t, text, 0, line)
	img, to := paint(t, text, 0, board, line)
	for y := 8; y < 33; y++ {
		for x := range 100 {
			if a, b := pixelAt(alone, at, x, y), pixelAt(img, to, x, y); int(b[0]) > int(a[0])+20 || int(b[3]) > int(a[3])+20 {
				t.Fatalf("pixel %d, %d = %v, and without the board %v", x, y, b, a)
			}
		}
	}
}
