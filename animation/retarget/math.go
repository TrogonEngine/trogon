package retarget

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

var up = mgl32.Vec3{0, 1, 0}

func finite(v ...float32) bool {
	for _, f := range v {
		if f-f != 0 {
			return false
		}
	}
	return true
}
func position(m *mgl32.Mat4) mgl32.Vec3 { return mgl32.Vec3{m[12], m[13], m[14]} }
func flat(v mgl32.Vec3) mgl32.Vec3      { return mgl32.Vec3{v[0], 0, v[2]} }
func apply(m *mgl32.Mat4, v mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{
		m[0]*v[0] + m[4]*v[1] + m[8]*v[2] + m[12],
		m[1]*v[0] + m[5]*v[1] + m[9]*v[2] + m[13],
		m[2]*v[0] + m[6]*v[1] + m[10]*v[2] + m[14],
	}
}

// rotation strips scale. It fails on mirrored, collapsed or non-finite axes.
func rotation(m *mgl32.Mat4) (mgl32.Quat, bool) {
	x, y, z := mgl32.Vec3{m[0], m[1], m[2]}, mgl32.Vec3{m[4], m[5], m[6]}, mgl32.Vec3{m[8], m[9], m[10]}
	lx, ly, lz := x.Len(), y.Len(), z.Len()
	if !(lx > 1e-12 && ly > 1e-12 && lz > 1e-12) || !finite(lx, ly, lz) {
		return mgl32.Quat{}, false
	}
	x, y = x.Mul(1/lx), y.Mul(1/ly)
	y = y.Sub(x.Mul(x.Dot(y)))
	if ly = y.Len(); ly < 1e-4 {
		return mgl32.Quat{}, false
	}
	y = y.Mul(1 / ly)
	w := x.Cross(y)
	if w.Dot(z) <= 0 {
		return mgl32.Quat{}, false
	}
	return mgl32.Mat4ToQuat(mgl32.Mat4{x[0], x[1], x[2], 0, y[0], y[1], y[2], 0, w[0], w[1], w[2], 0, 0, 0, 0, 1}), true
}

// mul is a.Mul(b) without the vector temporaries.
func mul(a, b mgl32.Quat) mgl32.Quat {
	return mgl32.Quat{
		W: a.W*b.W - a.V[0]*b.V[0] - a.V[1]*b.V[1] - a.V[2]*b.V[2],
		V: mgl32.Vec3{
			a.W*b.V[0] + a.V[0]*b.W + a.V[1]*b.V[2] - a.V[2]*b.V[1],
			a.W*b.V[1] + a.V[1]*b.W + a.V[2]*b.V[0] - a.V[0]*b.V[2],
			a.W*b.V[2] + a.V[2]*b.W + a.V[0]*b.V[1] - a.V[1]*b.V[0],
		},
	}
}

func compose(q mgl32.Quat, scale, pos mgl32.Vec3) mgl32.Mat4 {
	m := q.Mat4()
	for j := range 3 {
		for i := range 3 {
			m[4*j+i] *= scale[j]
		}
		m[12+j] = pos[j]
	}
	return m
}

// between is the shortest rotation taking direction a to b. Zero vectors give
// the identity.
func between(a, b mgl32.Vec3) mgl32.Quat {
	l := float32(math.Sqrt(float64(a.Dot(a)) * float64(b.Dot(b))))
	if !(l > 0) {
		return mgl32.QuatIdent()
	}
	w := l + a.Dot(b)
	if w < 1e-6*l {
		axis := a.Cross(mgl32.Vec3{1, 0, 0})
		if math.Abs(float64(a[0])) > .6*float64(a.Len()) {
			axis = a.Cross(mgl32.Vec3{0, 1, 0})
		}
		return mgl32.Quat{V: axis.Normalize()}
	}
	return mgl32.Quat{W: w, V: a.Cross(b)}.Normalize()
}

// twist is the part of q that turns about the unit vector axis.
func twist(q mgl32.Quat, axis mgl32.Vec3) mgl32.Quat {
	t := mgl32.Quat{W: q.W, V: axis.Mul(q.V.Dot(axis))}
	if t.Len() < 1e-6 {
		return mgl32.QuatIdent()
	}
	return t.Normalize()
}

// angle between two unit rotations in radians. Unlike an arc cosine it
// resolves angles near zero.
func angle(a, b mgl32.Quat) float32 {
	d := a.Conjugate().Mul(b)
	return float32(2 * math.Atan2(float64(d.V.Len()), math.Abs(float64(d.W))))
}
