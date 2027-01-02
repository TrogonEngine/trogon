package render

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// RoofRunoff is a rectangular face whose horizontal edges have the
// supplied midpoints and width. A nil Downspout drips along the eave.
// Storage and counters are in cubic metres.
type RoofRunoff struct {
	Ridge, Eave           mgl32.Vec3
	Width                 float32
	Downspout             *mgl32.Vec2
	Collected, Discharged float64
	film                  [8]float64
	gutter                float64
}

// Retained includes rain still crossing the roof or travelling in the gutter.
func (r *RoofRunoff) Retained() float64 {
	total := r.gutter
	for _, v := range r.film {
		total += v
	}
	return total
}

// Step collects vertical rain on the projected footprint. The fall line
// sets the residence time. Eight strips feed the eave or a common gutter.
// Set ground exposure under the roof to zero to avoid counting rain twice.
func (r *RoofRunoff) Step(h *Catchment, dt float32, f Forecast, storms []Storm) error {
	if err := checkStorms(storms); err != nil {
		return err
	}
	run := r.Eave.Sub(r.Ridge)
	span := mgl32.Vec2{run[0], run[2]}.Len()
	if h == nil || h.n < 2 || !(span > .01 && span < 1e4 && run[1] <= 0 && run[1] > -1e4 && r.Width > 0 && r.Width < 1e4 && dt >= 0 && dt <= 1 && f.Rain >= 0 && f.Rain <= 1) || !finite(r.Ridge[:]...) || !finite(r.Eave[:]...) {
		return errors.New("render: invalid roof runoff")
	}
	if dt == 0 {
		return nil
	}
	next := *r
	flow := make(map[int]float64)
	drain := func(x mgl32.Vec2, volume float64) error {
		q := x.Sub(h.Min).Mul(1 / h.spacing)
		if !(min(q[0], q[1]) >= 0 && max(q[0], q[1]) <= float32(h.n-1)) {
			return errors.New("render: roof outlet outside catchment")
		}
		k := int(q[0]+.5) + h.n*int(q[1]+.5)
		flow[k] += volume / (float64(h.spacing) * float64(h.spacing))
		next.Discharged += volume
		return nil
	}
	side := mgl32.Vec2{-run[2], run[0]}.Mul(r.Width / span)
	distance := run.Len()
	release := 1 - math.Exp(-float64(dt*(.15+3*float32(math.Sqrt(float64(-run[1]/distance))))/distance))
	for j, v := range r.film {
		out := mgl32.Vec2{r.Eave[0], r.Eave[2]}.Add(side.Mul((float32(j)+.5)/8 - .5))
		rain := f.At(out[0]-.5*run[0], out[1]-.5*run[2], storms).Rain
		add := float64(rain) * float64(span) * float64(r.Width) * float64(dt) * .001 / 8
		next.Collected += add
		runoff := (v + add) * release
		next.film[j] = v + add - runoff
		if r.Downspout != nil {
			next.gutter += runoff
		} else if err := drain(out, runoff); err != nil {
			return err
		}
	}
	if r.Downspout != nil || next.gutter > 0 {
		if r.Downspout == nil {
			return errors.New("render: drain gutter before removing spout")
		}
		runoff := next.gutter * (1 - math.Exp(-float64(dt)*2/float64(r.Width)))
		next.gutter -= runoff
		if err := drain(*r.Downspout, runoff); err != nil {
			return err
		}
	}
	for k, d := range flow {
		if h.cells[k].Depth+float32(d) > 1e4 {
			return errors.New("render: roof outlet overflow")
		}
	}
	for k, d := range flow {
		c := &h.cells[k]
		c.Depth += float32(d)
		c.Wetness = max(c.Wetness, min(1, c.Depth*3000))
	}
	*r = next
	return nil
}
