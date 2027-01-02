package render

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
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

// snowOutline is the ground that a stamp sweeps over.
type snowOutline struct {
	stamp           *gfx.TrailStamp
	from, way       mgl32.Vec2
	lateral, length mgl32.Vec2
}

// edge is how far a point is outside the outline, negative inside.
func (o *snowOutline) edge(p mgl32.Vec2) float32 {
	half := o.stamp.Half
	p = p.Sub(o.from)
	p = p.Sub(o.way.Mul(min(1, max(0, p.Dot(o.way)/max(1e-10, o.way.LenSqr())))))
	q := mgl32.Vec2{p.Dot(o.lateral), p.Dot(o.length)}
	switch {
	case o.stamp.Shape == gfx.TrailRound:
		return q.Len() - half[0]
	case o.stamp.Shape == gfx.TrailFoot && half[1] > 0:
		return (mgl32.Vec2{q[0] / half[0], q[1] / half[1]}.Len() - 1) * half[0]
	}
	return max(mgl32.Abs(q[0])-half[0], mgl32.Abs(q[1])-half[1])
}

// share is how much of the square column around a point the outline covers.
// It samples only the part near the outline, finer than the outline is wide,
// so that a foot in a wide column counts.
func (o *snowOutline) share(p mgl32.Vec2, spacing float32) float32 {
	half := o.stamp.Half
	reach, narrow := half.Len(), min(half[0], half[1])
	if o.stamp.Shape == gfx.TrailRound {
		reach, narrow = half[0], half[0]
	}
	var lo, step mgl32.Vec2
	var count [2]int
	for k := range lo {
		a, b := o.from[k], o.from[k]+o.way[k]
		lo[k] = max(p[k]-.5*spacing, min(a, b)-reach)
		size := min(p[k]+.5*spacing, max(a, b)+reach) - lo[k]
		if size <= 0 {
			return 0
		}
		count[k] = int(max(4, min(64, 4*size/max(narrow, 1e-4))))
		step[k] = size / float32(count[k])
	}
	inside := 0
	for j := range count[1] {
		for i := range count[0] {
			at := mgl32.Vec2{lo[0] + float32((float32(i)+.5)*step[0]), lo[1] + float32((float32(j)+.5)*step[1])}
			if o.edge(at) < 0 {
				inside++
			}
		}
	}
	return min(1, float32(inside)*(step[0]/spacing)*(step[1]/spacing))
}

// CompactSnow packs loose snow under a swept stamp. Up to a fifth of
// processed mass becomes loose banks. Returns false if no snow was pressed.
// Depth and Rim are replaced with the resulting physical relief. A column that
// is only partly under the stamp is pressed by that share, and Depth is that of
// the groove and not the mean of the column.
func (h *Catchment) CompactSnow(stamp *gfx.TrailStamp) bool {
	if stamp == nil || !(stamp.Depth > 0 && stamp.Rim >= 0 && stamp.Half[0] > 0) || !finite(stamp.Heading, stamp.Depth, stamp.Rim) {
		return false
	}
	a := mgl32.Vec2{stamp.From[0], stamp.From[2]}
	b := mgl32.Vec2{stamp.To[0], stamp.To[2]}
	sn, cs := math.Sincos(float64(stamp.Heading))
	outline := snowOutline{stamp: stamp, from: a, way: b.Sub(a),
		lateral: mgl32.Vec2{float32(cs), -float32(sn)}, length: mgl32.Vec2{-float32(sn), -float32(cs)}}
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
			p := h.Min.Add(mgl32.Vec2{float32(x) * h.spacing, float32(z) * h.spacing})
			edge := outline.edge(p)
			if share := outline.share(p, h.spacing); share > 0 {
				h.work[i].scale = -share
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
			share := -h.work[i].scale
			if share <= 0 {
				continue
			}
			c := &h.cells[i]
			loose := c.Snow - c.Packed
			// Compaction shortens a water-equivalent metre by eight metres.
			press := min(loose*.5, stamp.Depth/10) * share
			move := min(.2*press, max(0, weight*stamp.Rim*.1-amount))
			before, relief := c.SnowHeight(), c.SnowRelief
			c.Snow -= move
			c.Packed = min(c.Snow, c.Packed+press-move)
			amount += move
			sunk := before - c.SnowHeight()
			c.SnowRelief -= sunk
			deep = max(deep, sunk/share-relief)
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
