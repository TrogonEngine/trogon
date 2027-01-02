package scene3d

import "errors"

// Bezier evaluates a cubic Bezier curve for t in [0,1].
func Bezier(a, b, c, d Vec3, t float32) Vec3 {
	u := 1 - t
	return a.Mul(u * u * u).Add(b.Mul(3 * u * u * t)).Add(c.Mul(3 * u * t * t)).Add(d.Mul(t * t * t))
}

// CatmullRom samples a uniform spline through the supplied control points.
func CatmullRom(points []Vec3, steps int) []Vec3 {
	if len(points) < 2 || steps <= 0 {
		return nil
	}
	out := make([]Vec3, 0, (len(points)-1)*steps+1)
	for i := 0; i < len(points)-1; i++ {
		a, b, c, d := points[max(0, i-1)], points[i], points[i+1], points[min(len(points)-1, i+2)]
		for j := range steps {
			out = append(out, Bezier(b, b.Add(c.Sub(a).Mul(1./6)), c.Sub(d.Sub(b).Mul(1./6)), c, float32(j)/float32(steps)))
		}
	}
	return append(out, points[len(points)-1])
}

// Tube sweeps an open circular cross-section along a polyline.
func Tube(points []Vec3, radius float32, sides int) (*Geometry, error) {
	if len(points) < 2 || radius <= 0 || sides < 3 {
		return nil, errors.New("scene3d: invalid tube dimensions")
	}
	g := new(Geometry)
	var axis Vec3
	for i, p := range points {
		tangent := points[min(i+1, len(points)-1)].Sub(points[max(0, i-1)])
		if tangent.LenSqr() < 1e-12 || i > 0 && p == points[i-1] {
			return nil, errors.New("scene3d: degenerate tube path")
		}
		tangent = tangent.Normalize()
		axis = unit(axis.Sub(tangent.Mul(tangent.Dot(axis))), perpendicular(tangent))
		other := tangent.Cross(axis)
		for j := 0; j <= sides; j++ {
			u := float32(j) / float32(sides)
			sn, cs := circle(u)
			n := axis.Mul(cs).Add(other.Mul(sn))
			g.vertex(p.Add(n.Mul(radius)), n, Vec2{u, float32(i) / float32(len(points)-1)}, tangent.Cross(n), 1)
			if i > 0 && j > 0 {
				a := uint32((i-1)*(sides+1) + j - 1)
				b := a + uint32(sides+1)
				g.quad(a, a+1, b+1, b)
			}
		}
	}
	return g, nil
}
