package textfx

import "math"

// hash mixes three numbers into one that looks random.
func hash(a, b, c uint32) uint32 {
	h := a*0x9e3779b1 ^ b*0x85ebca77 ^ c*0xc2b2ae3d
	h ^= h >> 15
	h *= 0x2c1b3c6d
	h ^= h >> 12
	h *= 0x297a2d39
	return h ^ h>>15
}

// hashUnit returns a number from 0 up to 1, and hashSigned from -1 up to 1.
func hashUnit(a, b uint32) float32   { return float32(hash(a, b, 0)>>8) / (1 << 24) }
func hashSigned(a, b uint32) float32 { return hashUnit(a, b)*2 - 1 }

// slopes are the gradients of the noise, evenly around a circle.
var slopes = func() (s [64][2]float32) {
	for i := range s {
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(len(s)))
		s[i] = [2]float32{float32(cos), float32(sin)}
	}
	return s
}()

// low returns the low bits of a number, which is all that a hash needs.
func low(v int) uint32 { return uint32(v) } //nolint:gosec // see above

// low64 is like low, for a whole number that may be too large for an int.
func low64(v float64) uint32 { return uint32(int64(v)) } //nolint:gosec // see low

// noise is gradient noise, about from -0.7 to 0.7, with one hill or hollow
// for a unit. It has moved to the right by a number of units.
func noise(x, y float32, moved int, seed uint32) float32 {
	ix, iy := floor(x), floor(y)
	fx, fy := x-float32(ix), y-float32(iy)
	at := func(cx, cy int, dx, dy float32) float32 {
		s := &slopes[hash(low(cx-moved), low(cy), seed)%64]
		return s[0]*dx + s[1]*dy
	}
	u := fx * fx * fx * (fx*(fx*6-15) + 10)
	v := fy * fy * fy * (fy*(fy*6-15) + 10)
	top := lerp(at(ix, iy, fx, fy), at(ix+1, iy, fx-1, fy), u)
	bottom := lerp(at(ix, iy+1, fx, fy-1), at(ix+1, iy+1, fx-1, fy-1), u)
	return lerp(top, bottom, v)
}

// drift is how far the clouds of each size have moved: whole units, and the
// rest of one. So they move as smoothly after a year as at the start.
type drift [3]struct {
	whole int
	rest  float32
}

// newDrift moves small clouds faster, so that the whole changes its shape.
func newDrift(by float64) (d drift) {
	for i, rate := range [3]float64{1, 2.9, 7} {
		whole := math.Floor(by * rate)
		d[i].whole, d[i].rest = int(whole), float32(by*rate-whole)
	}
	return d
}

// clouds adds up noise of several sizes, and spreads it evenly from 0 to 1.
func clouds(x, y float32, by *drift, seed uint32) float32 {
	n := noise(x-by[0].rest, y, by[0].whole, seed) +
		noise(x*2.03+17.3-by[1].rest, y*2.03+5.1, by[1].whole, seed+1)*0.5 +
		noise(x*4.11+3.7-by[2].rest, y*4.11+11.9, by[2].whole, seed+2)*0.25
	return spread(n)
}

// spread turns clouds, which are mostly in the middle, into numbers that are
// about as often near 0 as near 1.
func spread(n float32) float32 {
	const deviation = 0.247
	// Close to the error function, but it reaches the ends.
	const last = 3.3 * deviation
	left := 1 - min(abs(n)/last, 1)
	s := 0.5 - 0.5*left*left*left
	if n < 0 {
		return 0.5 - s
	}
	return 0.5 + s
}
