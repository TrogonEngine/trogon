package textfx

import (
	"image"
	"math"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// shapeText returns a text with one letter of the given distance from its
// edge, above zero inside, which is exact.
func shapeText(w, h int, dist func(x, y float64) float64) *Text {
	const n = 16
	m := image.NewAlpha(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			if d := dist(float64(x)+0.5, float64(y)+0.5); abs(float32(d)) > 1 {
				if d > 0 {
					m.Pix[y*m.Stride+x] = 255
				}
				continue
			}
			in := 0
			for i := range n * n {
				if dist(float64(x)+(float64(i%n)+0.5)/n, float64(y)+(float64(i/n)+0.5)/n) > 0 {
					in++
				}
			}
			m.Pix[y*m.Stride+x] = uint8((in*255 + n*n/2) / (n * n))
		}
	}
	return &Text{
		Letters: []Letter{{Mask: m, Baseline: geometry.Pt(float32(w)/2, float32(h))}},
		Size:    geometry.Sz(float32(w), float32(h)), Scale: 1, Color: widget.ColorWhite,
	}
}

func circle(cx, cy, r float64) func(x, y float64) float64 {
	return func(x, y float64) float64 { return r - math.Hypot(x-cx, y-cy) }
}

// rectangle has the size 2w x 2h and is turned by a number of degrees.
func rectangle(cx, cy, w, h, turn float64) func(x, y float64) float64 {
	sin, cos := math.Sincos(turn * math.Pi / 180)
	return func(x, y float64) float64 {
		x, y = x-cx, y-cy
		dx, dy := math.Abs(x*cos+y*sin)-w, math.Abs(y*cos-x*sin)-h
		return -(math.Hypot(max(dx, 0), max(dy, 0)) + min(max(dx, dy), 0))
	}
}

func fieldOf(t *Text, margin int) *field {
	var r Renderer
	l := newLetters(t, 1)
	f := r.newField(l, nil, nil, l.ink.Inset(-margin), false)
	f.addSlopes(&r, true)
	return f
}

func TestDistance(t *testing.T) {
	tests := []struct {
		name   string
		dist   func(x, y float64) float64
		most   float64 // error in pixels
		corner float64 // error where a corner is the nearest place
	}{
		{"circle", circle(40.3, 39.6, 30.2), 0.15, 0},
		{"small circle", circle(40.3, 39.6, 5.4), 0.15, 0},
		{"rectangle", rectangle(40.3, 39.6, 25.3, 12.8, 0), 0.03, 0.04},
		{"turned", rectangle(40.3, 39.6, 25.3, 12.8, 30), 0.35, 0.6},
		{"turned a little", rectangle(40.3, 39.6, 25.3, 12.8, 4), 0.1, 0.1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := fieldOf(shapeText(80, 80, tt.dist), 20)
			var worst, corner, sum, turn float64
			for y := range f.h {
				for x := range f.w {
					px, py := float64(f.rect.Min.X+x)+0.5, float64(f.rect.Min.Y+y)+0.5
					want := tt.dist(px, py)
					off := math.Abs(float64(f.dist[y*f.w+x]) - want)
					sum += off
					// The exact direction to where the distance grows.
					gx := (tt.dist(px+0.01, py) - tt.dist(px-0.01, py)) / 0.02
					gy := (tt.dist(px, py+0.01) - tt.dist(px, py-0.01)) / 0.02
					if tt.corner > 0 && want < 0 && abs(float32(tt.dist(px+gx*(0.5-want), py+gy*(0.5-want))-0.5)) > 0.01 {
						corner = max(corner, off)
						continue
					}
					worst = max(worst, off)
					// The middle of a circle has no direction.
					if tt.corner == 0 && want < 26 && x > 2 && y > 2 && x < f.w-3 && y < f.h-3 && tt.name == "circle" {
						a := math.Atan2(float64(f.slopeY[y*f.w+x]), float64(f.slopeX[y*f.w+x]))
						turn = max(turn, math.Abs(math.Remainder(a-math.Atan2(gy, gx), 2*math.Pi)))
					}
				}
			}
			mean := sum / float64(f.w*f.h)
			t.Logf("worst %.3f, at corners %.3f, mean %.4f, slope off by %.1f degrees", worst, corner, mean, turn*180/math.Pi)
			if worst > tt.most || corner > tt.corner || mean > 0.06 {
				t.Errorf("distance is off by %.3f pixels, want at most %.3f, at corners by %.3f, want %.3f",
					worst, tt.most, corner, tt.corner)
			}
			if turn > 0.05 {
				t.Errorf("slope is off by %.3f", turn)
			}
		})
	}
}

func TestNearestLetter(t *testing.T) {
	text := shapeText(40, 40, circle(20, 20, 10))
	second := shapeText(40, 40, circle(20, 20, 10)).Letters[0]
	second.Mask.Rect = second.Mask.Rect.Add(image.Pt(50, 0))
	text.Letters = append(text.Letters, second)
	f := fieldOf(text, 12)
	for y := range f.h {
		for x := range f.w {
			px := f.rect.Min.X + x
			want := int32(0)
			if px >= 45 {
				want = 1
			}
			if got := f.near[y*f.w+x]; got != want && px != 44 && px != 45 {
				t.Fatalf("near at %d, %d = %d, want %d", px, f.rect.Min.Y+y, got, want)
			}
		}
	}
}

func TestBlurIsGaussian(t *testing.T) {
	for _, sigma := range []float32{0.6, 2, 5.5, 17, 40} {
		const n = 800
		var r Renderer
		src := make([]float32, n*8)
		for y := range 8 {
			for x := n / 2; x < n; x++ {
				src[y*n+x] = 1
			}
		}
		// The rows above and below are empty, so make the columns long enough.
		tall := make([]float32, n*n)
		for y := range n {
			copy(tall[y*n:], src[:n])
		}
		b := newBlurred(n, n, sigma)
		b.data = make([]float32, b.w*b.h)
		b.fill(&r, tall, n, n, sigma)
		row := make([]float32, n)
		b.row(row, 0, n/2)
		var worst float64
		for x := n/2 - int(3*sigma) - 2; x < n/2+int(3*sigma)+2; x++ {
			want := 0.5 + 0.5*math.Erf((float64(x)+0.5-n/2)/(float64(sigma)*math.Sqrt2))
			worst = max(worst, math.Abs(float64(row[x])-want))
		}
		t.Logf("sigma %g: off by %.4f", sigma, worst)
		if worst > 0.02 && sigma > 1 || worst > 0.06 {
			t.Errorf("sigma %g: off by %.3f", sigma, worst)
		}
	}
}

func TestExp(t *testing.T) {
	for v := float32(0); v > -20; v -= 0.1 {
		if got, want := float64(exp(v)), math.Exp(float64(v)); math.Abs(got-want) > 0.002 {
			t.Errorf("exp(%g) = %g, want %g", v, got, want)
		}
	}
}

func TestTurns(t *testing.T) {
	for i := range 1000 {
		want := (float64(i) + 0.5) / 1000
		sin, cos := math.Sincos(2 * math.Pi * want)
		if got := turnsOf(float32(cos)*3, float32(sin)*3); math.Abs(float64(got)-want) > 2e-4 {
			t.Errorf("turnsOf at %g = %g", want, got)
		}
	}
}

// Letters that go on over the border of a picture that is cut have corners at
// every place of it.
func TestLettersAtTheBorder(t *testing.T) {
	for seed := range uint32(40) {
		mask := image.NewAlpha(image.Rect(0, 0, 24, 24))
		for i := range mask.Pix {
			if hash(uint32(i/24/3), uint32(i%24/3), seed)%2 == 0 {
				mask.Pix[i] = 255
			}
		}
		l := newLetters(&Text{Letters: []Letter{{Mask: mask}}}, 1)
		for cut := range 3 {
			var r Renderer
			r.newField(l, nil, nil, image.Rect(3+cut, 3+cut, 20-cut, 20-cut), false)
		}
	}
}
