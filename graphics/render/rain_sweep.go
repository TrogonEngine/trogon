package render

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// RainSweep returns the first contact fraction on a closed segment, the
// outward unit normal and whether there is a hit. The field floor is implicit.
type RainSweep func(from, to mgl32.Vec3) (float32, mgl32.Vec3, bool)

// RainBox is an axis-aligned roof, balcony, wall or other solid.
type RainBox struct{ Min, Max mgl32.Vec3 }

// RainShelter tests all boxes and returns the earliest segment hit.
type RainShelter []RainBox

func (s RainShelter) Sweep(a, b mgl32.Vec3) (float32, mgl32.Vec3, bool) {
	d := b.Sub(a)
	closest := float32(2)
	var normal mgl32.Vec3
	for _, box := range s {
		lo, hi := float32(0), float32(1)
		var face mgl32.Vec3
		for k, v := range d {
			if v == 0 {
				if a[k] < box.Min[k] || a[k] > box.Max[k] {
					hi = -1
					break
				}
				continue
			}
			enter, leave := (box.Min[k]-a[k])/v, (box.Max[k]-a[k])/v
			sign := float32(-1)
			if enter > leave {
				enter, leave = leave, enter
				sign = 1
			}
			if enter >= lo {
				lo = enter
				face = mgl32.Vec3{}
				face[k] = sign
			}
			hi = min(hi, leave)
		}
		if lo <= hi && lo < closest {
			closest, normal = lo, face
		}
	}
	return closest, normal, closest <= 1
}

// RainImpact records the exact contact used by the splash billboard.
type RainImpact struct {
	Position, Normal mgl32.Vec3
	Seconds, Seed    float32
}

type rainTrace struct {
	sweep    RainSweep
	previous float32
	hits     []RainImpact
}

// AppendSwept renders precipitation at Climate.Seconds and appends the new
// contacts since previous. Step at least once every 80 ms. Supply nil for
// an open field. Snow uses the normal ground-height callback.
func (r RainField) AppendSwept(p *gfx.FramePacket, previous float32, sweep RainSweep, ground func(x, z float32) float32, storms []Storm, dst []RainImpact) ([]RainImpact, error) {
	if p == nil || !(p.Environment.Climate.Seconds-previous >= 0 && p.Environment.Climate.Seconds-previous <= .08001) {
		return dst, errors.New("render: invalid rain impact interval")
	}
	track := rainTrace{sweep, previous, dst}
	if err := r.appendWeather(p, ground, storms, &track); err != nil {
		return dst, err
	}
	return track.hits, nil
}

// Split a periodic trajectory at field edges. A wrap cannot skip a wall
// or create a fictitious diagonal through the centre of the field.
func (r RainField) trace(start, delta mgl32.Vec3, sweep RainSweep) (RainImpact, error) {
	a := start
	t := float32(0)
	size := r.Max.Sub(r.Min)
	if math.Abs(float64(delta[0]/size[0]))+math.Abs(float64(delta[2]/size[2])) > 120 {
		return RainImpact{}, errors.New("render: rain wraps too many times")
	}
	for pass := 0; pass < 128; pass++ {
		span := 1 - t
		axis := -1
		for _, k := range [2]int{0, 2} {
			if delta[k] == 0 {
				continue
			}
			end := r.Max[k]
			if delta[k] < 0 {
				end = r.Min[k]
			}
			if s := max(0, (end-a[k])/delta[k]); s < span {
				axis, span = k, s
			}
		}
		b := a.Add(delta.Mul(span))
		if sweep != nil {
			u, n, ok := sweep(a, b)
			if ok {
				if !(u >= 0 && u <= 1 && (mgl32.Abs(n.LenSqr()-1) < .001 || (u == 0 && n == (mgl32.Vec3{})))) {
					return RainImpact{}, errors.New("render: invalid rain contact")
				}
				return RainImpact{Position: a.Add(b.Sub(a).Mul(u)), Normal: n}, nil
			}
		}
		if axis < 0 {
			b[1] = r.Min[1]
			return RainImpact{Position: b, Normal: mgl32.Vec3{0, 1, 0}}, nil
		}
		t += span
		a = b
		a[axis] = r.Min[axis]
		if delta[axis] < 0 {
			a[axis] = r.Max[axis]
		}
	}
	return RainImpact{}, errors.New("render: rain segment overflow")
}

// ApplyRain marks ground or water at contact height and appends one impulse
// per wet hit while there is room in the ocean's 64-entry impact list.
// Use a nil frame for ground marks only. Radius must cover a ripple grid cell.
func (h *Catchment) ApplyRain(hits []RainImpact, f *OceanFrame, radius, height float32) int {
	count := 0
	for _, hit := range hits {
		p := hit.Position
		level, depth, _, ok := h.Sample(p[0], p[2])
		if !ok || hit.Normal[1] < .5 || mgl32.Abs(level-p[1]) > .025 {
			continue
		}
		x, z := (p[0]-h.Min[0])/h.spacing, (p[2]-h.Min[1])/h.spacing
		i, j := min(int(x), h.n-2), min(int(z), h.n-2)
		u, v := x-float32(i), z-float32(j)
		for k, w := range [4]float32{(1 - u) * (1 - v), u * (1 - v), (1 - u) * v, u * v} {
			c := &h.cells[(j+k/2)*h.n+i+k%2]
			c.Wetness = min(1, c.Wetness+w)
		}
		if f != nil && len(f.Impacts) < 64 && depth > .002 {
			f.Impacts = append(f.Impacts, WaterImpact{Position: mgl32.Vec2{p[0], p[2]}, Radius: radius, Height: height})
			count++
		}
	}
	return count
}
