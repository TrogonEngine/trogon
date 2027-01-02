package textfx

import (
	"bytes"
	"image"
	"math"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// wide is larger than any picture of the texts below.
var wide = image.Rect(-60, -60, 260, 160)

func drawn(t *testing.T, text *Text, now time.Duration, effects ...Effect) *image.RGBA {
	t.Helper()
	var r Renderer
	img, at := r.Draw(text, effects, now)
	if img == nil {
		return image.NewRGBA(image.Rect(0, 0, wide.Dx(), wide.Dy()))
	}
	return inside(img, at, wide)
}

// difference is how much two pictures differ, as a part of the ink of a.
func difference(a, b *image.RGBA) float64 {
	var sum, all float64
	for i := range a.Pix {
		sum += math.Abs(float64(a.Pix[i]) - float64(b.Pix[i]))
		all += float64(a.Pix[i])
	}
	return sum / max(all, 1)
}

func ink(img *image.RGBA) (sum float64) {
	for i := 3; i < len(img.Pix); i += 4 {
		sum += float64(img.Pix[i]) / 255
	}
	return sum
}

// What grows from 0 to 1 shows nothing at the start, and all at the end.
func TestProgress(t *testing.T) {
	text := textOf(t, "Song\nbird", 40, 1)
	dim, bright := Fill{Paint: solid(0x404040)}, solid(0xffd040)
	glow := Glow{Size: 8, Paint: solid(0xff0000)}
	for _, smooth := range []Antialias{Normal, High, Off} {
		for name, tt := range map[string]struct {
			at         func(amount float32) []Effect
			start, end []Effect
		}{
			"trace": {func(a float32) []Effect { return []Effect{glow, dim, Trace{Amount: a}} }, nil, []Effect{glow, dim}},
			"wipe":  {func(a float32) []Effect { return []Effect{dim, Wipe{Amount: a, Soft: 5, Paint: bright}} }, []Effect{dim}, []Effect{dim, Fill{Paint: bright}}},
			"wipe by line": {func(a float32) []Effect {
				return []Effect{dim, Wipe{Amount: a, Angle: 180, ByLine: true, Paint: bright}}
			},
				[]Effect{dim}, []Effect{dim, Fill{Paint: bright}}},
			"liquid": {func(a float32) []Effect { return []Effect{dim, Liquid{Level: a, Foam: 2, Wave: 5, Paint: bright}} }, []Effect{dim}, []Effect{dim, Fill{Paint: bright}}},
			"veil":   {func(a float32) []Effect { return []Effect{glow, dim, Veil{Amount: 1 - a}} }, nil, []Effect{glow, dim}},
		} {
			text := textAs(t, "Song\nbird", 40, 1, smooth)
			draw := func(e []Effect) *image.RGBA { return drawn(t, text, 700*time.Millisecond, e...) }
			if start := draw(tt.at(0)); tt.start != nil && !bytes.Equal(start.Pix, draw(tt.start).Pix) {
				t.Errorf("%s, %d: starts with something else", name, smooth)
			} else if name == "trace" && ink(start) > 0 {
				t.Errorf("trace, %d: starts with %g pixels", smooth, ink(start))
			}
			end := draw(tt.end)
			if d := difference(end, draw(tt.at(1))); d > 0.001 {
				t.Errorf("%s, %d: ends with something else, %g", name, smooth, d)
			}
			last := difference(end, draw(tt.at(0)))
			for _, a := range []float32{0.25, 0.5, 0.75, 0.97} {
				d := difference(end, draw(tt.at(a)))
				if d > last*1.1 || d == 0 && a < 0.8 {
					t.Errorf("%s, %d: at %g it is %g from the end, after %g", name, smooth, a, d, last)
				}
				last = d
			}
		}
	}
	// The first line is done before the next one begins.
	half := drawn(t, text, 0, dim, Wipe{Amount: 0.45, ByLine: true, Paint: bright})
	for _, tt := range []struct {
		r    image.Rectangle
		want bool
	}{{text.Letters[0].Mask.Rect, true}, {text.Letters[4].Mask.Rect, false}} {
		yellow := false
		for y := tt.r.Min.Y; y < tt.r.Max.Y; y++ {
			for x := tt.r.Min.X; x < tt.r.Max.X; x++ {
				if c := half.RGBAAt(x-wide.Min.X, y-wide.Min.Y); c.R > 200 {
					yellow = true
				}
			}
		}
		if yellow != tt.want {
			t.Errorf("by line: yellow in %v is %t", tt.r, yellow)
		}
	}
}

// Time runs without jumps, and any moment can be drawn twice.
func TestAliveIsSmooth(t *testing.T) {
	text := textOf(t, "Bi", 48, 1)
	for name, e := range map[string]Effect{
		"sparkles": Particles{Grain: Sparkles, Amount: 1}, "sparks": Particles{Grain: Sparks, Amount: 1}, "snow": Particles{Grain: Snow, Amount: 1},
		"confetti": Particles{Grain: Confetti, Amount: 1}, "bubbles": Particles{Grain: Bubbles, Amount: 1}, "dust": Particles{Grain: Dust, Amount: 1},
		"petals": Particles{Grain: Petals, Amount: 1}, "inner": Particles{Grain: Bubbles, Amount: 1, Inner: true},
		"veil": Veil{Amount: 0.6}, "flame": Flame{}, "liquid": Liquid{Level: 0.5}, "echo": Echo{X: 5, Speed: 1},
		"float": Move{Motion: Float, Size: 5}, "jitter": Move{Motion: Jitter, Size: 2}, "grow": Move{Motion: Grow, Size: 30}, "nod": Move{Motion: Nod, Size: 40},
	} {
		effects := []Effect{Fill{Paint: solid(0x808080)}, e}
		changed := false
		for i := range 15 {
			now := time.Duration(i) * 131 * time.Millisecond
			a, b := drawn(t, text, now, effects...), drawn(t, text, now+2*time.Millisecond, effects...)
			if d := difference(a, b); d > 0.06 {
				t.Errorf("%s jumps at %v: %g", name, now, d)
				break
			} else if d > 0 {
				changed = true
			}
		}
		if !changed {
			t.Errorf("%s stands still", name)
		}
	}
}

func TestParticles(t *testing.T) {
	text := textOf(t, "Bird", 60, 1)
	fill := Fill{Paint: solid(0x204060)}
	plain := drawn(t, text, 0, fill)
	for g := Sparkles; g <= Petals; g++ {
		draw := func(p Particles) *image.RGBA { p.Grain = g; return drawn(t, text, time.Second, fill, p) }
		few, many := difference(plain, draw(Particles{Amount: 0.1})), difference(plain, draw(Particles{Amount: 1}))
		if few >= many || many == 0 {
			t.Errorf("grain %d: %g with a few, %g with many", g, few, many)
		}
		if bytes.Equal(draw(Particles{}).Pix, draw(Particles{Seed: 1}).Pix) {
			t.Errorf("grain %d: the seed does not matter", g)
		}
		in := draw(Particles{Amount: 1, Size: 5, Inner: true})
		for i := 3; i < len(in.Pix); i += 4 {
			if in.Pix[i] != plain.Pix[i] {
				t.Errorf("grain %d with Inner paints outside of the letters", g)
				break
			}
		}
		green := drawn(t, text, time.Second, Fill{Paint: Solid(widget.ColorTransparent)}, Particles{Grain: g, Paint: solid(0x00ff00)})
		for i := 0; i < len(green.Pix); i += 4 {
			// Stars and sparks have a white middle.
			if green.Pix[i+1] < green.Pix[i] {
				t.Fatalf("grain %d is not green: %v", g, green.Pix[i:i+4])
			}
		}
	}
	// Snow lies on a box, and not under it.
	box := boxText(40, 40, 100, 80)
	snow := drawn(t, box, 0, Fill{Paint: solid(0)}, Particles{Grain: Snow, Amount: 0.01, Size: 6})
	white := func(y int) (n int) {
		for x := 45; x < 95; x++ {
			if snow.RGBAAt(x-wide.Min.X, y-wide.Min.Y).R > 200 {
				n++
			}
		}
		return n
	}
	if white(39) < 45 || white(80) > 5 || white(60) > 5 {
		t.Errorf("snow on %d, %d and %d of 50 pixels from top to bottom", white(39), white(60), white(80))
	}
}

func TestFlame(t *testing.T) {
	box := boxText(40, 40, 100, 80)
	blue := solid(0x0000ff)
	for _, effects := range [][]Effect{{Flame{Height: 20}, Fill{Paint: blue}}, {Fill{Paint: blue}, Flame{Height: 20}}} {
		img := drawn(t, box, time.Second, effects...)
		at := func(x, y int) [4]uint8 {
			c := img.RGBAAt(x-wide.Min.X, y-wide.Min.Y)
			return [4]uint8{c.R, c.G, c.B, c.A}
		}
		above, below := 0, 0
		for x := 45; x < 95; x++ {
			for y := 41; y < 79; y++ {
				if at(x, y) != [4]uint8{0, 0, 255, 255} {
					t.Fatalf("fire on the letters: %v", at(x, y))
				}
			}
			if at(x, 36)[0] > 100 {
				above++
			}
			if at(x, 84)[3] > 0 {
				below++
			}
		}
		if above < 30 || below > 0 {
			t.Errorf("fire over %d of 50 pixels above and %d below", above, below)
		}
	}
	white := drawn(t, box, time.Second, Flame{Height: 20, Heat: 1, Paint: solid(0xff0000)})
	found := false
	for i := 0; i < len(white.Pix); i += 4 {
		found = found || white.Pix[i+1] > 150
	}
	if !found {
		t.Error("hot fire is not white")
	}
}

func TestLightning(t *testing.T) {
	text := textOf(t, "Bird", 60, 1)
	seen := map[float64]bool{}
	for i := range 30 {
		img := drawn(t, text, time.Duration(i)*50*time.Millisecond, Fill{Paint: Solid(widget.ColorTransparent)}, Lightning{Amount: 1})
		seen[ink(img)] = true
	}
	if len(seen) < 25 {
		t.Errorf("only %d of 30 pictures differ", len(seen))
	}
}

func TestEcho(t *testing.T) {
	box := boxText(40, 40, 60, 60)
	fill := Fill{Paint: solid(0xffffff)}
	draw := func(now time.Duration, e Echo) func(x, y int) [4]uint8 {
		img := drawn(t, box, now, fill, e)
		return func(x, y int) [4]uint8 {
			c := img.RGBAAt(x-wide.Min.X, y-wide.Min.Y)
			return [4]uint8{c.R, c.G, c.B, c.A}
		}
	}
	near := func(got uint8, want float64) bool { return math.Abs(float64(got)-want) < 3 }
	at := draw(0, Echo{Count: 3, X: 20, Fade: 0.5})
	if a, b, c, d := at(50, 50)[3], at(70, 50)[3], at(90, 50)[3], at(110, 50)[3]; a != 255 || !near(b, 128) || !near(c, 64) || !near(d, 32) {
		t.Errorf("copies have alpha %d, %d, %d, %d", a, b, c, d)
	}
	if a := at(130, 50)[3]; a != 0 {
		t.Errorf("a fourth copy has alpha %d", a)
	}
	// Half way to the next one they stand between.
	at = draw(500*time.Millisecond, Echo{Count: 2, X: 40, Speed: 1, Fade: -1})
	if a, b, c := at(70, 50)[3], at(110, 50)[3], at(150, 50)[3]; !near(a, 128) || !near(b, 255) || !near(c, 128) {
		t.Errorf("moving copies have alpha %d, %d, %d", a, b, c)
	}
	at = draw(0, Echo{Count: 1, Grow: 100, Fade: -1, Paint: solid(0xff0000)})
	if c := at(33, 33); c != [4]uint8{255, 0, 0, 255} {
		t.Errorf("a copy of twice the size is %v", c)
	}
	if c := at(27, 33); c[3] != 0 {
		t.Errorf("a copy is too large: %v", c)
	}
}

func TestPixelate(t *testing.T) {
	for _, smooth := range []Antialias{Normal, High, Off} {
		text := textAs(t, "Bird", 60, 1, smooth)
		for _, hard := range []bool{false, true} {
			img, at := paint(t, text, 0, Fill{Paint: solid(0xffffff)}, Outline{Width: 3, Paint: solid(0xff0000)}, Pixelate{Size: 5, Hard: hard})
			for y := range img.Rect.Dy() {
				for x := range img.Rect.Dx() {
					first := func(v int) int { return int(math.Floor(float64(v)/5)) * 5 }
					a, b := img.RGBAAt(x, y), img.RGBAAt(max(first(x+at.X)-at.X, 0), max(first(y+at.Y)-at.Y, 0))
					// Rounding adds a little noise.
					if math.Abs(float64(a.G)-float64(b.G)) > 1 || math.Abs(float64(a.A)-float64(b.A)) > 1 {
						t.Fatalf("%d: %v and %v are in one square", smooth, a, b)
					}
					if (hard || smooth == Off) && a.A != 0 && a.A != 255 {
						t.Fatalf("%d: alpha %d in a hard square", smooth, a.A)
					}
				}
			}
		}
	}
}

// Memory does not grow with time.
func TestMemoryStays(t *testing.T) {
	text := textOf(t, "Bi", 30, 1)
	var r Renderer
	effects := []Effect{Flame{}, Fill{}, Particles{}, Echo{X: 3}, Pixelate{Size: 2}, Echo{Y: 3}, Veil{Amount: 0.5}, Trace{Amount: 0.5}, Lightning{}}
	total := func() (n int) {
		for _, b := range r.spare {
			n += cap(b)
		}
		for _, b := range r.spareI {
			n += cap(b)
		}
		for _, b := range r.spareP {
			n += 4 * cap(b)
		}
		for _, b := range r.spareS {
			n += 12 * cap(b)
		}
		return n + len(r.layers)<<30
	}
	var most int
	for i := range 60 {
		r.Draw(text, effects, time.Duration(i)*16*time.Millisecond)
		if i < 30 {
			most = max(most, total())
		} else if now := total(); now > most+5000 {
			t.Fatalf("picture %d keeps %d numbers after %d", i, now, most)
		}
	}
}
