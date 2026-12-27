package render

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// MoveSnow records the same contacts as Move, limiting rendered grooves
// and banks to relief paid for by the snow in the catchment. Call once per
// simulation update, before Fill, never on the packet's repeated history.
func (t *TrailRecorder) MoveSnow(h *Catchment, s *TrailSource, seconds float64) {
	before := t.serial
	t.Move(s, seconds)
	if t.serial == before || len(t.stamps) == 0 {
		return
	}
	k := len(t.stamps) - 1
	if !h.CompactSnow(&t.stamps[k]) {
		t.stamps = t.stamps[:k]
	}
}

// CompactSnow packs loose snow under a swept stamp. Up to a fifth of
// processed mass becomes loose banks. Returns false if no snow was pressed.
// Depth and Rim are replaced with the resulting physical relief.
func (h *Catchment) CompactSnow(stamp *gfx.TrailStamp) bool {
	if stamp == nil || !(stamp.Depth > 0 && stamp.Rim >= 0 && stamp.Half[0] > 0) || !finite(stamp.Heading, stamp.Depth, stamp.Rim) {
		return false
	}
	a := mgl32.Vec2{stamp.From[0], stamp.From[2]}
	b := mgl32.Vec2{stamp.To[0], stamp.To[2]}
	ab := b.Sub(a)
	sn, cs := math.Sincos(float64(stamp.Heading))
	lateral := mgl32.Vec2{float32(cs), -float32(sn)}
	length := mgl32.Vec2{-float32(sn), -float32(cs)}
	band := max(1.6*h.spacing, 1.4*stamp.Rim)
	extent := stamp.Half.Len() + 2*band
	bound := func(k int) (int, int) {
		lo, hi := min(a[k], b[k])-extent, max(a[k], b[k])+extent
		return max(0, int((lo-h.Min[k])/h.spacing)), min(h.n-1, int((hi-h.Min[k])/h.spacing)+1)
	}
	left, right := bound(0)
	top, bottom := bound(1)
	var weight, amount, deep, rim float32
	for z := top; z <= bottom; z++ {
		for x := left; x <= right; x++ {
			i := z*h.n + x
			h.work[i].scale = 0
			if mgl32.Abs(h.cells[i].Bed-stamp.To[1]) > 1 {
				continue
			}
			p := h.Min.Add(mgl32.Vec2{float32(x) * h.spacing, float32(z) * h.spacing}).Sub(a)
			p = p.Sub(ab.Mul(min(1, max(0, p.Dot(ab)/max(1e-10, ab.LenSqr())))))
			q := mgl32.Vec2{p.Dot(lateral), p.Dot(length)}
			edge := max(mgl32.Abs(q[0])-stamp.Half[0], mgl32.Abs(q[1])-stamp.Half[1])
			if stamp.Shape == gfx.TrailRound {
				edge = q.Len() - stamp.Half[0]
			}
			if stamp.Shape == gfx.TrailFoot && stamp.Half[1] > 0 {
				edge = (mgl32.Vec2{q[0] / stamp.Half[0], q[1] / stamp.Half[1]}.Len() - 1) * stamp.Half[0]
			}
			if edge < 0 {
				h.work[i].scale = -min(1, -edge/h.spacing)
			} else if stamp.Rim > 0 && edge < 2*band {
				w := 1 - mgl32.Abs(edge/band-1)
				weight += w
				h.work[i].scale = w
			}
		}
	}
	for z := top; z <= bottom; z++ {
		for x := left; x <= right; x++ {
			i := z*h.n + x
			scale := -h.work[i].scale
			if scale <= 0 {
				continue
			}
			c := &h.cells[i]
			loose := c.Snow - c.Packed
			// Compaction shortens a water-equivalent metre by eight metres.
			press := min(loose*.5, stamp.Depth*scale/10)
			move := min(.2*press, max(0, weight*stamp.Rim*.1-amount))
			before := c.SnowHeight()
			c.Snow -= move
			c.Packed = min(c.Snow, c.Packed+press-move)
			amount += move
			c.SnowRelief += c.SnowHeight() - before
			deep = max(deep, -c.SnowRelief)
		}
	}
	if weight > 0 {
		for z := top; z <= bottom; z++ {
			for x := left; x <= right; x++ {
				i := z*h.n + x
				if w := h.work[i].scale; w > 0 {
					c := &h.cells[i]
					add := amount * (w / weight)
					c.Snow += add
					c.SnowRelief += add * 10
					rim = max(rim, c.SnowRelief)
				}
			}
		}
	}
	stamp.Depth, stamp.Rim = min(2, deep), min(1, rim)
	return deep > 0
}
