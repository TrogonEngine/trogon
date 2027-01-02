package procedural

import "fmt"

const maxPoints = 1 << 20

// Scatter puts at most one point in each spacing-sized cell of the area,
// on its floor. Cells align to world multiples of spacing, so overlapping
// areas with the same node path agree on the shared points. Inside a
// window it scatters only the part of the area that the window covers.
var Scatter = Op{
	Name: "scatter",
	In:   []Pin{{"area", Bounds}, {"spacing", Scalar}},
	Out:  Points,
	Eval: func(c Context, in []Value) (Value, error) {
		b, step := in[0].Box, in[1].Scalar
		w, d := int64(b.Max[0])-int64(b.Min[0]), int64(b.Max[2])-int64(b.Min[2])
		if step < 1 || step > maxPoints {
			return Value{}, fmt.Errorf("spacing %d outside 1..%d", step, maxPoints)
		}
		if w <= 0 || d <= 0 {
			return Value{}, fmt.Errorf("empty or oversized area")
		}
		if win, ok := c.Window(); ok {
			for _, a := range []int{0, 2} {
				b.Min[a], b.Max[a] = max(b.Min[a], win.Min[a]), min(b.Max[a], win.Max[a])
			}
			w, d = int64(b.Max[0])-int64(b.Min[0]), int64(b.Max[2])-int64(b.Min[2])
			if w <= 0 || d <= 0 {
				return Value{Type: Points}, nil
			}
		}
		if cw, cd := w/step+2, d/step+2; cw > maxPoints || cw*cd > maxPoints {
			return Value{}, fmt.Errorf("empty or oversized area")
		}
		// On average one point falls in each step by step square. The sides
		// fit in 32 bits, so their product fits in 64.
		pts := make([]Point, 0, uint64(w)*uint64(d)/uint64(step*step))
		for cz := floorDiv(int64(b.Min[2]), step); cz*step < int64(b.Max[2]); cz++ {
			for cx := floorDiv(int64(b.Min[0]), step); cx*step < int64(b.Max[0]); cx++ {
				r := c.RandomAt(int32(cx), int32(cz), 0)
				x, z := cx*step+int64(r%uint64(step)), cz*step+int64(r>>32%uint64(step))
				if x < int64(b.Min[0]) || x >= int64(b.Max[0]) || z < int64(b.Min[2]) || z >= int64(b.Max[2]) {
					continue
				}
				yaw := int32(c.RandomAt(int32(cx), int32(cz), 1) % 360)
				pts = append(pts, Point{X: int32(x), Y: b.Min[1], Z: int32(z), Yaw: yaw})
			}
		}
		return pointsValue(pts), nil
	},
}

// pointsValue keeps an empty result nil, whatever was reserved for it.
func pointsValue(pts []Point) Value {
	if len(pts) == 0 {
		pts = nil
	}
	return Value{Type: Points, Points: pts}
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}

// Thin keeps each point with a probability of keep per mille.
var Thin = Op{
	Name: "thin", Origin: retainedPoint,
	In:  []Pin{{"points", Points}, {"keep", Scalar}},
	Out: Points,
	Eval: func(c Context, in []Value) (Value, error) {
		keep := in[1].Scalar
		if keep < 0 || keep > 1000 {
			return Value{}, fmt.Errorf("keep %d outside 0..1000", keep)
		}
		// Reserve the expected share and a little for luck, not the whole
		// input: the result may be kept for long.
		n := len(in[0].Points)
		want := int(int64(n) * keep / 1000)
		pts := make([]Point, 0, min(n, want+want/16+8))
		for _, p := range in[0].Points {
			if int64(c.RandomAt(p.X, p.Z, 0)%1000) < keep {
				pts = append(pts, p)
			}
		}
		return pointsValue(pts), nil
	},
}

// Exclude drops the points whose X and Z fall inside the zone.
var Exclude = Op{
	Name: "exclude", Origin: retainedPoint,
	In:  []Pin{{"points", Points}, {"zone", Bounds}},
	Out: Points,
	Eval: func(_ Context, in []Value) (Value, error) {
		b := in[1].Box
		n := 0
		for _, p := range in[0].Points {
			if !inside(p.X, p.Z, b) {
				n++
			}
		}
		pts := make([]Point, 0, n)
		for _, p := range in[0].Points {
			if !inside(p.X, p.Z, b) {
				pts = append(pts, p)
			}
		}
		return pointsValue(pts), nil
	},
}

// Place returns an op named name that puts asset on every point.
func Place(name, asset string) Op {
	return Op{
		Name: name, Origin: retainedPoint,
		In:  []Pin{{"points", Points}},
		Out: Instances,
		Eval: func(_ Context, in []Value) (Value, error) {
			out := make([]Instance, len(in[0].Points))
			for i, p := range in[0].Points {
				out[i] = Instance{Point: p, Asset: asset}
			}
			return Value{Type: Instances, Instances: out}, nil
		},
	}
}
