package person

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// vec is a point or a direction, in the precision that shapes are made in.
type vec [3]float64

func (a vec) add(b vec) vec       { return vec{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a vec) sub(b vec) vec       { return vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a vec) mul(k float64) vec   { return vec{a[0] * k, a[1] * k, a[2] * k} }
func (a vec) dot(b vec) float64   { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a vec) len() float64        { return math.Sqrt(a.dot(a)) }
func (a vec) to32() mgl32.Vec3    { return mgl32.Vec3{float32(a[0]), float32(a[1]), float32(a[2])} }
func (a vec) mirrored() vec       { return vec{-a[0], a[1], a[2]} }
func from32(v mgl32.Vec3) vec     { return vec{float64(v[0]), float64(v[1]), float64(v[2])} }
func mix(a, b, t float64) float64 { return a + (b-a)*t }
func (a vec) cross(b vec) vec {
	return vec{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func (a vec) unit() vec {
	if l := a.len(); l > 0 {
		return a.mul(1 / l)
	}
	return vec{0, 1, 0}
}

func clamp01(x float64) float64 { return min(max(x, 0), 1) }

// step rises smoothly from 0 at a to 1 at b.
func step(a, b, x float64) float64 {
	t := clamp01((x - a) / (b - a))
	return t * t * (3 - 2*t)
}

// solid is the distance to a shape, negative inside.
type solid func(vec) float64

// ball is an ellipsoid; its distance is close near the surface only.
func ball(at, r vec) solid {
	return func(p vec) float64 {
		d := p.sub(at)
		q := vec{d[0] / r[0], d[1] / r[1], d[2] / r[2]}
		g := vec{q[0] / r[0], q[1] / r[1], q[2] / r[2]}
		k, l := q.len(), g.len()
		if l < 1e-9 {
			return -min(r[0], r[1], r[2])
		}
		return k * (k - 1) / l
	}
}

// bone is a line of thickness ra at a, rb at b.
func bone(a, b vec, ra, rb float64) solid {
	ab := b.sub(a)
	l := ab.dot(ab)
	return func(p vec) float64 {
		t := clamp01(p.sub(a).dot(ab) / l)
		return p.sub(a.add(ab.mul(t))).len() - mix(ra, rb, t)
	}
}

// ring lies around an axis through at.
func ring(at, axis vec, r, thick float64) solid {
	return func(p vec) float64 {
		d := p.sub(at)
		up := d.dot(axis)
		return math.Hypot(d.sub(axis.mul(up)).len()-r, up) - thick
	}
}

// blend joins shapes with a fillet of about k metres.
func blend(k float64, s ...solid) solid {
	return func(p vec) float64 {
		d := s[0](p)
		for _, f := range s[1:] {
			e := f(p)
			h := max(k-math.Abs(d-e), 0) / k
			d = min(d, e) - h*h*k/4
		}
		return d
	}
}

// carve takes a shape out of another.
func carve(k float64, from, what solid) solid {
	in := blend(k, func(p vec) float64 { return -from(p) }, what)
	return func(p vec) float64 { return -in(p) }
}

// above keeps what is over a height.
func above(y, k float64, s solid) solid {
	return carve(k, s, func(p vec) float64 { return p[1] - y })
}

// both is a shape and its mirror image on the other side.
func both(s solid) solid {
	return func(p vec) float64 { return min(s(p), s(p.mirrored())) }
}

func (s solid) normal(p vec) vec {
	const e = 5e-4
	return vec{
		s(vec{p[0] + e, p[1], p[2]}) - s(vec{p[0] - e, p[1], p[2]}),
		s(vec{p[0], p[1] + e, p[2]}) - s(vec{p[0], p[1] - e, p[2]}),
		s(vec{p[0], p[1], p[2] + e}) - s(vec{p[0], p[1], p[2] - e}),
	}.unit()
}

// surface is triangles with normals, outside counter-clockwise.
type surface struct {
	at, normal []vec
	faces      [][3]uint32
}

// skinOf lays a net over a solid within a box: one vertex in each cell of
// side h that the surface passes through.
func skinOf(s solid, lo, hi vec, h float64) surface {
	var n [3]int
	for i := range n {
		n[i] = int(math.Ceil((hi[i]-lo[i])/h)) + 2
	}
	corner := func(x, y, z int) vec {
		return vec{lo[0] + float64(x)*h, lo[1] + float64(y)*h, lo[2] + float64(z)*h}
	}
	index := func(x, y, z int) int { return (z*n[1]+y)*n[0] + x }
	d := make([]float64, n[0]*n[1]*n[2])
	const block = 4 // no surface passes a block whose middle is far from it
	for z := 0; z < n[2]; z += block {
		for y := 0; y < n[1]; y += block {
			for x := 0; x < n[0]; x += block {
				mid := s(corner(x, y, z).add(vec{1.5 * h, 1.5 * h, 1.5 * h}))
				for k := range block * block * block {
					a, b, c := x+k%block, y+k/block%block, z+k/block/block
					if a >= n[0] || b >= n[1] || c >= n[2] {
						continue
					}
					if math.Abs(mid) > 6*h {
						d[index(a, b, c)] = mid
					} else {
						d[index(a, b, c)] = s(corner(a, b, c))
					}
				}
			}
		}
	}
	var out surface
	cell := make([]uint32, len(d)) // from 1
	for z := range n[2] - 1 {
		for y := range n[1] - 1 {
			for x := range n[0] - 1 {
				var sum vec
				crossed := 0.0
				for e := range 12 { // the edges of the cell
					axis, u, v := e/4, e&1, e>>1&1
					a := [3]int{x, y, z}
					a[(axis+1)%3] += u
					a[(axis+2)%3] += v
					b := a
					b[axis]++
					da, db := d[index(a[0], a[1], a[2])], d[index(b[0], b[1], b[2])]
					if (da < 0) == (db < 0) {
						continue
					}
					pa, pb := corner(a[0], a[1], a[2]), corner(b[0], b[1], b[2])
					sum = sum.add(pa.add(pb.sub(pa).mul(da / (da - db))))
					crossed++
				}
				if crossed == 0 {
					continue
				}
				p := sum.mul(1 / crossed)
				for range 3 { // the mean of the crossings is a little inside
					p = p.sub(s.normal(p).mul(s(p) * .8))
				}
				out.at, out.normal = append(out.at, p), append(out.normal, s.normal(p))
				cell[index(x, y, z)] = uint32(len(out.at))
			}
		}
	}
	// Four cells meet at each edge that the surface crosses.
	for z := 1; z < n[2]-1; z++ {
		for y := 1; y < n[1]-1; y++ {
			for x := 1; x < n[0]-1; x++ {
				for axis := range 3 {
					b := [3]int{x, y, z}
					b[axis]++
					da, db := d[index(x, y, z)], d[index(b[0], b[1], b[2])]
					if (da < 0) == (db < 0) {
						continue
					}
					at := func(u, v int) uint32 {
						c := [3]int{x, y, z}
						c[(axis+1)%3] -= u
						c[(axis+2)%3] -= v
						return cell[index(c[0], c[1], c[2])] - 1
					}
					q := [4]uint32{at(1, 1), at(0, 1), at(0, 0), at(1, 0)}
					if da >= 0 {
						q[1], q[3] = q[3], q[1]
					}
					out.faces = append(out.faces, [3]uint32{q[0], q[1], q[2]}, [3]uint32{q[0], q[2], q[3]})
				}
			}
		}
	}
	return out
}
