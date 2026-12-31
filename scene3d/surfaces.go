package scene3d

import (
	"errors"
	"math"
	"slices"
)

// Parametric samples an XY grid on a surface. The arguments to point
// increase from 0 to 1. The front faces point along du cross dv.
func Parametric(cols, rows int, point func(u, v float32) Vec3) (*Geometry, error) {
	if point == nil || cols < 1 || rows < 1 || rows > 2048 || cols > 2048 || (rows+1)*(cols+1) > 1_000_000 {
		return nil, errors.New("scene3d: invalid surface dimensions")
	}
	n := (cols + 1) * (rows + 1)
	pos, uv := make([]Vec3, n), make([]Vec2, n)
	indices := make([]uint32, 0, 6*cols*rows)
	for y := 0; y <= rows; y++ {
		for x := 0; x <= cols; x++ {
			j := y*(cols+1) + x
			u, v := float32(x)/float32(cols), float32(y)/float32(rows)
			pos[j], uv[j] = point(u, v), Vec2{u, v}
			if x < cols && y < rows {
				a, c := uint32(j), uint32(j+cols+1)
				indices = append(indices, a, a+1, c+1, a, c+1, c)
			}
		}
	}
	return Triangles(pos, nil, uv, indices)
}

// BezierSurface builds a bicubic patch from a row-major control net.
func BezierSurface(control [4][4]Vec3, cols, rows int) (*Geometry, error) {
	return Parametric(cols, rows, func(u, v float32) Vec3 {
		var p [4]Vec3
		for j, c := range control {
			p[j] = Bezier(c[0], c[1], c[2], c[3], u)
		}
		return Bezier(p[0], p[1], p[2], p[3], v)
	})
}

// SplineAxis defines a nondecreasing knot vector for one parameter.
type SplineAxis struct {
	Degree int
	Knots  []float32
}

func (a SplineAxis) valid() bool {
	n := len(a.Knots) - a.Degree - 1
	return a.Degree >= 1 && a.Degree <= 16 && n > a.Degree && n <= 4096 && slices.IsSorted(a.Knots) && finite(a.Knots[0]) && finite(a.Knots[len(a.Knots)-1]) && a.Knots[a.Degree] < a.Knots[n]
}

// basis evaluates just the nonzero B-splines at the chosen knot span.
func (a SplineAxis) basis(t float32) (int, [17]float32) {
	k, p := a.Knots, a.Degree
	n := len(k) - p - 1
	x := (1-t)*k[p] + t*k[n]
	i, j := p, n
	for i+1 < j {
		mid := (i + j) / 2
		if k[mid] <= x {
			i = mid
		} else {
			j = mid
		}
	}
	var b [17]float32
	b[0] = 1
	for d := 1; d <= p; d++ {
		var saved float32
		for r := 0; r < d; r++ {
			l, h := k[i+1-d+r], k[i+1+r]
			f := float32(0)
			if h > l {
				f = b[r] / (h - l)
			}
			b[r] = saved + (h-x)*f
			saved = (x - l) * f
		}
		b[d] = saved
	}
	return i - p, b
}

// NURBSSurface builds a rational B-spline patch. Each control is Euclidean
// XYZ and a positive weight, stored in rows with U varying fastest.
func NURBSSurface(control []Vec4, u, v SplineAxis, cols, rows int) (*Geometry, error) {
	w, h := len(u.Knots)-u.Degree-1, len(v.Knots)-v.Degree-1
	if !u.valid() || !v.valid() || len(control) != w*h {
		return nil, errors.New("scene3d: invalid control net or knot vector")
	}
	for _, p := range control {
		if p[3] <= 0 || !finite(p[3]) {
			return nil, errors.New("scene3d: invalid spline weight")
		}
	}
	return Parametric(cols, rows, func(x, y float32) Vec3 {
		a, b := u.basis(x)
		c, d := v.basis(y)
		var sum Vec3
		var weight float32
		for j := 0; j <= v.Degree; j++ {
			for i := 0; i <= u.Degree; i++ {
				p := control[(j+c)*w+i+a]
				f := p[3] * b[i] * d[j]
				sum = sum.Add(p.Vec3().Mul(f))
				weight += f
			}
		}
		if weight <= 0 {
			return Vec3{float32(math.NaN())}
		}
		return sum.Mul(1 / weight)
	})
}

// Line builds a thick polyline. Positive dash and gap lengths make a
// continuous dash pattern in world units across segment boundaries.
func Line(points []Vec3, width, dash, gap float32, m *Material) (*Object, error) {
	if len(points) < 2 || width <= 0 || !finite(width) || dash < 0 || gap < 0 || !finite(dash+gap) {
		return nil, errors.New("scene3d: invalid line")
	}
	makePart := func(path []Vec3) (*Object, error) {
		g, err := Tube(path, width/2, 8)
		if err != nil {
			return nil, err
		}
		return Mesh(g, m), nil
	}
	if dash == 0 || gap == 0 {
		return makePart(points)
	}
	root := Group("Line")
	remaining, drawing := dash, true
	path := []Vec3{points[0]}
	for i, b := range points[1:] {
		a := points[i]
		dir := b.Sub(a)
		length := dir.Len()
		if length == 0 || !finite(length) {
			return nil, errors.New("scene3d: degenerate line")
		}
		for at := float32(0); at < length; {
			step := min(length-at, remaining)
			if at+step <= at || len(root.children) > 100000 {
				return nil, errors.New("scene3d: excessive dash count")
			}
			at += step
			remaining -= step
			p := a.Add(dir.Mul(at / length))
			if drawing {
				path = append(path, p)
			}
			if remaining == 0 {
				if drawing {
					part, err := makePart(path)
					if err != nil {
						return nil, err
					}
					root.Add(part)
					remaining = gap
				} else {
					path = []Vec3{p}
					remaining = dash
				}
				drawing = !drawing
			}
		}
	}
	if drawing && len(path) > 1 {
		part, err := makePart(path)
		if err != nil {
			return nil, err
		}
		root.Add(part)
	}
	return root, nil
}
