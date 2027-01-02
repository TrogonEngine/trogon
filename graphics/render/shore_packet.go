package render

import "math"

// A packet is a complex envelope in ray coordinates. Each lattice site
// chooses both quadratures independently. Interpolating the coefficients
// instead of angles avoids phase jumps and preserves the direction of travel.
// Mirror the integer mixer and the lattice in swell_compute.wgsl.
type shorePacket struct {
	along, across float32
	key           uint32
}

const packetBound = 1.88 // hypot(1.65, .90), rounded up
const groupLength = 1.32 * 2 * math.Pi
const groupWidth = .87 * 2 * math.Pi

func packetHash(x uint32) uint32 {
	x ^= x >> 16
	x *= 0x7feb352d
	x ^= x >> 15
	x *= 0x846ca68b
	return x ^ (x >> 16)
}

func (w *swell) placePacket(f OceanFrame) {
	x, z := float64(f.Center[0])+f.Origin[0], float64(f.Center[2])+f.Origin[1]
	// For deep gravity waves d(omega)/dk = omega/(2k).
	// Reduce the origin before conversion to float32. Indices wrap at
	// 65536 cells so an origin shift never re-rolls the sea.
	w.along = float32(math.Remainder(((x*w.x+z*w.z)*w.k-.5*f.Seconds*w.speed)/groupLength, 65536))
	w.across = float32(math.Remainder(((z*w.x-x*w.z)*w.k)/groupWidth, 65536))
}

func (w *swell) packetUV(x, z float32, delay float64) (float32, float32) {
	// The extra travel time over the shelf is predominantly in shallow
	// water, where group and phase speeds converge. Carry the unwrapped
	// delay at full phase speed through that part of the ray.
	return float32(((float64(x)*w.x+float64(z)*w.z)*w.k + .5*delay) / groupLength),
		float32((float64(z)*w.x - float64(x)*w.z) * w.k / groupWidth)
}

func packetAxis(v float32) (uint32, float32) {
	i := int32(math.Floor(float64(v)))
	t := v - float32(i)
	return uint32(i) & 65535, t * t * (3 - 2*t)
}

func packetRow(key, x, y uint32, t float32) (float32, float32) {
	a := packetHash((x | y<<16) ^ key)
	b := packetHash((((x + 1) & 65535) | y<<16) ^ key)
	lo, hi := float32(a&65535), float32(a>>16)
	return lo + t*(float32(b&65535)-lo), hi + t*(float32(b>>16)-hi)
}

func (w *swell) packet(x, z float32, delay, s, c float64) (float64, float64, float64) {
	u, v := w.packetUV(x, z, delay)
	ix, tx := packetAxis(u + w.along)
	iz, tz := packetAxis(v + w.across)
	a, b := packetRow(w.key, ix, iz, tx)
	d, e := packetRow(w.key, ix, (iz+1)&65535, tx)
	re := float64(.21 + (a+tz*(d-a))*(1.44/65535))
	im := float64(-.90 + (b+tz*(e-b))*(1.80/65535))
	amp := math.Sqrt(re*re + im*im)
	return (s*re + c*im) / amp, (c*re - s*im) / amp, amp
}

// A crest tilts forward as it shoals. A quadrature component in the
// second harmonic shortens the rising interval at a fixed shore point.
// Return both displacement and its derivative with respect to phase.
func shoreShape(s, c, sharp float64) (float64, float64) {
	return s + sharp*(2*s*s-1-1.36*s*c), c + sharp*(4*s*c-1.36*(c*c-s*s))
}

func (o *Ocean) troughLimit(depth float32) float64 {
	if o.shoreBreak {
		return .086 + max(0, float64(depth))*.70
	}
	return max(.035, float64(depth)*.77)
}
