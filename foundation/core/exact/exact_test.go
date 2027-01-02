package exact_test

import (
	"hash/fnv"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/exact"
)

func TestAgainstMath(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	near := func(name string, got, want float64, at ...float64) {
		t.Helper()
		if !(math.Abs(got-want) <= 1e-15) {
			t.Fatalf("%s%v is %v, want %v", name, at, got, want)
		}
	}
	for i := range 200000 {
		x := (rng.Float64() - .5) * []float64{1e-9, 1, 10, 1000, 1 << 21}[i%5]
		s, c := exact.Sincos(x)
		near("Sin", s, math.Sin(x), x)
		near("Cos", c, math.Cos(x), x)
		if s != exact.Sin(x) || c != exact.Cos(x) {
			t.Fatal("Sin and Cos differ from Sincos at", x)
		}
		y, x := rng.NormFloat64()*math.Exp2(float64(i%41-20)), rng.NormFloat64()
		near("Atan2", exact.Atan2(y, x)/4, math.Atan2(y, x)/4, y, x) // an ulp of π is 4e-16
		if got, want := exact.Hypot(x, y), math.Hypot(x, y); math.Abs(got-want) > 1e-15*want {
			t.Fatalf("Hypot(%v, %v) is %v, want %v", x, y, got, want)
		}
	}
	for i := range 64 { // the multiples of π/4
		x := float64(i-32) * math.Pi / 4
		near("Sin", exact.Sin(x), math.Sin(x), x)
		near("Cos", exact.Cos(x), math.Cos(x), x)
	}
}

func TestSpecialCases(t *testing.T) {
	inf, nan := math.Inf(1), math.NaN()
	values := []float64{0, math.Copysign(0, -1), 1, -1, inf, -inf, nan, 5e-324, math.MaxFloat64}
	for _, y := range values {
		for _, x := range values {
			got, want := exact.Atan2(y, x), math.Atan2(y, x)
			if math.IsNaN(got) != math.IsNaN(want) || math.Abs(got-want) > 1e-15 || !math.IsNaN(want) && math.Signbit(got) != math.Signbit(want) {
				t.Errorf("Atan2(%v, %v) is %v, want %v", y, x, got, want)
			}
		}
	}
	for _, x := range []float64{inf, -inf, nan} {
		if s, c := exact.Sincos(x); !math.IsNaN(s) || !math.IsNaN(c) {
			t.Errorf("Sincos(%v) is %v, %v", x, s, c)
		}
	}
	if s, c := exact.Sincos(math.MaxFloat64); !(math.Abs(exact.Hypot(s, c)-1) < 1e-12) {
		t.Errorf("Sincos of the largest number is %v, %v", s, c)
	}
	if s := exact.Sin(math.Copysign(0, -1)); s != 0 {
		t.Error("Sin(-0) is", s)
	}
}

// The bits are those of every other processor.
func TestSameBits(t *testing.T) {
	const want = 0x417735222e2b03f8
	h := fnv.New64a()
	put := func(v ...float64) {
		var b [8]byte
		for _, v := range v {
			for i, u := 0, math.Float64bits(v); i < 8; i++ {
				b[i] = byte(u >> (8 * i))
			}
			h.Write(b[:])
		}
	}
	rng := rand.New(rand.NewPCG(3, 4))
	for range 100000 {
		x, y := (rng.Float64()-.5)*100, (rng.Float64()-.5)*100
		s, c := exact.Sincos(x)
		put(s, c, exact.Atan2(y, x), exact.Hypot(x, y))
	}
	if got := h.Sum64(); got != want {
		t.Errorf("the results hash to %#x, want %#x", got, uint64(want))
	}
}

func BenchmarkSincos(b *testing.B) {
	x := 0.
	for b.Loop() {
		s, _ := exact.Sincos(x)
		x += 1 + s
	}
}

func BenchmarkAtan2(b *testing.B) {
	x := 1.
	for b.Loop() {
		x += exact.Atan2(x, 3)
	}
}
