package bake

import "math"

// Geometry helpers. Bake output must be the same bytes on every machine
// (rule W9), and Go may fuse a*b+c into one FMA instruction on some CPUs
// (arm64, ppc64, s390x) but not others. An explicit conversion rounds and
// so forbids the fusion: every product below goes through mul. Sqrt is
// correctly rounded everywhere.

type vec3 [3]float64

func mul(a, b float64) float64 { return float64(a * b) }

func (a vec3) add(b vec3) vec3 { return vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a vec3) sub(b vec3) vec3 { return vec3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a vec3) scale(s float64) vec3 {
	return vec3{mul(a[0], s), mul(a[1], s), mul(a[2], s)}
}

func (a vec3) dot(b vec3) float64 {
	return mul(a[0], b[0]) + mul(a[1], b[1]) + mul(a[2], b[2])
}

func (a vec3) cross(b vec3) vec3 {
	return vec3{
		mul(a[1], b[2]) - mul(a[2], b[1]),
		mul(a[2], b[0]) - mul(a[0], b[2]),
		mul(a[0], b[1]) - mul(a[1], b[0]),
	}
}

func (a vec3) length() float64 { return math.Sqrt(a.dot(a)) }

// normalize returns a scaled to unit length, or ok false when it is too
// short to have a direction.
func (a vec3) normalize() (vec3, bool) {
	l := a.length()
	if !(l > 1e-20) || math.IsInf(l, 0) {
		return vec3{}, false
	}
	return vec3{a[0] / l, a[1] / l, a[2] / l}, true
}

func v64(v [3]float32) vec3 { return vec3{float64(v[0]), float64(v[1]), float64(v[2])} }

func v32(v vec3) [3]float32 { return [3]float32{float32(v[0]), float32(v[1]), float32(v[2])} }

// anyPerpendicular returns a unit vector perpendicular to unit n.
func anyPerpendicular(n vec3) vec3 {
	axis := vec3{1, 0, 0}
	if math.Abs(n[0]) > 0.9 {
		axis = vec3{0, 1, 0}
	}
	t, _ := axis.sub(n.scale(n.dot(axis))).normalize()
	return t
}

// finite reports whether every component is a finite number.
func finite(v ...float32) bool {
	for _, f := range v {
		if f != f || f > math.MaxFloat32 || f < -math.MaxFloat32 {
			return false
		}
	}
	return true
}

// decompose splits a column-major affine matrix into translation, rotation
// (x, y, z, w) and scale. It reports whether the matrix had shear or a
// projective row, which TRS cannot hold.
func decompose(m [16]float64) (t vec3, r [4]float64, s vec3, exact bool) {
	t = vec3{m[12], m[13], m[14]}
	cols := [3]vec3{{m[0], m[1], m[2]}, {m[4], m[5], m[6]}, {m[8], m[9], m[10]}}
	for i := range cols {
		s[i] = cols[i].length()
	}
	if cols[0].cross(cols[1]).dot(cols[2]) < 0 {
		s[0] = -s[0]
	}
	var rm [3]vec3
	for i := range cols {
		if s[i] == 0 {
			return t, [4]float64{0, 0, 0, 1}, s, false
		}
		rm[i] = cols[i].scale(1 / s[i])
	}
	exact = m[3] == 0 && m[7] == 0 && m[11] == 0 && m[15] == 1 &&
		math.Abs(rm[0].dot(rm[1])) < 1e-4 && math.Abs(rm[0].dot(rm[2])) < 1e-4 && math.Abs(rm[1].dot(rm[2])) < 1e-4
	// Rotation matrix to quaternion; rm[c][r] is row r of column c.
	m00, m11, m22 := rm[0][0], rm[1][1], rm[2][2]
	switch tr := m00 + m11 + m22; {
	case tr > 0:
		q := math.Sqrt(tr+1) * 2
		r = [4]float64{(rm[1][2] - rm[2][1]) / q, (rm[2][0] - rm[0][2]) / q, (rm[0][1] - rm[1][0]) / q, q / 4}
	case m00 > m11 && m00 > m22:
		q := math.Sqrt(1+m00-m11-m22) * 2
		r = [4]float64{q / 4, (rm[1][0] + rm[0][1]) / q, (rm[2][0] + rm[0][2]) / q, (rm[1][2] - rm[2][1]) / q}
	case m11 > m22:
		q := math.Sqrt(1+m11-m00-m22) * 2
		r = [4]float64{(rm[1][0] + rm[0][1]) / q, q / 4, (rm[2][1] + rm[1][2]) / q, (rm[2][0] - rm[0][2]) / q}
	default:
		q := math.Sqrt(1+m22-m00-m11) * 2
		r = [4]float64{(rm[2][0] + rm[0][2]) / q, (rm[2][1] + rm[1][2]) / q, q / 4, (rm[0][1] - rm[1][0]) / q}
	}
	return t, r, s, exact
}
