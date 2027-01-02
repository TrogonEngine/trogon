package textfx

import (
	"bytes"
	"image"
	"math"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// average returns a picture at half the size, with colors times alpha, as they
// are in an image.RGBA.
func average(img *image.RGBA, at image.Point) (*image.RGBA, image.Point) {
	from := image.Pt(floor(float32(at.X)/2), floor(float32(at.Y)/2))
	r := img.Rect.Add(at)
	out := image.NewRGBA(image.Rect(0, 0, (r.Max.X+1)/2-from.X, (r.Max.Y+1)/2-from.Y))
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			var sum [4]int
			for i := range 4 {
				c := pixelAt(img, at, (from.X+x)*2+i%2, (from.Y+y)*2+i/2)
				for k, v := range c {
					sum[k] += int(v)
				}
			}
			for k, v := range sum {
				out.Pix[out.PixOffset(x, y)+k] = uint8((v + 2) / 4)
			}
		}
	}
	return out, from
}

// roughness is how much two pictures differ: the root of the mean square.
func roughness(a *image.RGBA, atA image.Point, b *image.RGBA, atB image.Point) float64 {
	sum, n := 0.0, 0
	r := a.Rect.Add(atA).Union(b.Rect.Add(atB))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			p, q := pixelAt(a, atA, x, y), pixelAt(b, atB, x, y)
			for k := range p {
				d := float64(p[k]) - float64(q[k])
				sum += d * d
				n++
			}
		}
	}
	return math.Sqrt(sum / float64(n))
}

// With High a picture is that of a display with twice the pixels, averaged.
func TestHighIsTheAverage(t *testing.T) {
	for _, l := range stacks() {
		for _, size := range []float32{20, 33} {
			high, at := new(Renderer).Draw(textAs(t, l.text, size, 1, High), l.effects, l.at)
			large, largeAt := new(Renderer).Draw(textOf(t, l.text, size, 2), l.effects, l.at)
			want, wantAt := average(large, largeAt)
			if d := roughness(high, at, want, wantAt); d > 1 {
				t.Errorf("%s at %g: off by %.2f", l.name, size, d)
			}
		}
	}
}

// The picture may begin at an odd pixel of the masks.
func TestHighPlace(t *testing.T) {
	for shift := range 4 {
		for _, e := range [][]Effect{{Fill{}}, {Fill{}, Move{Size: 0.1}}, {Reveal{Amount: 1}}} {
			text := shapeText(100, 80, rectangle(40+float64(shift), 31+float64(shift), 20, 10, 0))
			text.Size.Width, text.Size.Height, text.Antialias = 50, 40, High
			img, at := paint(t, text, 0, e...)
			area := 0.0
			for y := range 40 {
				for x := range 50 {
					c := pixelAt(img, at, x, y)
					area += float64(c[3]) / 255
					left, top := max(20+shift-2*x, 0), max(21+shift-2*y, 0)
					right, bottom := max(2*x+2-60-shift, 0), max(2*y+2-41-shift, 0)
					part := max(2-left-right, 0) * max(2-top-bottom, 0)
					if got := int(c[3]); len(e) == 1 && max(got-part*255/4, part*255/4-got) > 1 {
						t.Fatalf("shift %d: alpha %d at %d, %d, want %d / 4", shift, got, x, y, part)
					}
				}
			}
			if math.Abs(area-40*20/4) > 1 {
				t.Errorf("shift %d: the box covers %.1f pixels", shift, area)
			}
		}
	}
}

// High has the limits of the picture, and not half of them.
func TestHighLimit(t *testing.T) {
	side := func(smooth Antialias) int {
		mask := image.NewAlpha(image.Rect(0, 0, 11000, 10))
		for i := range mask.Pix {
			mask.Pix[i] = 255
		}
		text := boxText(10, 20, 40, 60)
		text.Letters[0].Mask, text.Antialias = mask, smooth
		text.Size.Width, text.Size.Height = 11000, 10
		if smooth == High {
			text.Size.Width, text.Size.Height = 5500, 5
		}
		img, _ := paint(t, text, 0, Fill{})
		return img.Rect.Dx()
	}
	if w := side(Normal); w != maxSide {
		t.Errorf("a wide text has %d pixels", w)
	}
	if w := side(High); w != 5500 {
		t.Errorf("a wide text has %d pixels of 5500", w)
	}
}

// Where nothing is blurred, every pixel is painted or not.
func TestOffIsHard(t *testing.T) {
	white, red := solid(0xffffff), solid(0xff0000)
	mirror := colors(Linear, 0, 0xffffff, 0x203040, 0xffaa00)
	for name, effects := range map[string][]Effect{
		"fill":      {Fill{Paint: white}},
		"outline":   {Outline{Width: 1.3, Paint: red}, Fill{Paint: white}, Outline{Width: 0.6, Offset: -0.6, Paint: red}},
		"outlines":  {Outline{Width: 0.4, Offset: 2.2, Paint: white}, Outline{Width: 2.2, Paint: red}},
		"board":     {Extrude{Depth: 5.5, Angle: 37, Spread: 1.4, Shade: 1, Paint: red}, Outline{Width: 1.4, Paint: white}},
		"shadow":    {Shadow{X: 2.6, Y: 1.2, Spread: 1, Paint: red}},
		"bevel":     {Fill{Paint: white}, Bevel{Depth: 3, Round: 0.5, Soft: 1, Mirror: mirror}},
		"wave":      {Outline{Width: 1, Paint: red}, Fill{Paint: white}, Move{Motion: Wave, Size: 5}},
		"hollow":    {clear0, Outline{Width: 1, Offset: -1, Paint: white}},
		"clear dot": {clear0, Pattern{Figure: Dots, Size: 5, Paint: white}, Pattern{Figure: Checks, Size: 3, Paint: red}},
		"stripes":   {clear0, Pattern{Figure: Stripes, Size: 3.3, Angle: 30, Paint: white}},
		"trace":     {Trace{Amount: 0.6, Paint: red}},
		"wipe":      {Wipe{Amount: 0.5, Paint: red}},
		"liquid":    {Liquid{Level: 0.6, Foam: 2}},
		"sparkles":  {Particles{Grain: Sparkles}},
		"snow":      {Particles{Grain: Snow, Size: 5}},
		"confetti":  {Particles{Grain: Confetti}},
		"bubbles":   {Particles{Grain: Bubbles}},
		"petals":    {Particles{Grain: Petals, Inner: true}},
		"veil":      {Veil{Amount: 0.5}},
		"flame":     {Flame{Height: 9}},
		"lightning": {Lightning{Amount: 1}},
		"pixelate":  {Outline{Width: 2, Paint: red}, Pixelate{Size: 3}},
		"rough":     {Outline{Width: 2, Paint: red}, Rough{}},
		"clouds":    {clear0, Pattern{Figure: Noise, Size: 9, Paint: white}},
	} {
		for _, size := range []float32{11, 24, 47} {
			text := textAs(t, "Rage 8&", size, 1, Off)
			img, _ := paint(t, text, 130*time.Millisecond, effects...)
			painted := 0
			for i := 3; i < len(img.Pix); i += 4 {
				if a := img.Pix[i]; a == 255 {
					painted++
				} else if a != 0 {
					t.Errorf("%s at %g: alpha %d", name, size, a)
					break
				}
			}
			if painted == 0 {
				t.Errorf("%s at %g: nothing is painted", name, size)
			}
		}
	}
}

// Effects that touch leave no holes, and paint as much as one would alone.
func TestOffHasNoHoles(t *testing.T) {
	white, red := solid(0xffffff), solid(0xff0000)
	one := []Effect{Outline{Width: 3.6, Paint: red}, Fill{Paint: white}}
	for i, parts := range [][]Effect{
		{Outline{Width: 1.2, Paint: red}, Outline{Width: 2.4, Offset: 1.2, Paint: white}},
		{Fill{Paint: white}, Outline{Width: 1.7, Paint: red}, Outline{Width: 1.9, Offset: 1.7, Paint: white}},
		{Outline{Width: 2.4, Offset: 1.2, Paint: white}, Outline{Width: 2.8, Offset: -1.6, Paint: red}},
	} {
		for _, size := range []float32{17, 30, 61} {
			for _, scale := range []float32{1, 1.5} {
				text := textAs(t, "Rage 8&", size, scale, Off)
				want, at := paint(t, text, 0, one...)
				got, gotAt := paint(t, text, 0, parts...)
				r := want.Rect.Add(at).Union(got.Rect.Add(gotAt))
				wrong := 0
				for y := r.Min.Y; y < r.Max.Y; y++ {
					for x := r.Min.X; x < r.Max.X; x++ {
						if pixelAt(want, at, x, y)[3] != pixelAt(got, gotAt, x, y)[3] {
							wrong++
						}
					}
				}
				if wrong > 0 {
					t.Errorf("%d at %g x %g: %d pixels are in one of them only", i, size, scale, wrong)
				}
			}
		}
	}
}

// Wherever a stem stands, it has the same width all the way.
func TestOffStems(t *testing.T) {
	for _, width := range []float64{0.6, 1, 1.5, 3, 4.4} {
		for x := 20.0; x < 21; x += 0.125 {
			text := boxText(x, 20, x+width, 60)
			text.Antialias = Off
			img, at := paint(t, text, 0, Fill{Paint: solid(0xffffff)}, Outline{Width: 0.7, Paint: solid(0xff0000)})
			var white, red int
			for y := 22; y < 58; y++ {
				w, r := 0, 0
				for i := range img.Rect.Dx() {
					switch pixelAt(img, at, at.X+i, y) {
					case [4]uint8{255, 255, 255, 255}:
						w++
					case [4]uint8{255, 0, 0, 255}:
						r++
					}
				}
				if y == 22 {
					white, red = w, r
				}
				if w != white || r != red {
					t.Fatalf("a stem of %g at %g has %d and %d pixels, and %d and %d above", width, x, w, r, white, red)
				}
			}
			if d := math.Abs(float64(white) - width); red != 2 || white < 1 || d > 1 {
				t.Errorf("a stem of %g at %g has %d pixels, and its outline %d", width, x, white, red)
			}
		}
	}
}

// A letter that fades keeps its alpha, and what is blurred stays soft.
func TestOffKeepsSoftness(t *testing.T) {
	text := boxText(30, 20, 60, 60)
	text.Antialias = Off
	img, at := paint(t, text, 0, Fill{}, Reveal{Amount: 0.5})
	if a := pixelAt(img, at, 40, 40)[3]; a < 100 || a > 155 {
		t.Errorf("alpha %d of a letter that has half appeared", a)
	}
	for _, e := range []Effect{Shadow{Blur: 6}, Glow{Size: 8}, Outline{Width: 2, Soft: 3}} {
		img, at := paint(t, text, 0, e)
		steps := map[uint8]bool{}
		for x := 60; x < 72; x++ {
			steps[pixelAt(img, at, x, 40)[3]] = true
		}
		if len(steps) < 4 {
			t.Errorf("%+v has only %d steps", e, len(steps))
		}
	}
}

// The folds of a bevel are as smooth as if they were painted much larger.
func TestFoldsAreSmooth(t *testing.T) {
	shape := func(k float64) *Text {
		text := shapeText(int(80*k), int(80*k), rectangle(40*k, 40*k, 28*k, 15*k, 27))
		text.Scale, text.Size.Width, text.Size.Height = float32(k), 80, 80
		return text
	}
	for _, tt := range []struct {
		bevel Bevel
		most  float64
	}{
		{Bevel{Depth: 30, Light: -110}, 2.6},
		{Bevel{Depth: 5, Light: -110}, 2.2},
		{Bevel{Depth: 8, Round: 1, Light: -110, Shine: 0.5}, 2.4},
		{Bevel{Depth: 6, Light: -110, Mirror: colors(Linear, 0, 0xffffff, 0x102040, 0xffc080)}, 3.8},
	} {
		effects := []Effect{Fill{Paint: solid(0x808080)}, tt.bevel}
		got, at := paint(t, shape(1), 0, effects...)
		want, wantAt := paint(t, shape(8), 0, effects...)
		for range 3 {
			want, wantAt = average(want, wantAt)
		}
		d := roughness(got, at, want, wantAt)
		if d > tt.most {
			t.Errorf("%+v is off by %.2f, want %.2f", tt.bevel, d, tt.most)
		}
	}
}

func TestSoftBevel(t *testing.T) {
	text := boxText(20, 10, 80, 70)
	// How fast the light changes across the fold in the middle.
	step := func(soft float32) int {
		img, at := paint(t, text, 0, Fill{Paint: solid(0x808080)}, Bevel{Depth: 40, Light: -90, Soft: soft})
		most := 0
		for y := 30; y < 50; y++ {
			d := int(pixelAt(img, at, 50, y)[0]) - int(pixelAt(img, at, 50, y+1)[0])
			most = max(most, d, -d)
		}
		return most
	}
	if hard, soft, softer := step(0), step(4), step(10); hard < 2*soft || soft <= softer {
		t.Errorf("the fold changes by %d, with Soft by %d and %d", hard, soft, softer)
	}
}

func TestMirror(t *testing.T) {
	text := boxText(20, 10, 80, 70)
	sky, horizon, ground := [4]uint8{0, 0, 255, 255}, [4]uint8{255, 255, 255, 255}, [4]uint8{255, 0, 0, 255}
	// Neither light nor shadow, only the mirror.
	b := Bevel{
		Depth: 8, Light: -90, Highlight: widget.RGBA(1, 1, 1, 0.002), Shade: widget.RGBA(0, 0, 0, 0.002),
		Mirror: Paint{
			Colors: []widget.Color{widget.Hex(0x0000ff), widget.Hex(0x0000ff), widget.Hex(0xffffff), widget.Hex(0xffffff), widget.Hex(0xff0000), widget.Hex(0xff0000)},
			Stops:  []float32{0, 0.15, 0.2, 0.8, 0.85, 1},
		},
	}
	img, at := paint(t, text, 0, Fill{Paint: solid(0x00ff00)}, b)
	for _, tt := range []struct {
		name string
		y    int
		want [4]uint8
	}{{"top", 14, sky}, {"front", 40, horizon}, {"bottom", 66, ground}} {
		if got := pixelAt(img, at, 50, tt.y); !near(got, tt.want, 3) {
			t.Errorf("the %s mirrors %v, want %v", tt.name, got, tt.want)
		}
	}
	b.Sunken = true
	img, at = paint(t, text, 0, b)
	if got := pixelAt(img, at, 50, 14); !near(got, ground, 3) {
		t.Errorf("the top of a sunken bevel mirrors %v", got)
	}
	// The fill shows through as much as the colors are clear.
	b.Mirror = Solid(widget.RGBA(1, 0, 0, 0.5))
	img, at = paint(t, text, 0, Fill{Paint: solid(0x00ff00)}, b)
	if got := pixelAt(img, at, 50, 40); !near(got, [4]uint8{128, 128, 0, 255}, 3) {
		t.Errorf("half a mirror on green is %v", got)
	}
}

func TestMirrorMoves(t *testing.T) {
	text := boxText(20, 10, 80, 70)
	b := Bevel{Depth: 8, Mirror: colors(Linear, 0, 0xffffff, 0x102040, 0xffc080)}
	if Animated([]Effect{b}) {
		t.Error("a mirror that stands still is animated")
	}
	still, _ := paint(t, text, 0, b)
	same, _ := paint(t, text, time.Second, b)
	if !bytes.Equal(still.Pix, same.Pix) {
		t.Error("a mirror that stands still changes")
	}
	b.Mirror.Speed = 0.3
	if !Animated([]Effect{b}) {
		t.Error("a mirror that moves is not animated")
	}
	from, _ := paint(t, text, 0, b)
	to, _ := paint(t, text, time.Second, b)
	if bytes.Equal(from.Pix, to.Pix) {
		t.Error("a mirror that moves does not change")
	}
}
