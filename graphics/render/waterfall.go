package render

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Waterfall connects one upstream lip cell to a plunge pool cell. Sill is
// the lip elevation. Width in metres may occupy up to one upstream cell.
// Place adjacent falls along a wider spillway.
type Waterfall struct {
	Lip, Landing [2]int
	Sill, Width  float32
	flight       []fallParcel
}

type fallParcel struct {
	age, span, height, seconds, flow float32
	volume, sediment                 float64
}

// InFlight returns cubic metres of water and kilograms of sediment.
func (w *Waterfall) InFlight() (volume, sediment float64) {
	for _, p := range w.flight {
		volume += p.volume
		sediment += p.sediment
	}
	return
}

func fallCell(h *Catchment, at [2]int) *WaterCell {
	if h == nil || min(at[0], at[1]) < 0 || max(at[0], at[1]) >= h.n {
		return nil
	}
	return &h.cells[at[0]+h.n*at[1]]
}

// Step transfers the overflow as ballistic parcels. Choose a landing cell
// at the expected impact. Its distance sets the horizontal launch speed.
// Step both grids normally to route the upstream and downstream flow.
func (w *Waterfall) Step(dt float32, up, down *Catchment) error {
	a, b := fallCell(up, w.Lip), fallCell(down, w.Landing)
	if a == nil || b == nil || a == b || !(dt > 0 && dt <= .1 && w.Width > 0 && w.Width <= up.spacing && finite(w.Sill)) {
		return errors.New("render: invalid waterfall")
	}
	level, pool := a.floor()+a.Depth, b.floor()+b.Depth
	head := min(a.Depth, level-max(w.Sill, pool))
	area := float64(up.spacing) * float64(up.spacing)
	if head > 0 {
		// Critical flow over a broad crest. Remove only the overtopping layer.
		rate := w.Width * head * float32(math.Sqrt(8*9.81*float64(head)/27))
		depth := min(head, rate*dt/(up.spacing*up.spacing))
		rest := a.Depth - depth
		if rest < a.Depth {
			mud := a.Sediment * (rest / a.Depth)
			w.flight = append(w.flight, fallParcel{span: dt, height: level, seconds: float32(math.Sqrt(float64(level-pool) / 4.905)), flow: rate,
				volume: (float64(a.Depth) - float64(rest)) * area, sediment: (float64(a.Sediment) - float64(mud)) * area})
			a.Depth, a.Sediment = rest, mud
		}
	}
	// Keep the trailing end of a parcel until it too enters the pool.
	live := w.flight[:0]
	area = float64(down.spacing) * float64(down.spacing)
	for _, p := range w.flight {
		p.age += dt
		hit := float32(math.Sqrt(float64(max(0, p.height-pool)) / 4.905))
		if p.age > hit {
			fraction := min(1, float64(p.age-hit)/float64(p.span))
			depth := float32(p.volume * fraction / area)
			b.Sediment += float32(p.sediment * fraction / area)
			b.Foam = min(1, (b.Foam*b.Depth+depth*min(15, 1+hit*9.81))/max(1e-8, b.Depth+depth))
			b.Depth += depth
			b.Wetness = 1
			if fraction >= 1 {
				continue
			}
			p.volume *= 1 - fraction
			p.sediment *= 1 - fraction
			p.span -= p.age - hit
			p.age = hit
		}
		live = append(live, p)
	}
	w.flight = live
	return nil
}

// Append draws overlapping, lit streaks between successive ends of each
// parcel. The sheet narrows as it accelerates. The receiving grid owns foam.
func (w *Waterfall) Append(p *gfx.FramePacket, up, down *Catchment) error {
	if p == nil || fallCell(up, w.Lip) == nil || fallCell(down, w.Landing) == nil {
		return errors.New("render: invalid waterfall packet or grid")
	}
	if len(w.flight) == 0 {
		return nil
	}
	at := func(h *Catchment, x [2]int) mgl32.Vec2 {
		return h.Min.Add(mgl32.Vec2{float32(x[0]), float32(x[1])}.Mul(h.spacing))
	}
	from := at(up, w.Lip)
	axis := at(down, w.Landing).Sub(from)
	p.Looks = append(p.Looks, gfx.ParticleLook{Light: .85, Scatter: .45, Round: .35})
	for _, q := range w.flight {
		point := func(t float32) mgl32.Vec3 {
			x := from.Add(axis.Mul(min(1, max(0, t/q.seconds))))
			return mgl32.Vec3{x[0], q.height - 4.905*t*t, x[1]}
		}
		a, b := point(q.age-q.span), point(q.age)
		v := b.Sub(a)
		size := v.Len()
		if size < 1e-6 {
			continue
		}
		mid := a.Add(b).Mul(.5)
		radius := w.Width * (.58 - .2*min(1, q.age/q.seconds))
		alpha := min(.94, 2*q.flow/w.Width)
		p.Billboards = append(p.Billboards, gfx.Billboard{Position: mid, Center: mid, Up: v.Mul(1 / size), HalfSize: mgl32.Vec2{radius, .7*size + radius*.45}, Color: mgl32.Vec4{.58, .82, .92, alpha}, Look: uint32(len(p.Looks))})
	}
	return nil
}
