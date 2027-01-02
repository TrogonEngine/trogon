package units

import "testing"

func TestCover(t *testing.T) {
	scales := []float64{.5, .75, 1, 1.1, float64(float32(1.1)), 1.25, 1.5, 1.75, 1.875, 2, 2.25, 2.5, 3, 4}
	for _, scale := range scales {
		for pixels := 1; pixels <= 4000; pixels++ {
			n := Cover(float64(pixels), scale)
			if got := float64(n) * scale; got < float64(pixels)-.07 {
				t.Fatalf("%d units of %v are %v pixels, and the window has %d", n, scale, got, pixels)
			}
			if n > 1 && float64(n-1)*scale >= float64(pixels) {
				t.Fatalf("%d units of %v are too many for %d pixels", n, scale, pixels)
			}
		}
	}
}

// Whole units stay what they are, through any number of conversions.
func TestCoverOfWholeUnits(t *testing.T) {
	for _, scale := range []float64{.5, .75, 1, 1.25, 1.5, 1.75, 2, 2.5, 3} {
		for n := 1; n <= 4000; n++ {
			if got := Cover(float64(n)*scale, scale); got != n {
				t.Fatalf("%d units of %v come back as %d", n, scale, got)
			}
		}
	}
}

func TestCoverOfNothing(t *testing.T) {
	for _, pixels := range []float64{0, -3} {
		if got := Cover(pixels, 2); got != 0 {
			t.Errorf("Cover(%v) = %d", pixels, got)
		}
	}
	if got := Cover(7, 0); got != 7 {
		t.Errorf("without a scale 7 pixels are %d units", got)
	}
}

func TestWhole(t *testing.T) {
	for _, tt := range []struct {
		length float32
		want   int
	}{{-3, -3}, {0, 0}, {.001, 0}, {.5, 1}, {19, 19}, {19.5, 20}, {19.9999, 20}, {20.0001, 20}, {4000.001, 4000}, {4000.1, 4001}} {
		if got := Whole(tt.length); got != tt.want {
			t.Errorf("Whole(%v) = %d, want %d", tt.length, got, tt.want)
		}
	}
}
