// Package cloth solves deformable nets in world metres. Keep the
// positions, previous positions and constraints on the caller's fixed clock.
package cloth

import (
	"math"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
)

type V = mgl32.Vec3
type Link struct {
	A, B              int
	Length, Stiffness float32
}
type Tether struct {
	Anchor, Point int
	Limit         float32
}
type Capsule struct {
	A, B   V
	Radius float32
}

// Advect integrates one free point. The two-sided pressure acts along
// the deformed normal. Drag is per second and independent of timestep.
func Advect(x, prev, normal, air, gravity V, dt, pressure, drag float32) V {
	if dt <= 0 {
		return x
	}
	v := x.Sub(prev).Mul(1 / dt)
	speed := max(-20, min(20, air.Sub(v).Dot(normal)))
	acceleration := gravity.Add(normal.Mul(pressure * speed * mgl32.Abs(speed)))
	return x.Add(v.Mul(dt / (1 + max(0, drag)*dt))).Add(acceleration.Mul(dt * dt))
}

var scratch = sync.Pool{New: func() any { return new(Solver) }}

// Project enforces distance constraints and one-sided tethers. Pinned
// points are kinematic. Each link names valid particle indices. Set gap
// below the shortest rest edge for particle self-contact or zero to skip.
func Project(pos []V, pinned []bool, links []Link, ties []Tether, obstacles []Capsule, gap float32, passes int) {
	if gap > 0 && len(pos) > smallNet {
		s := scratch.Get().(*Solver)
		s.Project(pos, pinned, links, ties, obstacles, nil, gap, passes)
		scratch.Put(s)
		return
	}
	var s Solver
	s.Project(pos, pinned, links, ties, obstacles, nil, gap, passes)
}

// Project includes vertex against triangle contacts on a triangulated
// surface. Pass nil faces for particle-only contact. Use a separate Solver
// for each concurrently simulated net. Zero value is ready for use.
func (s *Solver) Project(pos []V, pinned []bool, links []Link, ties []Tether, obstacles []Capsule, faces [][3]int, gap float32, passes int) {
	for pass := range passes {
		for k := range links {
			if pass%2 != 0 {
				k = len(links) - 1 - k
			}
			l := links[k]
			d := pos[l.B].Sub(pos[l.A])
			length := d.Len()
			if length < 1e-7 {
				continue
			}
			separate(pos, pinned, l.A, l.B, d.Mul((1-l.Length/length)*l.Stiffness))
		}
		if pass%2 == 0 {
			for _, t := range ties {
				if pinned[t.Point] {
					continue
				}
				base := pos[t.Anchor]
				d := pos[t.Point].Sub(base)
				if d.LenSqr() > t.Limit*t.Limit {
					pos[t.Point] = base.Add(d.Mul(t.Limit / d.Len()))
				}
			}
		}
		if gap > 0 && (pass == passes-1 || pass == passes/2-1) {
			s.contacts(pos, pinned, faces, gap)
		}
		for _, rod := range obstacles {
			rod.project(pos, pinned)
		}
	}
}

func separate(pos []V, pinned []bool, a, b int, delta V) {
	if !pinned[a] && !pinned[b] {
		delta = delta.Mul(.5)
	}
	if !pinned[a] {
		pos[a] = pos[a].Add(delta)
	}
	if !pinned[b] {
		pos[b] = pos[b].Sub(delta)
	}
}

func particle(pos []V, pinned []bool, i, j int, gap float32) {
	d := pos[j].Sub(pos[i])
	n := d.LenSqr()
	if n >= gap*gap {
		return
	}
	if n <= 1e-12 {
		separate(pos, pinned, i, j, V{0, 0, gap})
		return
	}
	separate(pos, pinned, i, j, d.Mul(1-gap/float32(math.Sqrt(float64(n)))))
}

func (c Capsule) project(pos []V, pinned []bool) {
	if c.Radius <= 0 {
		return
	}
	axis := c.B.Sub(c.A)
	inv := 1 / max(1e-10, axis.LenSqr())
	for i, x := range pos {
		if pinned[i] {
			continue
		}
		t := min(1, max(0, x.Sub(c.A).Dot(axis)*inv))
		center := c.A.Add(axis.Mul(t))
		d := x.Sub(center)
		if d.LenSqr() >= c.Radius*c.Radius {
			continue
		}
		if d.LenSqr() < 1e-12 {
			d = axis.Cross(V{1, 0, 0})
			if d.LenSqr() < 1e-12 {
				d = axis.Cross(V{0, 0, 1})
			}
			if d.LenSqr() < 1e-12 {
				d = V{0, 1, 0}
			}
		}
		pos[i] = center.Add(d.Mul(c.Radius / d.Len()))
	}
}
