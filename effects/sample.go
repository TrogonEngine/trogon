package effects

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// vec3 keeps long lives and large speeds exact until the last conversion.
type vec3 [3]float64

func vec(v mgl32.Vec3) vec3 { return vec3{float64(v[0]), float64(v[1]), float64(v[2])} }

func (v vec3) f32() mgl32.Vec3 { return mgl32.Vec3{float32(v[0]), float32(v[1]), float32(v[2])} }
func (v vec3) add(w vec3) vec3 { return vec3{v[0] + w[0], v[1] + w[1], v[2] + w[2]} }
func (v vec3) mul(s float64) vec3 {
	return vec3{v[0] * s, v[1] * s, v[2] * s}
}
func (v vec3) len() float64 { return math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2]) }

// tilt returns a direction uniform over the cap of half angle around unit v.
func (v vec3) tilt(half float64, r *rng) vec3 {
	if half == 0 {
		return v
	}
	z := 1 - r.unit()*(1-math.Cos(half))
	sin, cos := math.Sincos(2 * math.Pi * r.unit())
	ring := math.Sqrt(max(0, 1-z*z))
	// Orthonormal basis around v (Duff et al. 2017).
	sign := math.Copysign(1, v[2])
	a := -1 / (sign + v[2])
	b := v[0] * v[1] * a
	x := vec3{1 + sign*v[0]*v[0]*a, sign * b, -sign * v[0]}
	y := vec3{b, sign + v[1]*v[1]*a, -v[1]}
	return x.mul(ring * cos).add(y.mul(ring * sin)).add(v.mul(z))
}

// rng is SplitMix64. Each particle owns one, seeded by its identity.
type rng uint64

func mix(x uint64) uint64 {
	x = (x ^ x>>30) * 0xbf58476d1ce4e5b9
	x = (x ^ x>>27) * 0x94d049bb133111eb
	return x ^ x>>31
}

func seed(id uint32, cycle uint64, stream, index uint32) rng {
	return rng(mix(mix(uint64(id)<<32|uint64(stream))+cycle*0x9e3779b97f4a7c15) + uint64(index)*0xd1342543de82ef95)
}

// unit returns a number in [0, 1).
func (r *rng) unit() float64 {
	*r += 0x9e3779b97f4a7c15
	return float64(mix(uint64(*r))>>11) / (1 << 53)
}

func (r *rng) signed() float64 { return 2*r.unit() - 1 }

func (v vec3) cross(w vec3) vec3 {
	return vec3{v[1]*w[2] - v[2]*w[1], v[2]*w[0] - v[0]*w[2], v[0]*w[1] - v[1]*w[0]}
}

// turn rotates v by angle around unit axis.
func (v vec3) turn(axis vec3, angle float64) vec3 {
	sin, cos := math.Sincos(angle)
	along := axis[0]*v[0] + axis[1]*v[1] + axis[2]*v[2]
	return v.mul(cos).add(axis.cross(v).mul(sin)).add(axis.mul(along * (1 - cos)))
}

// fan is tilt in the XY plane.
func (v vec3) fan(half float64, r *rng) vec3 {
	return v.turn(vec3{0, 0, 1}, half*r.signed())
}

func (s Shape) born(r *rng, flat bool) (pos, out vec3) {
	if flat {
		return s.sampleFlat(r)
	}
	return s.sample(r)
}

// sampleFlat is sample in the XY plane: a Sphere or Disc is a circle, a Box a
// rectangle and a Cone a line whose directions fan out from +Y.
func (s Shape) sampleFlat(r *rng) (pos, out vec3) {
	hollow, radius := float64(s.Hollow), float64(s.Radius)
	switch s.Kind {
	case Box:
		pos = vec3{float64(s.Half[0]) * r.signed(), float64(s.Half[1]) * r.signed()}
		if n := pos.len(); n > 0 {
			return pos, pos.mul(1 / n)
		}
	case Cone:
		d := r.signed()
		d = math.Copysign(hollow, d) + (1-hollow)*d
		sin, cos := math.Sincos(float64(s.Angle) * d)
		return vec3{radius * d, 0, 0}, vec3{sin, cos, 0}
	case Sphere, Disc:
		sin, cos := math.Sincos(2 * math.Pi * r.unit())
		out = vec3{cos, sin, 0}
		return out.mul(radius * math.Sqrt(hollow*hollow+(1-hollow*hollow)*r.unit())), out
	}
	return pos, vec3{0, 1, 0}.fan(math.Pi, r)
}

// sample returns a birth position and the outward direction there.
func (s Shape) sample(r *rng) (pos, out vec3) {
	up := vec3{0, 1, 0}
	hollow, radius := float64(s.Hollow), float64(s.Radius)
	switch s.Kind {
	case Sphere:
		out = up.tilt(math.Pi, r)
		inner := hollow * hollow * hollow
		return out.mul(radius * math.Cbrt(inner+(1-inner)*r.unit())), out
	case Box:
		for j := range pos {
			pos[j] = float64(s.Half[j]) * r.signed()
		}
		if n := pos.len(); n > 0 {
			return pos, pos.mul(1 / n)
		}
		return pos, up.tilt(math.Pi, r)
	case Disc, Cone:
		sin, cos := math.Sincos(2 * math.Pi * r.unit())
		d := math.Sqrt(hollow*hollow + (1-hollow*hollow)*r.unit())
		rim := vec3{cos, 0, sin}
		if s.Kind == Disc {
			return rim.mul(radius * d), rim
		}
		open, rise := math.Sincos(float64(s.Angle) * d)
		return rim.mul(radius * d), rim.mul(open).add(up.mul(rise))
	}
	return vec3{}, up.tilt(math.Pi, r)
}

func ease(u, from, to float32, smooth bool) float32 {
	f := (u - from) / (to - from)
	if smooth {
		f *= f * (3 - 2*f)
	}
	return f
}

func sizeAt(keys []SizeKey, u float32) float32 {
	if len(keys) == 0 {
		return 1
	}
	for i := len(keys) - 1; i >= 0; i-- {
		k := keys[i]
		if u < k.At {
			continue
		}
		if i == len(keys)-1 {
			return k.Scale
		}
		next := keys[i+1]
		return k.Scale + (next.Scale-k.Scale)*ease(u, k.At, next.At, k.Smooth)
	}
	return keys[0].Scale
}

func colorAt(keys []ColorKey, u float32) mgl32.Vec4 {
	if len(keys) == 0 {
		return mgl32.Vec4{1, 1, 1, 1}
	}
	for i := len(keys) - 1; i >= 0; i-- {
		k := keys[i]
		if u < k.At {
			continue
		}
		if i == len(keys)-1 {
			return k.Color
		}
		next := keys[i+1]
		return k.Color.Add(next.Color.Sub(k.Color).Mul(ease(u, k.At, next.At, k.Smooth)))
	}
	return keys[0].Color
}
