package gfx

import (
	"math"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
)

// Colour temperatures that [KelvinRGB] tells apart, in kelvin.
const (
	MinKelvin = 1000
	MaxKelvin = 25000
)

// The table is even in reciprocal temperature (mired), where equal steps
// look about equally large.
const kelvinSteps = 256

var kelvinTable = sync.OnceValue(func() *[kelvinSteps]mgl32.Vec3 {
	var t [kelvinSteps]mgl32.Vec3
	for i := range t {
		u := float64(i) / (kelvinSteps - 1)
		t[i] = whitePoint(1 / (u/MinKelvin + (1-u)/MaxKelvin))
	}
	return &t
})

// KelvinRGB returns the linear RGB tint of a light of colour temperature k:
// about 1900 for a candle, 2700 for a warm bulb, 4000 for an office tube,
// 6500 for daylight (white) and 10000 for a clear sky. Its luminance is 1,
// so a light keeps its brightness as its temperature changes, and a channel
// may exceed 1. Temperatures outside [MinKelvin, MaxKelvin] count as the
// nearest of the two. Zero, a negative or a NaN is no temperature: white.
func KelvinRGB(k float32) mgl32.Vec3 {
	if !(k > 0) {
		return mgl32.Vec3{1, 1, 1}
	}
	inv := 1 / float64(min(max(k, MinKelvin), MaxKelvin))
	at := (inv - 1./MaxKelvin) / (1./MinKelvin - 1./MaxKelvin) * (kelvinSteps - 1)
	i := min(max(int(at), 0), kelvinSteps-2)
	u := float32(at - float64(i))
	t := kelvinTable()
	return t[i].Mul(1 - u).Add(t[i+1].Mul(u))
}

// whitePoint is the tint at one temperature. Warm lamps glow like a black
// body. Daylight, and the lamps that imitate it, are a little greener, and
// only on that curve is 6504 K the white of an sRGB display. The two run
// side by side, so blend from one to the other between 4000 and 5000 K.
func whitePoint(k float64) mgl32.Vec3 {
	x, y := blackBody(k)
	if k > 4000 {
		dx, dy := daylight(k)
		w := min((k-4000)/1000, 1)
		w = w * w * (3 - 2*w)
		x, y = x+(dx-x)*w, y+(dy-y)*w
	}
	// XYZ of luminance 1, then linear sRGB (IEC 61966-2-1).
	X, Z := x/y, (1-x-y)/y
	rgb := [3]float64{
		3.2404542*X - 1.5371385 - 0.4985314*Z,
		-0.9692660*X + 1.8760108 + 0.0415560*Z,
		0.0556434*X - 0.2040259 + 1.0572252*Z,
	}
	// Candlelight is outside the gamut: drop the negative blue and keep
	// the luminance.
	var luma float64
	for i, w := range [3]float64{0.2126, 0.7152, 0.0722} {
		rgb[i] = max(rgb[i], 0)
		luma += w * rgb[i]
	}
	return mgl32.Vec3{float32(rgb[0] / luma), float32(rgb[1] / luma), float32(rgb[2] / luma)}
}

// blackBody returns the CIE 1931 chromaticity of Planck's law at k kelvin,
// with the observer of Wyman, Sloan and Shirley, "Simple Analytic
// Approximations to the CIE XYZ Color Matching Functions" (JCGT 2013).
func blackBody(k float64) (x, y float64) {
	lobe := func(nm, mean, below, above float64) float64 {
		s := below
		if nm >= mean {
			s = above
		}
		return math.Exp(-0.5 * (nm - mean) * (nm - mean) / (s * s))
	}
	var X, Y, Z float64
	for nm := 360.; nm <= 830; nm += 5 {
		// The second radiation constant is 1.438777e7 nm K.
		power := math.Pow(nm/560, -5) / math.Expm1(1.438777e7/(nm*k))
		X += power * (1.056*lobe(nm, 599.8, 37.9, 31.0) + 0.362*lobe(nm, 442.0, 16.0, 26.7) - 0.065*lobe(nm, 501.1, 20.4, 26.2))
		Y += power * (0.821*lobe(nm, 568.8, 46.9, 40.5) + 0.286*lobe(nm, 530.9, 16.3, 31.1))
		Z += power * (1.217*lobe(nm, 437.0, 11.8, 36.0) + 0.681*lobe(nm, 459.0, 26.0, 13.8))
	}
	return X / (X + Y + Z), Y / (X + Y + Z)
}

// daylight is the CIE daylight locus (CIE 015), defined from 4000 K to
// 25000 K.
func daylight(k float64) (x, y float64) {
	t := 1000 / k
	if k <= 7000 {
		x = 0.244063 + t*(0.09911+t*(2.9678-4.6070*t))
	} else {
		x = 0.237040 + t*(0.24748+t*(1.9018-2.0064*t))
	}
	return x, -3*x*x + 2.870*x - 0.275
}
