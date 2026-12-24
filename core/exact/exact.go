// Package exact has the trigonometry that a simulation may use. Its results
// are the same bits on every processor, which those of package math are not:
// the compiler fuses products into sums where it can, and some functions are
// written in assembly for one processor only.
//
// Results are within 1e-15 of the true ones for angles up to 2^20 radians.
// Larger angles are equal everywhere, but lose accuracy. math.Sqrt, Abs,
// Floor and the like are exact already.
//
// Every product that feeds a sum is written float64(x*y), which keeps the two
// from being fused. So is a product that a function returns: the compiler
// inlines the function and then fuses it with its caller's sum. Package
// exacttest finds what was missed.
//
//god3:sim
package exact

import "math"

// π/2 in three parts. The first two have 33 bits, so that their products with
// a whole number below 2^20 are exact.
const (
	quarter1 = 0x1.921fb54400000p+0
	quarter2 = 0x1.0b4611a600000p-34
	quarter3 = 0x1.3198a2e037073p-69
)

// Sin returns the sine of x radians.
func Sin(x float64) float64 { s, _ := Sincos(x); return s }

// Cos returns the cosine of x radians.
func Cos(x float64) float64 { _, c := Sincos(x); return c }

// Sincos returns Sin(x) and Cos(x). Both are NaN for an x that is not finite.
func Sincos(x float64) (sin, cos float64) {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return math.NaN(), math.NaN()
	}
	if math.Abs(x) > 1<<20 {
		x = math.Mod(x, 2*math.Pi)
	}
	k := math.Round(x * (2 / math.Pi))
	r := x - float64(k*quarter1)
	r -= float64(k * quarter2)
	r -= float64(k * quarter3)
	// What is left is at most π/4, where the series end soon.
	z := float64(r * r)
	s := 1 - float64(z/(16*17))
	for n := 14.; n > 0; n -= 2 {
		s = 1 - float64(float64(z*s)/(n*(n+1)))
	}
	s = float64(s * r)
	c := 1 - float64(z/(17*18))
	for n := 15.; n > 0; n -= 2 {
		c = 1 - float64(float64(z*c)/(n*(n+1)))
	}
	switch int64(k) & 3 {
	case 1:
		return c, -s
	case 2:
		return -s, -c
	case 3:
		return -c, s
	}
	return s, c
}

// Atan2 returns the angle of the point (x, y), from -π to π, with the signs
// and the special cases of [math.Atan2].
func Atan2(y, x float64) float64 {
	ay, ax := math.Abs(y), math.Abs(x)
	var a float64 // of (ax, ay), from 0 to π/2
	switch {
	case math.IsNaN(x) || math.IsNaN(y):
		return math.NaN()
	case ay == 0:
	case math.IsInf(ay, 1) && math.IsInf(ax, 1):
		a = math.Pi / 4
	case ay <= ax:
		a = atan(ay / ax)
	default:
		a = math.Pi/2 - atan(ax/ay)
	}
	if math.Signbit(x) {
		a = math.Pi - a
	}
	return math.Copysign(a, y)
}

// atan is the angle whose tangent is t, from 0 to 1. It halves the angle
// twice, to at most π/16, and sums the series.
func atan(t float64) float64 {
	for range 2 {
		t /= 1 + math.Sqrt(1+float64(t*t))
	}
	z := float64(t * t)
	sum := 0.
	for n := 25.; n > 0; n -= 2 {
		sum = 1/n - float64(z*sum)
	}
	return float64(float64(4*t) * sum)
}

// Hypot returns the length of (x, y), for lengths whose square a float64
// holds.
func Hypot(x, y float64) float64 { return math.Sqrt(float64(x*x) + float64(y*y)) }
