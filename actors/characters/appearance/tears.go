package appearance

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// WetEye meshes share the origin, radius and +Z gaze of BuildEye.
// At full closure the film and meniscus have no triangles.
type WetEye struct {
	Film, Meniscus, Lids gfx.MeshData
}

// eyeFront is the axial position of the cornea or sclera at unit radius.
func eyeFront(x, y float64) float64 {
	r2 := x*x + y*y
	if r2 < .25 {
		return math.Sqrt(.75) + math.Sqrt(.66*.66-r2) - math.Sqrt(.66*.66-.25)
	}
	return math.Sqrt(max(0, 1-r2))
}

// BuildWetEye fits a tear layer and curved tear reservoirs between two
// moving eyelids. Use the tears, meniscus and skin entries of FacialMaterials.
// Blink goes from zero (open) to one (closed). Radius is in metres.
func BuildWetEye(radius float32, segments int, blink float32) (WetEye, error) {
	if !(radius >= 1e-5 && radius <= 1 && segments >= 12 && segments <= 256 && blink >= 0 && blink <= 1) {
		return WetEye{}, fmt.Errorf("appearance: invalid tear radius, segments or blink")
	}
	part := func(name string) gfx.MeshData { return gfx.MeshData{Label: name, Format: gfx.MeshPosNormalUVTangent} }
	out := WetEye{Film: part("tears"), Meniscus: part("meniscus"), Lids: part("skin")}
	// Even a low-resolution globe needs enough tear samples for the chords
	// of the film to stay outside the convex cornea.
	cols := max(96, segments*2)
	open := 1 - float64(blink)
	type edge struct{ x, lo, hi, lip, rise float64 }
	edges := func(u float64) edge {
		q := 2*u - 1
		x := .84 * q
		arch := 1 - q*q
		seam := -.065 * arch
		lo, hi := seam-.27*arch*open, seam+.49*arch*open
		width := min(.026*math.Sqrt(arch), .23*(hi-lo))
		return edge{x, lo, hi, width, .72 * width}
	}
	const lift = .0014
	point := func(x, y, h float64) vec {
		return vec{float32(x), float32(y), float32(eyeFront(x, y) + lift + h)}
	}
	grid := func(m *gfx.MeshData, rows int, surface func(edge, float64) vec) {
		first := uint32(len(m.Vertices) / gfx.MeshFullVertexFloats)
		stride := uint32(cols + 1)
		for j := 0; j <= rows; j++ {
			v := float64(j) / float64(rows)
			for i := 0; i <= cols; i++ {
				u := float64(i) / float64(cols)
				p := surface(edges(u), v).Mul(radius)
				// The exposed strips taper to a point at each corner. Take the
				// limiting frame just inside it, independent of the blink speed.
				a := max(.0005, min(.9995, u))
				dx := surface(edges(a+.0003), v).Sub(surface(edges(a-.0003), v))
				dy := surface(edges(a), min(1, v+.001)).Sub(surface(edges(a), max(0, v-.001)))
				if dy.LenSqr() < 1e-16 {
					dy = vec{0, 1, 0}
				}
				t := dx.Normalize()
				n := t.Cross(dy).Normalize()
				m.Vertices = append(m.Vertices, p[0], p[1], p[2], n[0], n[1], n[2], float32(u), float32(v), t[0], t[1], t[2], 1)
				if i == 0 || j == 0 {
					continue
				}
				d := first + uint32(j)*stride + uint32(i)
				b, c := d-stride, d-1
				if i != 1 || m == &out.Lids {
					m.Indices = append(m.Indices, b-1, b, c)
				}
				if i != cols || m == &out.Lids {
					m.Indices = append(m.Indices, c, b, d)
				}
			}
		}
	}
	// The arc reaches the lid at finite slope and is tangent to the film.
	if open > 0 {
		grid(&out.Film, max(40, cols/3), func(e edge, v float64) vec {
			return point(e.x, e.lo+e.lip+(e.hi-e.lo-2*e.lip)*v, 0)
		})
	}
	for _, upper := range []bool{false, true} {
		if open > 0 {
			grid(&out.Meniscus, 8, func(e edge, v float64) vec {
				y, t := e.lo+v*e.lip, 1-v
				if upper {
					y, t = e.hi-(1-v)*e.lip, v
				}
				h := e.rise * (1 - math.Sqrt(1-.96*t*t)) / .8
				return point(e.x, y, h)
			})
		}
		grid(&out.Lids, max(64, cols/2), func(e edge, v float64) vec {
			rim, t, sign := e.lo, 1-v, -1.0
			if upper {
				rim, t, sign = e.hi, v, 1
			}
			// Angular spacing keeps the outer patches tight against the globe.
			yz := math.Sqrt(1 - e.x*e.x)
			angle := math.Asin(rim / yz)
			y := yz * math.Sin(angle+(sign*1.29-angle)*t)
			return point(e.x, y, e.rise+.038*math.Sin(t*math.Pi*.5))
		})
	}
	return out, nil
}
