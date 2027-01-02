package textfx

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

var clear0 = Fill{Paint: Solid(widget.ColorTransparent)}

// boxText is a text of one rectangle with the corners x0, y0 and x1, y1.
func boxText(x0, y0, x1, y1 float64) *Text {
	w, h := (x1-x0)/2, (y1-y0)/2
	return shapeText(100, 80, rectangle(x0+w, y0+h, w, h, 0))
}

func paint(t testing.TB, text *Text, at time.Duration, effects ...Effect) (*image.RGBA, image.Point) {
	t.Helper()
	var r Renderer
	img, p := r.Draw(text, effects, at)
	if img == nil {
		t.Fatal("no picture")
	}
	return img, p
}

// pixelAt returns a pixel by its place in the text.
func pixelAt(img *image.RGBA, at image.Point, x, y int) [4]uint8 {
	c := img.RGBAAt(x-at.X, y-at.Y)
	return [4]uint8{c.R, c.G, c.B, c.A}
}

func TestFillIsTheMask(t *testing.T) {
	text := textOf(t, "Sage 8", 30, 2)
	text.Color = widget.RGBA8(255, 120, 17, 255)
	img, at := paint(t, text, 0, Fill{})
	for _, l := range text.Letters {
		for y := l.Mask.Rect.Min.Y; y < l.Mask.Rect.Max.Y; y++ {
			for x := l.Mask.Rect.Min.X; x < l.Mask.Rect.Max.X; x++ {
				want := l.Mask.AlphaAt(x, y).A
				if got := pixelAt(img, at, x, y); got[3] != want || want == 255 && got != [4]uint8{255, 120, 17, 255} {
					t.Fatalf("pixel %d, %d = %v, want alpha %d", x, y, got, want)
				}
			}
		}
	}
}

func TestOutlineWidth(t *testing.T) {
	text := boxText(30.3, 20, 60.7, 60)
	for _, o := range []Outline{
		{Width: 1}, {Width: 4}, {Width: 2.5, Offset: 3}, {Width: 0.5, Offset: 2}, {Width: 3, Offset: -3},
		{Width: 2, Offset: -5}, {Width: 4, Offset: -2}, {Width: 4, Offset: 2, Soft: 1.5},
	} {
		o.Paint = solid(0xffffff)
		for _, effects := range [][]Effect{{clear0, o}, {o, clear0}} {
			img, at := paint(t, text, 0, effects...)
			var sum, left float64
			for x := at.X; x < at.X+img.Rect.Dx(); x++ {
				a := float64(pixelAt(img, at, x, 40)[3]) / 255
				sum += a
				if x < 45 {
					left += a * (float64(x) + 0.5)
				}
			}
			if math.Abs(sum/2-float64(o.Width)) > 0.06 {
				t.Errorf("%+v is %.2f wide", o, sum/2)
			}
			want := 30.3 - float64(o.Offset+o.Width/2)
			if got := left / (sum / 2); math.Abs(got-want) > 0.1 {
				t.Errorf("%+v is at %.2f, want %.2f", o, got, want)
			}
		}
	}
}

// A picture of one color must not show where two effects meet.
func TestNoSeams(t *testing.T) {
	white := solid(0xffffff)
	tests := [][]Effect{
		{Outline{Width: 4, Paint: white}, Fill{Paint: white}},
		{Fill{Paint: white}, Outline{Width: 4, Paint: white}},
		{Outline{Width: 2, Offset: 2, Paint: white}, Outline{Width: 2, Paint: white}},
		{Outline{Width: 2, Paint: white}, Outline{Width: 2, Offset: 2, Paint: white}},
		{Fill{Paint: white}, Outline{Width: 6, Offset: -2, Paint: white}},
		{Extrude{Depth: 5, Angle: 30, Paint: white}, Outline{Width: 4, Paint: white}},
		{Fill{Paint: white}, Extrude{Depth: 5, Angle: 30, Paint: white}, Outline{Width: 4, Paint: white}},
	}
	shape := circle(50.2, 40.7, 20.4)
	for i, effects := range tests {
		img, at := paint(t, shapeText(100, 80, shape), 0, effects...)
		for y := range 80 {
			for x := range 100 {
				if shape(float64(x)+0.5, float64(y)+0.5) < -3 {
					continue
				}
				if got := pixelAt(img, at, x, y); got[3] < 244 {
					t.Fatalf("test %d: alpha at %d, %d = %d", i, x, y, got[3])
				}
			}
		}
	}
}

func TestOrder(t *testing.T) {
	name := func(e Effect) string {
		switch e := e.(type) {
		case Fill:
			return "fill"
		case Outline:
			return "outline"
		case Shadow:
			if e.Inner {
				return "inner"
			}
			return "shadow"
		case Bevel:
			return "bevel"
		case Glitch:
			return "glitch"
		}
		return "?"
	}
	out, in := Outline{Width: 1}, Outline{Width: 1, Offset: -1}
	for _, tt := range []struct {
		effects []Effect
		want    string
	}{
		{nil, "fill "},
		{[]Effect{Shadow{}, out}, "shadow outline fill "},
		{[]Effect{Shadow{}, in, out}, "shadow fill outline outline "},
		{[]Effect{Move{}, out, Shadow{Inner: true}}, "outline fill inner "},
		{[]Effect{Bevel{}, Fill{}, out}, "bevel fill outline "},
		{[]Effect{Shadow{}, Glitch{}, out}, "shadow fill glitch outline "},
	} {
		got := ""
		for _, e := range withFill(tt.effects) {
			got += name(e) + " "
		}
		if got != tt.want {
			t.Errorf("order is %q, want %q", got, tt.want)
		}
	}

	// The last one is at the top, but nothing that goes behind a text covers
	// its letters.
	red, blue := solid(0xff0000), solid(0x0000ff)
	text := boxText(30, 20, 60, 60)
	for _, tt := range []struct {
		effects         []Effect
		inside, outside [4]uint8 // in the middle, and 2 pixels away from the edge
	}{
		{[]Effect{Outline{Width: 4, Paint: red}, Fill{Paint: blue}}, [4]uint8{0, 0, 255, 255}, [4]uint8{255, 0, 0, 255}},
		{[]Effect{Fill{Paint: blue}, Shadow{Spread: 4, Paint: red}}, [4]uint8{0, 0, 255, 255}, [4]uint8{255, 0, 0, 255}},
		{[]Effect{Fill{Paint: blue}, Extrude{Depth: 4, Angle: 180, Paint: red}}, [4]uint8{0, 0, 255, 255}, [4]uint8{255, 0, 0, 255}},
		{[]Effect{Outline{Width: 4, Paint: red}, Outline{Width: 4, Paint: blue}, Fill{Paint: red}}, [4]uint8{255, 0, 0, 255}, [4]uint8{0, 0, 255, 255}},
		{[]Effect{Fill{Paint: red}, Fill{Paint: blue}}, [4]uint8{0, 0, 255, 255}, [4]uint8{}},
	} {
		img, at := paint(t, text, 0, tt.effects...)
		if got := pixelAt(img, at, 45, 40); got != tt.inside {
			t.Errorf("%T inside = %v, want %v", tt.effects, got, tt.inside)
		}
		if got := pixelAt(img, at, 27, 40); got != tt.outside {
			t.Errorf("%T outside = %v, want %v", tt.effects, got, tt.outside)
		}
	}
}

func TestShadow(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	img, at := paint(t, text, 0, clear0, Shadow{X: 12, Y: 3, Blur: 8, Paint: solid(0x000000)})
	// Around the letters only: look at the right side, at the middle row.
	for x := 62; x < 90; x++ {
		want := 0.5 - 0.5*math.Erf((float64(x)+0.5-72)/(4*math.Sqrt2))
		if got := float64(pixelAt(img, at, x, 43)[3]) / 255; math.Abs(got-want) > 0.02 {
			t.Errorf("shadow at %d = %.3f, want %.3f", x, got, want)
		}
	}
	// A shadow in the letters is dark at the side that it comes from.
	img, at = paint(t, text, 0, Shadow{X: 4, Blur: 4, Inner: true, Paint: solid(0x000000)})
	if l, r := pixelAt(img, at, 31, 40), pixelAt(img, at, 58, 40); l[0] > 60 || r[0] < 220 || l[3] != 255 {
		t.Errorf("inner shadow left = %v, right = %v", l, r)
	}
}

func TestGlow(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	img, at := paint(t, text, 0, Glow{Size: 20, Paint: solid(0xff2020)}, Fill{Paint: solid(0x000000)})
	last := 255
	for x := 60; x < 80; x++ {
		a := int(pixelAt(img, at, x, 40)[3])
		if a > last+1 {
			t.Errorf("light grows at %d: %d after %d", x, a, last)
		}
		last = a
	}
	if near, far := pixelAt(img, at, 60, 40)[3], pixelAt(img, at, 68, 40)[3]; near < 200 || far < 20 || far > 130 {
		t.Errorf("light is %d near and %d far from the letters", near, far)
	}
	if last > 3 {
		t.Errorf("light ends with %d", last)
	}
	white := func(e Glow) uint8 {
		img, at := paint(t, text, 0, e)
		return pixelAt(img, at, 60, 40)[1]
	}
	weak, strong := white(Glow{Size: 20, Paint: solid(0xff2020)}), white(Glow{Size: 20, Strength: 5, Paint: solid(0xff2020)})
	hot := white(Glow{Size: 20, Heat: 1, Paint: solid(0xff2020)})
	if strong < weak+60 || hot < weak+60 {
		t.Errorf("green of red light: weak %d, strong %d, hot %d", weak, strong, hot)
	}
	// The strength changes as time goes by, without leaving the range.
	for now := 0.0; now < 10; now += 0.01 {
		if s := (Glow{Strength: 2, Speed: 3, Flicker: 1, Pulse: 1}).strengthAt(now); s < 0 || s > 2 {
			t.Fatalf("strength at %g = %g", now, s)
		}
	}
	if s := (Glow{Strength: 2, Speed: 1, Pulse: 1}).strengthAt(0.5); s > 1e-6 {
		t.Errorf("strength in the middle of a pulse = %g", s)
	}
}

func TestBevel(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	gray := Fill{Paint: solid(0x808080)}
	for _, round := range []float32{0, 1} {
		img, at := paint(t, text, 0, gray, Bevel{Depth: 5, Round: round, Light: 180})
		left, middle, right := pixelAt(img, at, 32, 40)[0], pixelAt(img, at, 45, 40)[0], pixelAt(img, at, 57, 40)[0]
		if left < 160 || middle != 128 || right > 90 {
			t.Errorf("light from the left: %d %d %d", left, middle, right)
		}
		img, at = paint(t, text, 0, gray, Bevel{Depth: 5, Round: round, Light: 180, Sunken: true, Shine: 1})
		if left, right = pixelAt(img, at, 32, 40)[0], pixelAt(img, at, 57, 40)[0]; left > 90 || right < 160 {
			t.Errorf("sunken: %d %d", left, right)
		}
	}
}

func TestExtrudeIsSolid(t *testing.T) {
	const w, h, depth = 30.4, 20.2, 17.0
	text := boxText(30.3, 30, 30.3+w, 30+h)
	for a := 0.0; a < 360; a += 23 {
		img, _ := paint(t, text, 0, Extrude{Depth: depth, Angle: float32(a), Paint: solid(0xffffff)}, Fill{})
		var sum float64
		for i := 3; i < len(img.Pix); i += 4 {
			sum += float64(img.Pix[i]) / 255
		}
		sin, cos := math.Sincos(a * math.Pi / 180)
		want := w*h + depth*(math.Abs(sin)*w+math.Abs(cos)*h)
		// The sides that a corner leaves are a fifth of a pixel too narrow.
		if math.Abs(sum-want) > 0.013*want {
			t.Errorf("at %g degrees the sides have %.1f pixels, want %.1f", a, sum, want)
		}
		for y := range img.Rect.Dy() {
			// A convex shape has no holes: each row has one run.
			runs, last := 0, uint8(0)
			for x := range img.Rect.Dx() {
				c := img.RGBAAt(x, y).A
				if c > 200 && last <= 200 {
					runs++
				}
				last = c
			}
			if runs > 1 {
				t.Fatalf("at %g degrees row %d has %d parts", a, y, runs)
			}
		}
	}
}

func share(img *image.RGBA, channel int) float64 {
	var sum, all float64
	for i := 0; i < len(img.Pix); i += 4 {
		sum += float64(img.Pix[i+channel]) / 255
		all += float64(img.Pix[i+3]) / 255
	}
	return sum / all
}

func TestPatternAmount(t *testing.T) {
	text := &Text{Color: widget.ColorWhite, Scale: 1, Size: geometry.Sz(300, 300), Letters: []Letter{{Mask: image.NewAlpha(image.Rect(0, 0, 300, 300))}}}
	for i := range text.Letters[0].Mask.Pix {
		text.Letters[0].Mask.Pix[i] = 255
	}
	for f := Stripes; f <= Noise; f++ {
		for _, amount := range []float32{1e-6, 0.03, 0.2, 0.5, 0.7, 0.9, 1} {
			for _, soft := range []float32{0, 1, 4} {
				img, _ := paint(t, text, 0, Fill{Paint: solid(0)}, Pattern{Figure: f, Amount: amount, Size: 10, Angle: 20, Soft: soft, Paint: solid(0xff0000)})
				most := 0.005
				if f == Noise {
					most = 0.07
				}
				if got := share(img, 0); math.Abs(got-float64(amount)) > most || amount == 1 && got != 1 {
					t.Errorf("figure %d with amount %g and soft %g paints %.2f", f, amount, soft, got)
				}
			}
		}
	}
	whole, _ := paint(t, text, 0, Fill{})
	for _, amount := range []float32{0.2, 0.5, 0.8} {
		img, _ := paint(t, text, 0, Fill{}, Dissolve{Amount: amount, Size: 8})
		var left, all int
		for i := 3; i < len(img.Pix); i += 4 {
			left += int(img.Pix[i])
			all += int(whole.Pix[i])
		}
		if got := 1 - float64(left)/float64(all); math.Abs(got-float64(amount)) > 0.08 {
			t.Errorf("dissolve by %g takes %.2f", amount, got)
		}
	}
}

func TestGradient(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	at := func(p Paint, x, y int, now time.Duration) [4]uint8 {
		img, o := paint(t, text, now, Fill{Paint: p})
		return pixelAt(img, o, x, y)
	}
	two := []widget.Color{widget.Hex(0xff0000), widget.Hex(0x0000ff)}
	red := func(c [4]uint8) bool { return c[0] > 225 && c[2] < 60 }
	blue := func(c [4]uint8) bool { return c[2] > 225 && c[0] < 60 }
	for _, tt := range []struct {
		name       string
		p          Paint
		redX, redY int
		x, y       int // blue
		now        time.Duration
	}{
		{"across", Paint{Colors: two}, 30, 40, 59, 40, 0},
		{"down", Paint{Colors: two, Angle: 90}, 45, 20, 45, 59, 0},
		{"back", Paint{Colors: two, Angle: 180}, 59, 40, 30, 40, 0},
		{"stops", Paint{Colors: two, Stops: []float32{0.4, 0.6}}, 40, 40, 50, 40, 0},
		{"stops out of order", Paint{Colors: two, Stops: []float32{0.5, 0.1}}, 43, 40, 47, 40, 0},
		{"too many stops", Paint{Colors: two, Stops: []float32{0.4, 0.5, 0.6}}, 30, 40, 59, 40, 0},
		{"radial", Paint{Colors: two, Kind: Radial}, 45, 40, 30, 20, 0},
		{"sweep", Paint{Colors: two, Kind: Sweep, Angle: 90}, 44, 59, 46, 59, 0},
		{"contour", Paint{Colors: two, Kind: Contour}, 30, 40, 45, 40, 0},
		{"moving", Paint{Colors: two, Speed: 1}, 45, 40, 30, 40, 500 * time.Millisecond},
		{"moving stops", Paint{Colors: two, Speed: 1, Stops: []float32{0, 1}}, 45, 40, 30, 40, 500 * time.Millisecond},
	} {
		if c := at(tt.p, tt.redX, tt.redY, tt.now); !red(c) {
			t.Errorf("%s: %v is not red", tt.name, c)
		}
		if c := at(tt.p, tt.x, tt.y, tt.now); !blue(c) {
			t.Errorf("%s: %v is not blue", tt.name, c)
		}
	}
	// Colors that fade out do not get dark on the way.
	c := at(Paint{Colors: []widget.Color{widget.Hex(0xffff00), widget.RGBA(1, 1, 0, 0)}}, 45, 40, 0)
	if c[3] < 110 || c[3] > 140 || c[3]-c[0] > 3 || c[2] > 3 {
		t.Errorf("half of a yellow that fades = %v", c)
	}
}

func TestPerLetter(t *testing.T) {
	text := boxText(10, 20, 40, 60)
	second := boxText(10, 20, 40, 60).Letters[0]
	second.Mask.Rect = second.Mask.Rect.Add(image.Pt(50, 0))
	second.Baseline.X += 50
	text.Letters = append(text.Letters, second)
	text.Size.Width = 150
	for _, kind := range []Kind{Linear, Radial, Sweep, Contour} {
		p := colors(kind, 30, 0xff0000, 0x00ff00, 0x0000ff)
		p.PerLetter = true
		img, at := paint(t, text, 0, Fill{Paint: p})
		for y := 22; y < 58; y += 5 {
			for x := 12; x < 38; x += 5 {
				a, b := pixelAt(img, at, x, y), pixelAt(img, at, x+50, y)
				for i := range a {
					if abs(float32(a[i])-float32(b[i])) > 2 {
						t.Fatalf("kind %d at %d, %d: %v and %v", kind, x, y, a, b)
					}
				}
			}
		}
	}
}

func TestReflection(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	img, at := paint(t, text, 0, Fill{Paint: colors(Linear, 90, 0xff0000, 0x0000ff)}, Reflection{Gap: 4, Opacity: 1, Height: 0.5})
	if c := pixelAt(img, at, 45, 62); c[3] != 0 {
		t.Errorf("gap = %v", c)
	}
	last := uint8(255)
	for d := range 20 {
		a, b := pixelAt(img, at, 45, 59-d), pixelAt(img, at, 45, 64+d)
		want := 1 - (float64(d)+0.5)/20
		if got := float64(b[3]) / 255; math.Abs(got-want) > 0.01 || b[3] > last {
			t.Errorf("alpha at depth %d = %.2f, want %.2f", d, got, want)
		}
		if math.Abs(float64(b[2])-float64(a[2])*want) > 3 {
			t.Errorf("color at depth %d = %v, above %v", d, b, a)
		}
		last = b[3]
	}
}

func TestShine(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	s := Shine{Width: 10, At: 0.5} // white by default
	bright := func(s Shine, now time.Duration) int {
		img, at := paint(t, text, now, Fill{Paint: solid(0x404040)}, s)
		best, where := uint8(0x41), -1
		for x := 30; x < 60; x++ {
			if c := pixelAt(img, at, x, 40)[0]; c > best {
				best, where = c, x
			}
		}
		return where
	}
	if x := bright(s, 0); x < 44 || x > 46 {
		t.Errorf("band at %d, want 45", x)
	}
	s.Every = 3 * time.Second
	if a, b := bright(s, 300*time.Millisecond), bright(s, 3700*time.Millisecond); a < 30 || b <= a {
		t.Errorf("band goes from %d to %d", a, b)
	}
	if x := bright(s, 2*time.Second); x >= 0 {
		t.Errorf("band at %d between two passes", x)
	}
}

func TestFunc(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	text.Scale, text.Size = 2, geometry.Sz(50, 40)
	var mu sync.Mutex
	seen := map[image.Point]Pixel{}
	img, at := paint(t, text, 1500*time.Millisecond, Fill{Paint: solid(0x00ff00)}, Func{Reach: 5, Color: func(p Pixel) widget.Color {
		mu.Lock()
		seen[image.Pt(int(p.X*2), int(p.Y*2))] = p
		mu.Unlock()
		if p.Distance < 0 {
			return widget.Hex(0xff0000)
		}
		return widget.Color{R: float32(math.NaN())}
	}})
	p := seen[image.Pt(32, 40)]
	if math.Abs(float64(p.Distance)-1.25) > 0.02 || p.EdgeX < 0.99 || abs(p.EdgeY) > 0.01 || p.Time != 1.5 ||
		abs(p.U-0.325) > 0.01 || abs(p.V-0.50625) > 0.01 || p.Below != widget.Hex(0x00ff00) {
		t.Errorf("pixel = %+v", p)
	}
	if c := pixelAt(img, at, 22, 40); c != [4]uint8{255, 0, 0, 255} {
		t.Errorf("painted %v", c)
	}
	if c := pixelAt(img, at, 45, 40); c != [4]uint8{0, 255, 0, 255} {
		t.Errorf("a color without numbers painted %v", c)
	}
	if _, ok := seen[image.Pt(17, 40)]; ok {
		t.Error("called outside of its reach")
	}
}

func TestGlitch(t *testing.T) {
	text := boxText(30, 10, 60, 70)
	still, _ := paint(t, text, 0, Glitch{Size: 10, Seed: 3})
	later, _ := paint(t, text, 10*time.Second, Glitch{Size: 10, Seed: 3})
	if !bytes.Equal(still.Pix, later.Pix) {
		t.Error("changes without a speed")
	}
	moving, _ := paint(t, text, 10*time.Second, Glitch{Size: 10, Seed: 3, Speed: 5})
	other, _ := paint(t, text, 0, Glitch{Size: 10, Seed: 4})
	if bytes.Equal(still.Pix, moving.Pix) || bytes.Equal(still.Pix, other.Pix) {
		t.Error("does not change with the time or the seed")
	}
}

func TestAnimated(t *testing.T) {
	two := colors(Linear, 0, 0xff0000, 0x00ff00)
	moving := two
	moving.Speed = 1
	one := solid(0xff0000)
	one.Speed = 1
	for _, tt := range []struct {
		e    Effect
		want bool
	}{
		{Fill{Paint: two}, false}, {Fill{Paint: moving}, true}, {Fill{Paint: one}, false},
		{Outline{Width: 1, Paint: moving}, true}, {Shadow{Paint: moving}, true}, {Extrude{Depth: 1, Paint: moving}, true},
		{Outline{Paint: moving}, false},
		{Glow{Size: 3}, false}, {Glow{Size: 3, Pulse: 1}, true}, {Glow{Size: 3, Flicker: 1}, true}, {Glow{Size: 3, Speed: 1}, false},
		{Glow{Size: 3, Pulse: 1, Speed: -1}, false}, {Glow{Size: 3, Flicker: 1, Speed: -1}, false},
		{Pattern{}, false}, {Pattern{Speed: -1}, true}, {Shine{}, false}, {Shine{Every: 1}, true},
		{Move{Size: 2}, true}, {Move{}, false}, {Reveal{Amount: 0.5}, false}, {Dissolve{Amount: 0.5}, false},
		{Dissolve{Amount: 0.5, Paint: moving}, true},
		{Rough{}, false}, {Rough{Speed: 2}, true}, {Rough{Size: -1, Speed: 2}, false},
		{Trace{Amount: 0.5}, false}, {Trace{Amount: 0.5, Paint: moving}, true}, {Wipe{Amount: 0.5}, false}, {Wipe{Amount: 0.5, Paint: moving}, true},
		{Liquid{Level: 0.5}, true}, {Liquid{Level: 1}, false}, {Liquid{Level: 0.5, Wave: -1}, false}, {Liquid{Level: 0.5, Speed: -1}, false},
		{Liquid{Level: 1, Paint: moving}, true}, {Particles{}, true}, {Particles{Speed: -1}, false}, {Veil{}, false}, {Veil{Amount: 1}, true},
		{Veil{Amount: 1, Speed: -1}, false}, {Flame{}, true}, {Flame{Speed: -1}, false}, {Lightning{}, true}, {Lightning{Speed: -1}, false},
		{Echo{}, false}, {Echo{X: 1}, false}, {Echo{X: 1, Speed: -1}, true}, {Echo{Count: -1, X: 1, Speed: 1}, false}, {Pixelate{}, false},
		{Glitch{Size: 2}, false}, {Glitch{Size: 2, Speed: 1}, true}, {Reflection{}, false}, {Bevel{Depth: 2}, false},
		{Func{Color: func(Pixel) widget.Color { return widget.Color{} }}, false},
		{Func{Animated: true, Color: func(Pixel) widget.Color { return widget.Color{} }}, true},
		{(*Fill)(nil), false}, {&Move{Size: 2}, true}, {nil, false},
	} {
		if got := Animated([]Effect{tt.e}); got != tt.want {
			t.Errorf("Animated(%T%+v) = %t", tt.e, tt.e, got)
		}
	}
}

// middle returns where the ink of a picture is.
func middle(img *image.RGBA, at image.Point) (x, y, area float64) {
	for j := range img.Rect.Dy() {
		for i := range img.Rect.Dx() {
			a := float64(img.RGBAAt(i, j).A) / 255
			area += a
			x += a * (float64(at.X+i) + 0.5)
			y += a * (float64(at.Y+j) + 0.5)
		}
	}
	return x / area, y / area, area
}

func TestMove(t *testing.T) {
	text := boxText(40, 30, 60, 50)
	text.Letters[0].Baseline = geometry.Pt(50, 50)
	quarter := 250 * time.Millisecond
	for _, tt := range []struct {
		m          Move
		now        time.Duration
		x, y, area float64
	}{
		{Move{Motion: Wave, Size: 7}, quarter, 50, 33, 400},
		{Move{Motion: Wave, Size: 7, Speed: 2}, 3 * quarter / 2, 50, 47, 400},
		{Move{Motion: Bounce, Size: 12}, 2 * quarter, 50, 28, 400},
		{Move{Motion: Swing, Size: 90}, quarter, 60, 50, 400},
		{Move{Motion: Breathe, Size: 50}, quarter, 50, 35, 900},
		{Move{Motion: Breathe, Size: 50}, 3 * quarter, 50, 45, 100},
	} {
		img, at := paint(t, text, tt.now, tt.m)
		x, y, area := middle(img, at)
		if math.Hypot(x-tt.x, y-tt.y) > 0.1 || math.Abs(area-tt.area) > 4 {
			t.Errorf("%+v at %v: %.2f, %.2f with %.1f pixels, want %g, %g with %g", tt.m, tt.now, x, y, area, tt.x, tt.y, tt.area)
		}
	}
	// A shake stays close and never jumps.
	var r Renderer
	lastX, lastY := 50.0, 40.0
	for i := range 100 {
		img, at := r.Draw(text, []Effect{Move{Motion: Shake, Size: 5, Speed: 3}}, time.Duration(i)*10*time.Millisecond)
		x, y, _ := middle(img, at)
		if math.Abs(x-50) > 5.1 || math.Abs(y-40) > 5.1 || i > 0 && math.Hypot(x-lastX, y-lastY) > 1 {
			t.Fatalf("shake %d from %.1f, %.1f to %.1f, %.1f", i, lastX, lastY, x, y)
		}
		lastX, lastY = x, y
	}
}

func TestReveal(t *testing.T) {
	text := textOf(t, "abcd", 40, 1)
	whole, wholeAt := paint(t, text, 0, Fill{})
	_, _, all := middle(whole, wholeAt)
	for e := Fade; e <= Swirl; e++ {
		var r Renderer
		if img, _ := r.Draw(text, []Effect{Reveal{Entrance: e, Overlap: 2}}, 0); img != nil {
			t.Errorf("entrance %d shows something at the start", e)
		}
		img, at := r.Draw(text, []Effect{Reveal{Entrance: e, Amount: 1, Overlap: 2}}, 0)
		off := wholeAt.Sub(at)
		for y := range whole.Rect.Dy() {
			for x := range whole.Rect.Dx() {
				if a, b := whole.RGBAAt(x, y), img.RGBAAt(x+off.X, y+off.Y); a != b {
					t.Fatalf("entrance %d ends with %v instead of %v", e, b, a)
				}
			}
		}
		last := 0.0
		for amount := float32(0.1); amount < 1; amount += 0.1 {
			img, at := r.Draw(text, []Effect{Reveal{Entrance: e, Amount: amount, Overlap: 2}}, 0)
			if img == nil {
				continue
			}
			_, _, area := middle(img, at)
			if area < last*0.93 || area > all*1.1 {
				t.Errorf("entrance %d at %g shows %.0f after %.0f of %.0f", e, amount, area, last, all)
			}
			last = area
		}
	}
	// With two of four letters typed, the rest is not there.
	img, at := paint(t, text, 0, Reveal{Entrance: Type, Amount: 0.5})
	if end := text.Letters[2].Mask.Rect.Min.X; at.X+img.Rect.Dx() <= end {
		t.Skip("the picture ends before the third letter")
	}
	for y := range img.Rect.Dy() {
		for x := text.Letters[2].Mask.Rect.Min.X + 1 - at.X; x < img.Rect.Dx(); x++ {
			if img.RGBAAt(x, y).A != 0 {
				t.Fatal("the third letter shows")
			}
		}
	}
}

// checkPicture fails if a picture is out of reach, or has a color that is more
// than its alpha.
func checkPicture(t testing.TB, text *Text, effects []Effect, img *image.RGBA, at image.Point) {
	t.Helper()
	r := Reach(effects, text.Size)
	if !(r.Left >= 0 && r.Top >= 0 && r.Right >= 0 && r.Bottom >= 0) || max(r.Left, r.Top, r.Right, r.Bottom) > maxReach {
		t.Fatalf("reach = %+v", r)
	}
	if img == nil {
		return
	}
	s := float64(text.Scale)
	if !(s > 0) || math.IsInf(s, 1) {
		s = 1
	}
	if s = min(s, maxScale); math.IsInf(float64(text.Scale), 1) {
		s = maxScale
	}
	size := cleanSize(text.Size)
	ok := at.X >= int(math.Floor(float64(-r.Left)*s))-1 && at.Y >= int(math.Floor(float64(-r.Top)*s))-1 &&
		at.X+img.Rect.Dx() <= int(math.Ceil(float64(size.Width+r.Right)*s))+1 &&
		at.Y+img.Rect.Dy() <= int(math.Ceil(float64(size.Height+r.Bottom)*s))+1
	if !ok || img.Rect.Dx() > maxSide || img.Rect.Dy() > maxSide || img.Rect.Min != (image.Point{}) {
		t.Fatalf("picture of %v at %v is out of reach %+v of %v", img.Rect, at, r, text.Size)
	}
	for i := 0; i < len(img.Pix); i += 4 {
		if a := img.Pix[i+3]; img.Pix[i] > a || img.Pix[i+1] > a || img.Pix[i+2] > a {
			t.Fatalf("color %v is more than its alpha", img.Pix[i:i+4])
		}
	}
}

// Nothing may be cut at the edge of a picture.
func TestReachIsEnough(t *testing.T) {
	for _, scale := range []float32{1, 2} {
		for _, l := range append(singles(), stacks()...) {
			text := textOf(t, l.text, l.size/3, scale)
			var r Renderer
			ink := newLetters(text, 1).ink
			for i := range 4 {
				img, at := r.Draw(text, l.effects, time.Duration(i)*271*time.Millisecond)
				checkPicture(t, text, l.effects, img, at)
				if img == nil {
					continue
				}
				for y := range img.Rect.Dy() {
					for x := range img.Rect.Dx() {
						edge := x == 0 || y == 0 || x == img.Rect.Dx()-1 || y == img.Rect.Dy()-1
						if a := img.RGBAAt(x, y).A; edge && a > 6 && !image.Pt(x, y).Add(at).In(ink) && (l.name != "reflection" || y+at.Y < ink.Max.Y) {
							t.Fatalf("%s at scale %g, %d: alpha %d at the edge of the picture, %d, %d of %v", l.name, scale, i, a, x, y, img.Rect)
						}
					}
				}
			}
		}
	}
}

func TestReach(t *testing.T) {
	size := geometry.Sz(200, 40)
	if r := Reach(nil, size); r != (geometry.Insets{}) {
		t.Errorf("reach without effects = %+v", r)
	}
	plain := Reach([]Effect{Fill{}}, size)
	if plain != geometry.UniformInsets(5) {
		t.Errorf("reach of a fill = %+v", plain)
	}
	got := Reach([]Effect{Shadow{X: 10, Y: -4, Blur: 4, Spread: 1}, Move{Size: 3}, Glitch{Size: 2}}, size)
	// A blur spreads by 3 deviations of 2, and a pixel is for smooth edges.
	if want := geometry.InsetsLTRB(5+1+2, 5+4+12, 5+1+2+18, 5+4+4); got != want {
		t.Errorf("reach = %+v, want %+v", got, want)
	}
	nan := float32(math.NaN())
	if r := Reach([]Effect{Glow{Size: 1e30}, Extrude{Depth: 1e30}, Move{Size: 1e30}}, geometry.Sz(nan, 1e30)); r.Left > maxReach || r.Top != maxReach {
		t.Errorf("reach of a huge text = %+v", r)
	}
}

func TestSamePicture(t *testing.T) {
	for _, l := range stacks() {
		for _, smooth := range []Antialias{Normal, High, Off} {
			name := fmt.Sprint(l.name, " ", smooth)
			text := textAs(t, l.text, l.size/3, 2, smooth)
			var used, fresh Renderer
			used.Draw(textOf(t, "other", 40, 1), []Effect{Glow{Size: 9}, Bevel{Depth: 3}}, 0)
			first, _ := used.Draw(text, l.effects, l.at)
			kept := bytes.Clone(first.Pix)
			for i := range 3 {
				used.Draw(text, l.effects, l.at+time.Duration(i)*time.Second)
			}
			again, at := used.Draw(text, l.effects, l.at)
			other, otherAt := fresh.Draw(textAs(t, l.text, l.size/3, 2, smooth), l.effects, l.at)
			if !bytes.Equal(kept, first.Pix) {
				t.Errorf("%s: a picture has changed", name)
			}
			if !bytes.Equal(again.Pix, first.Pix) || !bytes.Equal(other.Pix, first.Pix) || at != otherAt {
				t.Errorf("%s: the same input paints something else", name)
			}
		}
	}
}

// A mask that changes in place is a new text.
func TestChangedMask(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	var r Renderer
	a, _ := r.Draw(text, []Effect{Outline{Width: 2}}, 0)
	clear(text.Letters[0].Mask.Pix[:40*text.Letters[0].Mask.Stride])
	b, _ := r.Draw(text, []Effect{Outline{Width: 2}}, 0)
	if a.Rect == b.Rect {
		t.Error("the picture is still the old one")
	}
}

// oddText and oddEffects make input that no caller should give.
func oddText(r *rand.Rand) *Text {
	f := odd(r)
	text := &Text{Size: geometry.Sz(f(60), f(40)), Scale: f(1), Color: widget.RGBA(f(1), f(1), f(1), f(1)), Antialias: Antialias(r.IntN(4))}
	if r.IntN(12) > 0 {
		text.Scale, text.Size = 0.5+2*r.Float32(), geometry.Sz(60, 40)
	}
	for range r.IntN(5) {
		l := Letter{Baseline: geometry.Pt(f(30), f(20)), Line: r.IntN(7) - 3}
		switch r.IntN(8) {
		case 0:
		case 1:
			l.Mask = &image.Alpha{Rect: image.Rect(5, 5, 1<<30, 1<<30), Stride: r.IntN(40) - 10, Pix: make([]uint8, 99)}
		case 2:
			l.Mask = &image.Alpha{Rect: image.Rectangle{Min: image.Pt(math.MinInt, 3), Max: image.Pt(math.MaxInt, 9)}, Stride: 9, Pix: make([]uint8, 99)}
		default:
			x, y := r.IntN(60)-5, r.IntN(40)-5
			l.Mask = image.NewAlpha(image.Rect(x, y, x+r.IntN(30), y+r.IntN(30)))
		}
		if l.Mask != nil {
			for i := range l.Mask.Pix {
				if r.IntN(3) > 0 {
					l.Mask.Pix[i] = uint8(min(r.IntN(400), 255))
				}
			}
		}
		text.Letters = append(text.Letters, l)
	}
	return text
}

// odd returns a source of numbers around a size, and some that are no size.
func odd(r *rand.Rand) func(size float32) float32 {
	bad := []float32{
		0, -1, -0.5, 1e-9, 1e9, -1e9, math.MaxFloat32, -math.MaxFloat32, math.SmallestNonzeroFloat32,
		float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.NaN()),
	}
	return func(size float32) float32 {
		if r.IntN(6) == 0 {
			return bad[r.IntN(len(bad))]
		}
		return (r.Float32()*1.4 - 0.2) * size
	}
}

func oddEffects(r *rand.Rand) []Effect {
	f := odd(r)
	yes := func() bool { return r.IntN(2) == 0 }
	paint := func() Paint {
		p := Paint{Kind: Kind(r.IntN(5)), Angle: f(360), PerLetter: yes()}
		for range r.IntN(5) {
			p.Colors = append(p.Colors, widget.RGBA(f(1), f(1), f(1), f(1)))
		}
		for range r.IntN(5) {
			p.Stops = append(p.Stops, f(1))
		}
		if yes() {
			p.Speed = f(2)
		}
		return p
	}
	all := []func() Effect{
		func() Effect { return nil },
		func() Effect { return Fill{paint()} },
		func() Effect { return Outline{Width: f(5), Offset: f(5) - 2, Soft: f(3), Paint: paint()} },
		func() Effect { return Shadow{f(9), f(9), f(9), f(4) - 2, yes(), paint()} },
		func() Effect { return Glow{f(20), f(3), f(1), yes(), f(1), f(1), f(3), paint()} },
		func() Effect {
			b := Bevel{Depth: f(8), Round: f(1), Light: f(360), Elevation: f(90), Shine: f(1), Sunken: yes(), Soft: f(4)}
			b.Highlight, b.Shade = widget.RGBA(f(1), 1, 0, 1), widget.RGBA(0, 0, f(1), f(1))
			if yes() {
				b.Mirror = paint()
			}
			return b
		},
		func() Effect { return Extrude{f(12), f(360), f(4), paint(), f(1)} },
		func() Effect { return Pattern{Figure(r.IntN(5)), f(12), f(1), f(360), f(3), f(2), paint()} },
		func() Effect {
			return Shine{Width: f(30), Angle: f(90), Every: time.Duration(r.Int64N(4)-1) * time.Second, At: f(1), Paint: paint()}
		},
		func() Effect {
			return Move{Motion(r.IntN(17)), f(12), f(3), f(1), time.Duration(f(2) * float32(time.Second))}
		},
		func() Effect { return Reveal{Entrance(r.IntN(11)), f(1), f(4)} },
		func() Effect { return Dissolve{f(1), f(12), f(3), paint(), r.Uint32()} },
		func() Effect { return Glitch{f(12), f(9), r.Uint32()} },
		func() Effect { return Rough{f(6), f(12), f(5), r.Uint32()} },
		func() Effect { return Trace{f(1), f(4), paint()} },
		func() Effect { return Wipe{f(1), f(360), f(9), yes(), paint()} },
		func() Effect { return Liquid{f(1), f(6), f(2), f(5), paint()} },
		func() Effect { return Particles{Grain(r.IntN(8)), f(1), f(9), f(30), f(2), yes(), r.Uint32(), paint()} },
		func() Effect { return Veil{f(1), f(3), f(2), r.Uint32(), paint()} },
		func() Effect { return Flame{f(30), f(1), f(2), r.Uint32(), paint()} },
		func() Effect { return Lightning{f(20), f(3), f(1), f(2), r.Uint32(), paint()} },
		func() Effect { return Echo{r.IntN(24) - 3, f(9), f(9), f(12), f(1), f(2), paint()} },
		func() Effect { return Pixelate{f(9), yes()} },
		func() Effect { return Reflection{f(1), f(6), f(1)} },
		func() Effect {
			c := widget.RGBA(f(1), f(1), f(1), f(1))
			return Func{Reach: f(9), Animated: yes(), Color: func(p Pixel) widget.Color { return widget.Color{R: p.Distance, G: c.G, B: c.B, A: c.A} }}
		},
	}
	count := r.IntN(8)
	out := make([]Effect, 0, count)
	for range count {
		out = append(out, all[r.IntN(len(all))]())
	}
	return out
}

func drawOdd(t testing.TB, seed uint64) {
	t.Helper()
	random := rand.New(rand.NewPCG(seed, 1))
	var r, fresh Renderer
	text := oddText(random)
	for range 2 {
		effects := oddEffects(random)
		now := time.Duration(random.Int64N(1e11) - 1e9)
		img, at := r.Draw(text, effects, now)
		checkPicture(t, text, effects, img, at)
		again, _ := fresh.Draw(text, effects, now)
		if (img == nil) != (again == nil) || img != nil && !bytes.Equal(img.Pix, again.Pix) {
			t.Fatalf("seed %d: two pictures of %+v", seed, effects)
		}
		Animated(effects)
	}
}

func TestOddInput(t *testing.T) {
	var r Renderer
	for _, text := range []*Text{nil, {}, {Letters: make([]Letter, 3), Scale: 1, Size: geometry.Sz(9, 9)}} {
		if img, _ := r.Draw(text, []Effect{Fill{}, Glow{Size: 3}}, 0); img != nil {
			t.Error("a picture of nothing")
		}
	}
	n := uint64(16)
	if testing.Short() {
		n = 8
	}
	for seed := range n {
		drawOdd(t, seed)
	}
}

func TestLimit(t *testing.T) {
	ink := image.Rect(100, 100, 200, 150)
	for _, tt := range []struct{ r, want image.Rectangle }{
		{image.Rect(0, 0, 300, 200), image.Rect(0, 0, 300, 200)},
		{image.Rect(-100000, 0, 100000, 200), image.Rect(150-maxSide/2, 0, 150+maxSide/2, 200)},
		{image.Rect(0, 0, 100000, 200), image.Rect(0, 0, maxSide, 200)},
		{image.Rect(-9000, -9000, 200, 150), image.Rect(200-maxSide, 150-maxArea/maxSide, 200, 150)},
	} {
		if got := limit(tt.r, ink, 1); got != tt.want {
			t.Errorf("limit(%v) = %v, want %v", tt.r, got, tt.want)
		}
	}
}

func FuzzDraw(f *testing.F) {
	f.Add(uint64(1))
	f.Fuzz(func(t *testing.T, seed uint64) { drawOdd(t, seed) })
}

// Every goroutine may have its own renderer.
func TestParallel(t *testing.T) {
	text := textOf(t, "Race", 40, 1)
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			var r Renderer
			l := stacks()[i]
			for j := range 4 {
				r.Draw(text, append(l.effects, Move{Size: 4}), time.Duration(j)*50*time.Millisecond)
			}
		})
	}
	wg.Wait()
}

// Where 0 is a default, less than 0 is none, so a value can go down to it.
func TestLessThanZeroIsNone(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	fill := Fill{Paint: solid(0x808080)}
	want, _ := paint(t, text, 0, fill)
	for _, e := range []Effect{
		Glow{Size: 9, Strength: -1}, Pattern{Amount: -1, Paint: solid(0xff0000)}, Reflection{Height: -1}, Reflection{Opacity: -1},
		Pattern{Size: -1, Paint: solid(0xff0000)}, Shine{Width: -1, At: 0.5}, Dissolve{Size: -1, Amount: 0.5},
	} {
		if got, _ := paint(t, text, 0, fill, e); !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("%+v paints something", e)
		}
	}
	if e := cleanEffect(Bevel{Depth: 1, Elevation: -1}).(Bevel); e.Elevation != 0 {
		t.Errorf("elevation %g", e.Elevation)
	}
}

func TestShadowIsBlack(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	text.Color = widget.ColorWhite
	img, at := paint(t, text, 0, Shadow{X: 10})
	if c := pixelAt(img, at, 65, 40); c != [4]uint8{0, 0, 0, 255} {
		t.Errorf("shadow is %v", c)
	}
}

// The sides start at an outline that is as wide as the spread.
func TestExtrudeSpread(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	red := [4]uint8{255, 0, 0, 255}
	img, at := paint(t, text, 0, Extrude{Depth: 8, Angle: 90, Spread: 5, Paint: solid(0xff0000)}, Outline{Width: 5, Paint: solid(0x0000ff)}, Fill{Paint: solid(0xffffff)})
	for _, c := range []struct {
		y    int
		want [4]uint8
	}{{55, [4]uint8{255, 255, 255, 255}}, {62, [4]uint8{0, 0, 255, 255}}, {67, red}, {71, red}, {75, [4]uint8{}}} {
		if got := pixelAt(img, at, 45, c.y); got != c.want {
			t.Errorf("at %d: %v, want %v", c.y, got, c.want)
		}
	}
	if got := pixelAt(img, at, 27, 69); got != red {
		t.Errorf("side of the board: %v", got)
	}
}
