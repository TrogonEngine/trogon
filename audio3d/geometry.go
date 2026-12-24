package audio3d

import (
	"errors"
	"math"
)

// Vec3 is a point in metres or a direction. The default frame is right-handed:
// +X right, +Y up and -Z forward.
type Vec3 struct{ X, Y, Z float64 }

func (v Vec3) dot(b Vec3) float64 { return v.X*b.X + v.Y*b.Y + v.Z*b.Z }
func (v Vec3) cross(b Vec3) Vec3 {
	return Vec3{v.Y*b.Z - v.Z*b.Y, v.Z*b.X - v.X*b.Z, v.X*b.Y - v.Y*b.X}
}
func (v Vec3) relative(origin Vec3) Vec3 { return Vec3{v.X - origin.X, v.Y - origin.Y, v.Z - origin.Z} }
func (v Vec3) length() float64           { return math.Hypot(math.Hypot(v.X, v.Y), v.Z) }
func (v Vec3) unit() (Vec3, bool) {
	n := v.length()
	if !(n > 0 && n <= math.MaxFloat64) {
		return Vec3{}, false
	}
	return Vec3{v.X / n, v.Y / n, v.Z / n}, true
}

// Listener gives the receiver's position and orientation. Set both orientation
// vectors or leave both zero for the default frame. Up need not be orthogonal
// to Forward. Parallel and nearly parallel directions are rejected.
type Listener struct {
	Position, Forward, Up Vec3
}

// Point is a mono emitter. Gain applies up to Reference metres (default 1).
// Beyond Reference, amplitude falls as 1/distance. Limit zero disables
// distance culling. A nonzero Limit must be greater than Reference.
type Point struct {
	Position               Vec3
	Gain, Reference, Limit float64
}

// ErrGeometry indicates an invalid position, orientation or distance range.
var ErrGeometry = errors.New("audio3d: invalid geometry")

func (l Listener) basis() (right, up, forward Vec3, ok bool) {
	if l.Forward == (Vec3{}) && l.Up == (Vec3{}) {
		return Vec3{X: 1}, Vec3{Y: 1}, Vec3{Z: -1}, true
	}
	f, fOK := l.Forward.unit()
	u, uOK := l.Up.unit()
	cross := f.cross(u)
	if !fOK || !uOK || cross.length() < 1e-8 {
		return
	}
	r, _ := cross.unit()
	return r, r.cross(f), f, true
}

// Locate transforms p into listener-relative angles and distance gain. The
// last tenth of the audible distance range fades smoothly to zero. A source
// at the listener is centered. Velocities and room acoustics belong to the host.
func (l Listener) Locate(p Point) (Cue, error) {
	r, u, f, ok := l.basis()
	if p.Reference == 0 {
		p.Reference = 1
	}
	if !ok || !(p.Reference > 0 && p.Reference <= math.MaxFloat64) ||
		!(p.Limit == 0 || p.Limit > p.Reference && p.Limit <= math.MaxFloat64) {
		return Cue{}, ErrGeometry
	}
	c := Cue{Gain: p.Gain}
	if !c.Valid() {
		return Cue{}, ErrCue
	}
	delta := p.Position.relative(l.Position)
	d := delta.length()
	if !(d <= math.MaxFloat64) {
		return Cue{}, ErrGeometry
	}
	if d == 0 {
		return c, nil
	}
	direction, _ := delta.unit()
	x, y, z := direction.dot(r), direction.dot(u), direction.dot(f)
	horizontal := math.Hypot(x, z)
	if horizontal > 1e-12 {
		c.Azimuth = math.Atan2(x, z)
	}
	c.Elevation = math.Atan2(y, horizontal)
	if d > p.Reference {
		c.Gain *= p.Reference / d
	}
	if p.Limit > 0 && d > p.Reference {
		if d >= p.Limit {
			c.Gain = 0
		} else {
			t := min(1., 10*((p.Limit-d)/(p.Limit-p.Reference)))
			c.Gain *= t * t * (3 - 2*t)
		}
	}
	return c, nil
}

// Stereo renders equal-power left/right panning. The first block uses the
// requested gains directly. Subsequent blocks interpolate changes in gain.
// Front and rear at equal lateral angles have the same stereo image.
type Stereo struct {
	left, right float64
	primed      bool
}

// Channels returns the interleaved output width.
func (*Stereo) Channels() int { return 2 }

// Reset removes interpolation history.
func (s *Stereo) Reset() { *s = Stereo{} }

// Mix adds one mono input block to the stereo output.
func (s *Stereo) Mix(dst, mono []float32, c Cue) error {
	if len(dst)%2 != 0 || len(dst)/2 != len(mono) {
		return ErrBuffer
	}
	if !c.Valid() {
		return ErrCue
	}
	if len(mono) == 0 {
		return nil
	}
	lateral := math.Sin(c.Azimuth) * math.Cos(c.Elevation)
	left := c.Gain * math.Sqrt(.5*(1-lateral))
	right := c.Gain * math.Sqrt(.5*(1+lateral))
	if !s.primed {
		s.left, s.right, s.primed = left, right, true
	}
	dl, dr := (left-s.left)/float64(len(mono)), (right-s.right)/float64(len(mono))
	for i, v := range mono {
		t := float64(i + 1)
		dst[2*i] += v * float32(s.left+t*dl)
		dst[2*i+1] += v * float32(s.right+t*dr)
	}
	s.left, s.right = left, right
	return nil
}
