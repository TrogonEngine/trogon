package gi

import "math"

// vec3 is a 3D vector or an RGB colour.
type vec3 = [3]float32

func add(a, b vec3) vec3 { return vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

func sub(a, b vec3) vec3 { return vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func mul(a, b vec3) vec3 { return vec3{a[0] * b[0], a[1] * b[1], a[2] * b[2]} }

func scale(a vec3, s float32) vec3 { return vec3{a[0] * s, a[1] * s, a[2] * s} }

// madd returns a + b*s.
func madd(a, b vec3, s float32) vec3 {
	return vec3{a[0] + b[0]*s, a[1] + b[1]*s, a[2] + b[2]*s}
}

func dot(a, b vec3) float32 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func cross(a, b vec3) vec3 {
	return vec3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

func length(a vec3) float32 { return float32(math.Sqrt(float64(dot(a, a)))) }

// normalize returns a scaled to unit length, or zero when a is zero.
func normalize(a vec3) vec3 {
	l := length(a)
	if l == 0 {
		return vec3{}
	}
	return scale(a, 1/l)
}

func vmin(a, b vec3) vec3 { return vec3{min(a[0], b[0]), min(a[1], b[1]), min(a[2], b[2])} }

func vmax(a, b vec3) vec3 { return vec3{max(a[0], b[0]), max(a[1], b[1]), max(a[2], b[2])} }

func maxComp(a vec3) float32 { return max(a[0], a[1], a[2]) }

// basis returns two unit vectors that make an orthonormal basis with unit
// vector n (Duff et al., "Building an Orthonormal Basis, Revisited", 2017).
func basis(n vec3) (t, b vec3) {
	s := float32(1)
	if n[2] < 0 {
		s = -1
	}
	a := -1 / (s + n[2])
	c := n[0] * n[1] * a
	t = vec3{1 + s*n[0]*n[0]*a, s * c, -s * n[0]}
	b = vec3{c, s + n[1]*n[1]*a, -n[1]}
	return t, b
}

func sqrt32(x float32) float32 { return float32(math.Sqrt(float64(x))) }

func sincos32(x float32) (float32, float32) {
	s, c := math.Sincos(float64(x))
	return float32(s), float32(c)
}
