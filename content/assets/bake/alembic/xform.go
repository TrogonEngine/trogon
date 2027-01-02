package alembic

import (
	"math"
	"sort"
)

// Matrix is a transform, column after column, for column vectors.
type Matrix [16]float64

// Identity leaves everything where it is.
var Identity = Matrix{0: 1, 5: 1, 10: 1, 15: 1}

// Products are converted so that no CPU fuses them with a sum, and a bake
// gives the same bytes everywhere.

// Mul returns a times b: b applies first.
func (a *Matrix) Mul(b *Matrix) (out Matrix) {
	for c := range 4 {
		for r := range 4 {
			var sum float64
			for k := range 4 {
				sum += float64(a[4*k+r] * b[4*c+k])
			}
			out[4*c+r] = sum
		}
	}
	return out
}

// Xform is the transform of an "AbcGeom_Xform" object: steps such as a move
// and a turn, with their numbers over time.
type Xform struct {
	ops      []byte
	vals     *Property // nil: it does nothing
	Inherits bool      // it adds to the parent's
}

// Xform reads the transform of an object that is one, or nil.
func (o *Object) Xform() (*Xform, error) {
	x := &Xform{Inherits: true}
	set := o.Property(".xform")
	if set == nil {
		return nil, nil
	}
	if p := set.Child(".inherits"); p != nil && p.Samples > 0 {
		b, err := p.Bytes(0)
		if err != nil {
			return nil, err
		}
		x.Inherits = len(b) == 0 || b[0] != 0
	}
	ops, vals := set.Child(".ops"), set.Child(".vals")
	if ops == nil || vals == nil || ops.Samples == 0 || vals.Samples == 0 {
		return x, nil
	}
	var err error
	if x.ops, err = ops.Bytes(0); err != nil {
		return nil, err
	}
	x.vals = vals
	_, err = x.At(vals.Sampling.At(0))
	return x, err
}

// Times is the property that animates it, or nil.
func (x *Xform) Times() *Property {
	if x.vals == nil || x.vals.Constant() {
		return nil
	}
	return x.vals
}

// Channels of each operation: scale, translate, rotate about an axis,
// matrix, and rotate about X, Y and Z.
var opChannels = [...]int{3, 3, 4, 16, 1, 1, 1}

// At is the matrix at a time in seconds. Between two samples the numbers of
// the steps are blended, as Alembic's own viewers do.
func (x *Xform) At(seconds float64) (Matrix, error) {
	out := Identity
	if x.vals == nil {
		return out, nil
	}
	i, share := x.vals.Around(seconds)
	v, err := x.vals.Doubles(i)
	if err != nil {
		return out, err
	}
	if share > 0 {
		next, err := x.vals.Doubles(i + 1)
		if err != nil {
			return out, err
		}
		if len(next) != len(v) {
			return out, corrupt("%q changes its size", x.vals.path)
		}
		for k := range v {
			v[k] += float64((next[k] - v[k]) * share)
		}
	}
	for _, op := range x.ops {
		kind := int(op >> 4)
		if kind >= len(opChannels) || len(v) < opChannels[kind] {
			return out, corrupt("%q: operation %d with %d numbers left", x.vals.path, kind, len(v))
		}
		n := opChannels[kind]
		m := Identity
		switch kind {
		case 0:
			m[0], m[5], m[10] = v[0], v[1], v[2]
		case 1:
			m[12], m[13], m[14] = v[0], v[1], v[2]
		case 2:
			m = turn([3]float64(v[:3]), v[3])
		case 3:
			// Row after row for row vectors is the same order.
			m = Matrix(v[:16])
		default:
			var axis [3]float64
			axis[kind-4] = 1
			m = turn(axis, v[0])
		}
		out = out.Mul(&m)
		v = v[n:]
	}
	for _, f := range out {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return out, corrupt("%q is not finite", x.vals.path)
		}
	}
	return out, nil
}

// turn rotates about an axis by degrees.
func turn(axis [3]float64, degrees float64) Matrix {
	size := math.Sqrt(float64(axis[0]*axis[0]) + float64(axis[1]*axis[1]) + float64(axis[2]*axis[2]))
	if !(size > 0) {
		return Identity
	}
	x, y, z := axis[0]/size, axis[1]/size, axis[2]/size
	s, c := math.Sincos(degrees * (math.Pi / 180))
	t := 1 - c
	xs, ys, zs := float64(x*s), float64(y*s), float64(z*s)
	xt, yt, zt := float64(x*t), float64(y*t), float64(z*t)
	return Matrix{
		float64(xt*x) + c, float64(xt*y) + zs, float64(xt*z) - ys, 0,
		float64(xt*y) - zs, float64(yt*y) + c, float64(yt*z) + xs, 0,
		float64(xt*z) + ys, float64(yt*z) - xs, float64(zt*z) + c, 0,
		0, 0, 0, 1,
	}
}

// Around finds the sample at or before a time, and the share of the next
// one.
func (p *Property) Around(seconds float64) (i int, share float64) {
	n := p.Samples
	if n <= 1 {
		return 0, 0
	}
	const near = 1e-6 // seconds: writers round their times
	i = sort.Search(n, func(i int) bool { return p.Sampling.At(i) > seconds+near }) - 1
	if i < 0 {
		return 0, 0
	}
	if i >= n-1 {
		return n - 1, 0
	}
	a, b := p.Sampling.At(i), p.Sampling.At(i+1)
	if !(b > a) || seconds-a < near {
		return i, 0
	}
	return i, min((seconds-a)/(b-a), 1)
}

// Hidden reports whether an object says that it and all below it are not
// drawn, from its first sample on.
func (o *Object) Hidden() bool {
	p := o.Property("visible")
	if p == nil || p.Samples == 0 || p.Type != Int8 {
		return false
	}
	b, err := p.Bytes(0)
	return err == nil && len(b) == 1 && b[0] == 0
}
