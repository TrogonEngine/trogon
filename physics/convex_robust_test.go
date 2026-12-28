package physics

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

// bevelled is the corners of a box whose edges are cut by e, turned by q
// about its centre.
func bevelled(center vec3, q quat, half vec3, e float32) (pts []vec3) {
	for k := range 8 {
		for a := range 3 {
			var v vec3
			for i := range 3 {
				v[i] = half[i] - e
				if i == a {
					v[i] = half[i]
				}
				if k>>i&1 == 0 {
					v[i] = -v[i]
				}
			}
			pts = append(pts, add(center, rotate(q, v)))
		}
	}
	return pts
}

// barrel is the corners of a cylinder of n sides about the Y axis, turned
// by q.
func barrel(n int, r, h float32, q quat) (pts []vec3) {
	for i := range n {
		s, c := math.Sincos(2 * math.Pi * float64(i) / float64(n))
		pts = append(pts, rotate(q, vec3{r * float32(c), h / 2, r * float32(s)}), rotate(q, vec3{r * float32(c), -h / 2, r * float32(s)}))
	}
	return pts
}

// The corners of a small bevel are nearly on one plane, but for rounding:
// the hull closes all the same.
func TestHullOfBevelledBoxes(t *testing.T) {
	r := rand.New(rand.NewPCG(77, 5))
	for _, e := range []float32{.01, .003, .002, .001, 3e-4} {
		for range 300 {
			pts := bevelled(vec3{}, randomQuat(r), vec3{.5, .4, .6}, e)
			c, err := convexOf(pts)
			if err != nil {
				t.Fatalf("bevel %v: %v", e, err)
			}
			checkHull(t, c, pts)
			if len(c.verts) != 24 || len(c.faces) > maxHullFaces {
				t.Fatalf("bevel %v: %d corners, %d faces", e, len(c.verts), len(c.faces))
			}
			if v := c.mass.volume; abs(v-.96) > .1*e*20 {
				t.Fatalf("bevel %v: volume %v", e, v)
			}
		}
	}
}

// Every crate of a mesh gets a part.
func TestDecomposeKeepsBevelledCrates(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for range 50 {
		var pts []vec3
		var idx []uint32
		var at []vec3
		for b := range 8 {
			at = append(at, vec3{float32(b%4) * 3, 0, float32(b/4) * 3})
			n := uint32(len(pts))
			pts = append(pts, bevelled(at[b], randomQuat(r), vec3{.5, .4, .6}, .003)...)
			// The faces, the edges and the corners: corner k, side a.
			at := func(k, a int) uint32 { return n + uint32(3*k+a) }
			for a := range 3 {
				b, c := (a+1)%3, (a+2)%3
				for _, q := range [6][4]uint32{
					{at(0, a), at(1<<b, a), at(1<<b|1<<c, a), at(1<<c, a)},
					{at(1<<a, a), at(1<<a|1<<b, a), at(7, a), at(1<<a|1<<c, a)},
					{at(0, b), at(1<<a, b), at(1<<a, c), at(0, c)},
					{at(1<<b, b), at(1<<a|1<<b, b), at(1<<a|1<<b, c), at(1<<b, c)},
					{at(1<<c, b), at(1<<a|1<<c, b), at(1<<a|1<<c, c), at(1<<c, c)},
					{at(1<<b|1<<c, b), at(7, b), at(7, c), at(1<<b|1<<c, c)},
				} {
					idx = append(idx, q[0], q[1], q[2], q[0], q[2], q[3])
				}
			}
			for k := range 8 {
				idx = append(idx, at(k, 0), at(k, 1), at(k, 2))
			}
		}
		parts, err := piecesOf(pts, idx)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range at {
			found := false
			for _, c := range parts {
				s := shape{cvx: c, center: c.mass.shift, rot: ident()}
				found = found || s.distance(p, p, 0).dist < 0
			}
			if !found {
				t.Fatalf("no part at the crate at %v", p)
			}
		}
	}
}

// A solid is accepted however it is turned, and its flat faces have one
// normal each.
func TestConvexHullOfTurnedSolids(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 9))
	for _, n := range []int{6, 12, 14, 24, 32} {
		for i := range 200 {
			q := randomQuat(r)
			switch i {
			case 0:
				q = ident()
			case 1:
				q = mgl32.QuatRotate(math.Pi/2, vec3{0, 0, 1})
			}
			pts := barrel(n, .2+r.Float32(), .5+2*r.Float32(), q)
			h, err := NewConvexHull(pts)
			if err != nil {
				t.Fatalf("%d sides turned by %v: %v", n, q, err)
			}
			if len(h.points) != 2*n || len(h.faces) != 4*n-4 || len(h.segments) != 3*n {
				t.Fatalf("%d sides: %d corners, %d faces, %d edges", n, len(h.points), len(h.faces), len(h.segments))
			}
			for _, f := range h.faces {
				for _, p := range pts {
					if dot(f.normal, sub(p, h.points[f.a])) > 1e-5 {
						t.Fatalf("%d sides: a corner is out of a face", n)
					}
				}
			}
		}
	}
	for range 300 { // a plank
		if _, err := NewConvexHull(bevelled(vec3{}, randomQuat(r), vec3{1, .05, .15}, .004)); err != nil {
			t.Fatal(err)
		}
	}
}
