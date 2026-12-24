package meshopt

// quadric is a Garland–Heckbert error quadric: a weighted sum of squared
// distances to planes, Q(x) = xᵀAx + 2bᵀx + c, with A symmetric. w is the
// total weight, so Q(x)/w is a mean squared distance.
type quadric struct {
	a00, a01, a02, a11, a12, a22 float64
	b0, b1, b2, c                float64
	w                            float64
}

// planeQuadric is the quadric of the plane n·x + d = 0 (n unit length)
// with weight w.
func planeQuadric(n vec3, d, w float64) quadric {
	nw := n.scale(w)
	dw := mul(d, w)
	return quadric{
		a00: mul(nw[0], n[0]), a01: mul(nw[0], n[1]), a02: mul(nw[0], n[2]),
		a11: mul(nw[1], n[1]), a12: mul(nw[1], n[2]), a22: mul(nw[2], n[2]),
		b0: mul(dw, n[0]), b1: mul(dw, n[1]), b2: mul(dw, n[2]),
		c: mul(dw, d),
		w: w,
	}
}

func (q quadric) add(r quadric) quadric {
	return quadric{
		q.a00 + r.a00, q.a01 + r.a01, q.a02 + r.a02,
		q.a11 + r.a11, q.a12 + r.a12, q.a22 + r.a22,
		q.b0 + r.b0, q.b1 + r.b1, q.b2 + r.b2, q.c + r.c,
		q.w + r.w,
	}
}

// err returns the mean squared distance of p to the quadric's planes.
func (q quadric) err(p vec3) float64 {
	x, y, z := p[0], p[1], p[2]
	e := mul(q.a00, mul(x, x)) + mul(q.a11, mul(y, y)) + mul(q.a22, mul(z, z)) +
		mul(2, mul(q.a01, mul(x, y))+mul(q.a02, mul(x, z))+mul(q.a12, mul(y, z))) +
		mul(2, mul(q.b0, x)+mul(q.b1, y)+mul(q.b2, z)) + q.c
	if q.w > 0 {
		e /= q.w
	}
	if e < 0 {
		return 0
	}
	return e
}
