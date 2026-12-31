package entity

// Curve gives the control points of a cubic Bézier timing curve between
// (0,0) and (1,1). Keep progress bounded so interpolated gameplay fields
// stay inside the validated range of their endpoints.
type Curve struct {
	X1 float64 `json:"x1"`
	Y1 float64 `json:"y1"`
	X2 float64 `json:"x2"`
	Y2 float64 `json:"y2"`
}

func (c Curve) valid() bool {
	for _, x := range [...]float64{c.X1, c.Y1, c.X2, c.Y2} {
		if !(x >= 0 && x <= 1) {
			return false
		}
	}
	return true
}

func bezier(t, p, q float64) float64 {
	u := 1 - t
	return t * (3*u*(u*p+t*q) + t*t)
}

// At converts elapsed fraction to progress. Invert time with a bounded
// bisection, including flat tangents where Newton iteration may stall.
func (c Curve) At(x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	lo, hi := 0.0, 1.0
	for range 28 {
		mid := (lo + hi) * .5
		t := bezier(mid, c.X1, c.X2)
		if t == x {
			return bezier(mid, c.Y1, c.Y2)
		}
		if t < x {
			lo = mid
		} else {
			hi = mid
		}
	}
	return bezier((lo+hi)*.5, c.Y1, c.Y2)
}
