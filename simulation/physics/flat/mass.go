//god3:sim

package flat

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

const (
	// minMass and maxMass bound a body's mass, in kg.
	minMass = 1e-6
	maxMass = 1e12
)

// Mass is how a shape resists being moved and turned.
type Mass struct {
	Mass float32 // kg
	// Inertia is the moment of inertia about Center, in kg·m².
	Inertia float32
	Center  mgl32.Vec2 // the centre of mass, in the shape's own space
}

// Mass returns the mass of a shape of uniform density, in kg/m². It fails
// for a shape that has no area.
func (s Shape) Mass(density float32) (Mass, error) {
	if err := s.checkSolid(); err != nil {
		return Mass{}, err
	}
	if !(density > 0 && density <= maxMass) {
		return Mass{}, fmt.Errorf("flat: density %v is not over 0 and up to %v", density, float32(maxMass))
	}
	return s.weigh(float64(density), 0).narrow(), nil
}

// weight is a Mass as the solver uses it.
type weight struct {
	mass, inertia float64
	center        vec
}

func (w weight) narrow() Mass {
	return Mass{Mass: float32(w.mass), Inertia: float32(w.inertia), Center: w.center.narrow()}
}

// weigh returns the mass of a valid shape of the given density, or of the
// given mass when that is not 0.
func (s *Shape) weigh(density, mass float64) weight {
	area, w := s.area()
	if mass == 0 {
		mass = float64(density * area)
	}
	return weight{mass: mass, inertia: float64(w.inertia/area) * mass, center: w.center}
}

// area returns a valid shape's area, and its inertia and centre at a
// density of 1.
func (s *Shape) area() (float64, weight) {
	r := float64(s.radius)
	rr := float64(r * r)
	switch s.kind {
	case kindCircle:
		a := math.Pi * rr
		return a, weight{inertia: a * rr / 2, center: wide(s.v[0])}
	case kindCapsule:
		p, q := wide(s.v[0]), wide(s.v[1])
		l := length(sub(q, p))
		caps, box := float64(math.Pi*rr), float64(2*r*l)
		// A half disc's centre is 4r/3π from its straight side.
		h := float64(l / 2)
		i := float64(caps*(float64(rr/2)+float64(h*h)+float64(2*h*(4*r/(3*math.Pi))))) +
			float64(box*(float64(4*rr)+float64(l*l))/12)
		return caps + box, weight{inertia: i, center: scale(add(p, q), 0.5)}
	}
	// Triangles around the first point, so that a shape far from its
	// origin loses no digits.
	o := wide(s.v[0])
	area, first, second := 0.0, vec{}, 0.0
	for i := 1; i < int(s.n)-1; i++ {
		e, f := sub(wide(s.v[i]), o), sub(wide(s.v[i+1]), o)
		a := float64(cross(e, f) / 2)
		area += a
		first = madd(first, add(e, f), a/3)
		second += float64(a / 6 * (dot(e, e) + dot(e, f) + dot(f, f)))
	}
	c := scale(first, 1/area)
	return area, weight{inertia: second - float64(area*dot(c, c)), center: add(o, c)}
}

// thin returns the distance from the centre of mass to the nearest side,
// and reach that to the farthest point.
func (h *hull) thin(center vec) (least, reach float64) {
	least = h.r
	if h.n > 2 {
		least = math.Inf(1)
		for i := range h.n {
			least = min(least, dot(h.m[i], sub(h.v[i], center)))
		}
	}
	for i := range h.n {
		reach = max(reach, length(sub(h.v[i], center)))
	}
	return least, reach + h.r
}

// spun is the rotation by a small angle: at most a few turns. Unlike
// [rotate] it is written out, so that no build fuses its products, and it
// does not snap, so that a slow turn is not lost.
func spun(a float64) rotation {
	k := math.Round(a * (2 / math.Pi))
	const hi, lo = 1.57079632673412561417e+00, 6.07710050650619224932e-11
	x := (a - float64(k*hi)) - float64(k*lo)
	z := float64(x * x)
	p := 1.58962301576546568060e-10
	for _, c := range [5]float64{-2.50507477628578072866e-8, 2.75573136213857245213e-6, -1.98412698295895385996e-4,
		8.33333333332211858878e-3, -1.66666666666666307295e-1} {
		p = float64(p*z) + c
	}
	s := x + float64(float64(x*z)*p)
	q := -1.13585365213876817300e-11
	for _, c := range [5]float64{2.08757008419747316778e-9, -2.75573141792967388112e-7, 2.48015872888517045348e-5,
		-1.38888888888730564116e-3, 4.16666666666665929218e-2} {
		q = float64(q*z) + c
	}
	c := 1 - float64(z/2) + float64(float64(z*z)*q)
	switch int(k) & 3 {
	case 1:
		s, c = c, -s
	case 2:
		s, c = -s, -c
	case 3:
		s, c = -c, s
	}
	return rotation{c, s}
}

// back is the inverse of apply.
func (r rotation) back(v vec) vec { return rotation{r.c, -r.s}.apply(v) }

// spin returns the velocity of the point at r of something that turns at w.
func spin(w float64, r vec) vec { return vec{-float64(w * r[1]), float64(w * r[0])} }
