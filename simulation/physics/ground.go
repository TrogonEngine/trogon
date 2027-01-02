//god3:sim

package physics

import (
	"math"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// Height fields are kept apart from the BVH. Only optional finite decks
// join the static colliders. What is near a query is found by
// grid arithmetic (soil.go); shapes are tested in groundtouch.go, swept in
// groundsweep.go and simulated in groundbody.go.
//
// A ground is solid from its surface down without end, straight below its
// rectangle. Its sides are walls where no other ground that the query sees
// joins on. Whatever is below the surface is inside it, however deep, and
// leaves upwards.

const (
	bandCells = 16   // cells along each side of a band
	seam      = 0.01 // m, grounds whose edges are closer than this are joined
)

// ground is one ground and what is worked out from it once. It is never
// changed after SetGround, so that checkpoints can share it.
type ground struct {
	physics.Ground
	id         uuid.UUID
	x, y, z    float64 // the origin
	step       float64 // the spacing
	endX, endZ float64
	low, top   float64 // the least and the greatest height, in the world
	bands      []band  // of heights above the origin, by rows
	across     int     // bands in a row
	sum        uint64  // the hash of the contents
}

// band is the range of the heights in a block of cells.
type band struct{ lo, hi float32 }

// ploughed is where a ground changed since the last step.
type ploughed struct {
	id uuid.UUID
	span
}

func newGround(id uuid.UUID, g physics.Ground) ground {
	n := ground{
		Ground: g, id: id, step: float64(g.Spacing),
		x: float64(g.Origin[0]), y: float64(g.Origin[1]), z: float64(g.Origin[2]),
		across: (g.Width - 2 + bandCells) / bandCells,
	}
	n.endX, n.endZ = n.x+float64(float64(g.Width-1)*n.step), n.z+float64(float64(g.Depth-1)*n.step)
	n.bands = make([]band, 0, n.across*((g.Depth-2+bandCells)/bandCells))
	all := band{g.Heights[0], g.Heights[0]}
	for j := 0; j < g.Depth-1; j += bandCells {
		for i := 0; i < g.Width-1; i += bandCells {
			b := band{g.Heights[j*g.Width+i], g.Heights[j*g.Width+i]}
			for k := j; k <= min(j+bandCells, g.Depth-1); k++ {
				for _, h := range g.Heights[k*g.Width+i : k*g.Width+min(i+bandCells, g.Width-1)+1] {
					b.lo, b.hi = min(b.lo, h), max(b.hi, h)
				}
			}
			all.lo, all.hi = min(all.lo, b.lo), max(all.hi, b.hi)
			n.bands = append(n.bands, b)
		}
	}
	n.low, n.top = n.y+float64(all.lo), n.y+float64(all.hi)

	h := core.NewStateHasher(0)
	for _, v := range [4]float32{g.Origin[0], g.Origin[1], g.Origin[2], g.Spacing} {
		h.Float32(v)
	}
	h.Uint64(uint64(g.Width))
	h.Uint64(uint64(g.Depth))
	h.Uint32(g.Layer)
	for _, v := range g.Heights {
		h.Float32(v)
	}
	if len(g.Decks) > 0 {
		h.Uint64(uint64(len(g.Decks)))
		for _, d := range g.Decks {
			h.UUID(d.ID)
			for k := range 3 {
				h.Float32(d.Center[k])
				h.Float32(d.HalfExtents[k])
			}
		}
	}
	n.sum = h.Sum64()
	return n
}

func byGround(g ground, id uuid.UUID) int { return compareUUID(g.id, id) }

// SetGround implements [physics.Space].
// For a bridge or cave roof, put the lower floor in Heights and add boxes
// to Decks. Each box has a unique collider ID, a world-space centre and
// half extents, and inherits the ground layer. Keep both slices immutable.
// Replacing or removing the ground also replaces or removes its decks.
// See TestGroundDecks and TestGroundDeckBody in deck_test.go.
func (sp *space) SetGround(id uuid.UUID, g physics.Ground) error {
	if id == (uuid.UUID{}) {
		return core.Codef(core.CodeInvalid, "physics: a ground cannot have the zero ID")
	}
	if err := g.Check(); err != nil {
		return core.Codef(core.CodeInvalid, "physics: ground %s: %v", id, err)
	}
	i, ok := slices.BinarySearchFunc(sp.grounds, id, byGround)
	// Validate the complete replacement before touching the live space.
	decks := len(g.Decks) > 0 || ok && len(sp.grounds[i].Decks) > 0
	if sp.hasDecks || decks {
		for _, d := range g.Decks {
			if _, exists := slices.BinarySearchFunc(sp.grounds, d.ID, byGround); exists || d.ID == id {
				return core.Codef(core.CodeInvalid, "physics: deck %s conflicts with a ground", d.ID)
			}
		}
		for _, other := range sp.grounds {
			if other.id == id {
				continue
			}
			for _, existing := range other.Decks {
				if existing.ID == id {
					return core.Codef(core.CodeInvalid, "physics: ground %s conflicts with a deck", id)
				}
				for _, d := range g.Decks {
					if existing.ID == d.ID {
						return core.Codef(core.CodeInvalid, "physics: duplicate deck %s", d.ID)
					}
				}
			}
		}
	}
	n := newGround(id, g)
	if ok {
		sp.plough(&sp.grounds[i])
		sp.grounds[i] = n
	} else {
		sp.grounds = slices.Insert(sp.grounds, i, n)
	}
	sp.plough(&n)
	if decks {
		sp.refreshDecks()
	}
	return nil
}

// RemoveGround implements [physics.Space].
func (sp *space) RemoveGround(id uuid.UUID) bool {
	i, ok := slices.BinarySearchFunc(sp.grounds, id, byGround)
	if ok {
		sp.plough(&sp.grounds[i])
		decks := len(sp.grounds[i].Decks) > 0
		sp.grounds = slices.Delete(sp.grounds, i, i+1)
		if decks {
			sp.refreshDecks()
		}
	}
	return ok
}

// Ground implements [physics.Space].
func (sp *space) Ground(id uuid.UUID) (physics.Ground, bool) {
	if i, ok := slices.BinarySearchFunc(sp.grounds, id, byGround); ok {
		return sp.grounds[i].Ground, true
	}
	return physics.Ground{}, false
}

// GroundIDs implements [physics.Space].
func (sp *space) GroundIDs(dst []uuid.UUID) []uuid.UUID {
	for i := range sp.grounds {
		dst = append(dst, sp.grounds[i].id)
	}
	return dst
}

// plough notes that the bodies over g are to wake at the next step: one
// column per ID, sorted, so that the order of the calls does not matter. It
// takes in the decks, which may reach beyond the ground.
func (sp *space) plough(g *ground) {
	const far = math.MaxFloat32
	s := span{vec3{float32(g.x), -far, float32(g.z)}, vec3{float32(g.endX), far, float32(g.endZ)}}
	for k := range g.Decks {
		c, h := g.Decks[k].Center, g.Decks[k].HalfExtents
		for _, axis := range [2]int{0, 2} {
			s.lo[axis], s.hi[axis] = min(s.lo[axis], c[axis]-h[axis]), max(s.hi[axis], c[axis]+h[axis])
		}
	}
	i, ok := slices.BinarySearchFunc(sp.ploughed, g.id, func(p ploughed, id uuid.UUID) int { return compareUUID(p.id, id) })
	if !ok {
		sp.ploughed = slices.Insert(sp.ploughed, i, ploughed{g.id, s})
		return
	}
	p := &sp.ploughed[i]
	p.lo, p.hi = vmin(p.lo, s.lo), vmax(p.hi, s.hi)
}

// hashGrounds adds the grounds, by what was hashed of them in SetGround, to
// the state hash. A world without any adds nothing.
func (sp *space) hashGrounds(h *core.StateHasher) {
	if len(sp.grounds) == 0 && len(sp.ploughed) == 0 {
		return
	}
	h.Uint64(uint64(len(sp.grounds)))
	for i := range sp.grounds {
		h.UUID(sp.grounds[i].id)
		h.Uint64(sp.grounds[i].sum)
	}
	h.Uint64(uint64(len(sp.ploughed)))
	for i := range sp.ploughed {
		p := &sp.ploughed[i]
		h.UUID(p.id)
		h.Float32(p.lo[0])
		h.Float32(p.lo[2])
		h.Float32(p.hi[0])
		h.Float32(p.hi[2])
	}
}

// covers reports whether the column at x, z is the ground's, edges included.
func (g *ground) covers(x, z float64) bool {
	return x >= g.x && x <= g.endX && z >= g.z && z <= g.endZ
}

// at returns the height of the surface at x, z, or at the nearest place of
// the ground to it, and its slopes along X and Z there.
func (g *ground) at(x, z float64) (y, sx, sz float64) {
	u := min(max((x-g.x)/g.step, 0), float64(g.Width-1))
	v := min(max((z-g.z)/g.step, 0), float64(g.Depth-1))
	i, j := min(int(u), g.Width-2), min(int(v), g.Depth-2)
	u, v = u-float64(i), v-float64(j)
	y, sx, sz = g.plane(i, j, u >= v)
	return y + float64(sx*u*g.step) + float64(sz*v*g.step), sx, sz
}

// plane returns the plane of one triangle of the cell i, j, the one on its
// +X side if right: the height at the cell's lower corner and the slopes.
func (g *ground) plane(i, j int, right bool) (y, sx, sz float64) {
	k := j*g.Width + i
	h00, h11 := float64(g.Heights[k]), float64(g.Heights[k+g.Width+1])
	if right {
		h := float64(g.Heights[k+1])
		sx, sz = h-h00, h11-h
	} else {
		h := float64(g.Heights[k+g.Width])
		sx, sz = h11-h, h-h00
	}
	return g.y + h00, sx / g.step, sz / g.step
}

// upright is the normal of a surface with the given slopes.
func upright(sx, sz float64) vec3 {
	l := 1 / math.Sqrt(1+float64(sx*sx)+float64(sz*sz))
	return vec3{float32(-sx * l), float32(l), float32(-sz * l)}
}

// way is the bounds of a straight way seen from above.
type way struct{ x0, x1, z0, z1 float64 }

// wayOf bounds the way from o along d, with pad around it.
func wayOf(o, d vec3, dist, pad float32) way {
	dist = min(dist, math.MaxFloat32) // times 0 is 0
	x, z, p := float64(o[0]), float64(o[2]), float64(pad)
	dx, dz := float64(float64(d[0])*float64(dist)), float64(float64(d[2])*float64(dist))
	return way{min(x, x+dx) - p, max(x, x+dx) + p, min(z, z+dz) - p, max(z, z+dz) + p}
}

// crosses rules out most grounds without a division.
func (w *way) crosses(g *ground) bool {
	return w.x1 >= g.x && w.x0 <= g.endX && w.z1 >= g.z && w.z0 <= g.endZ
}

// rayGrounds is ray for the grounds, nearer than best if that is a hit.
func (sp *space) rayGrounds(o, d vec3, maxDist float32, mask uint32, best physics.Hit, found bool) (physics.Hit, bool) {
	w := wayOf(o, d, maxDist, 0)
	for i := range sp.grounds {
		g := &sp.grounds[i]
		if g.Layer&mask == 0 || !w.crosses(g) {
			continue
		}
		t, n, ok := g.rayCast(o, d, maxDist)
		if !ok || (found && (t > best.Distance || (t == best.Distance && !uuidLess(g.id, best.Entity)))) {
			continue
		}
		best, found = physics.Hit{Entity: g.id, Point: madd(o, d, t), Normal: n, Distance: t}, true
	}
	return best, found
}

// rayCast returns where a ray from o along the unit direction d enters the
// ground within maxDist. It walks the cells under the ray, and steps over
// the bands whose heights it passes above. A ray that starts below the
// surface hits at 0, with the normal facing back along it.
func (g *ground) rayCast(o, d vec3, maxDist float32) (float32, vec3, bool) {
	ox, oy, oz := float64(o[0])-g.x, float64(o[1]), float64(o[2])-g.z
	dx, dy, dz := float64(d[0]), float64(d[1]), float64(d[2])
	// The stretch over the rectangle and not above the highest sample. side
	// is the wall it comes in through, if it does.
	t, end := 0.0, float64(maxDist)
	var side vec3
	for axis, a := range [2][3]float64{{ox, dx, g.endX - g.x}, {oz, dz, g.endZ - g.z}} {
		if a[1] == 0 {
			if !(a[0] >= 0 && a[0] <= a[2]) {
				return 0, vec3{}, false
			}
			continue
		}
		in, out, s := -a[0]/a[1], (a[2]-a[0])/a[1], float32(-1)
		if in > out {
			in, out, s = out, in, 1
		}
		if in > t {
			t, side = in, vec3{}
			side[2*axis] = s
		}
		end = min(end, out)
	}
	if up := g.top - oy; dy < 0 {
		if in := up / dy; in > t {
			t, side = in, vec3{}
		}
	} else if dy > 0 {
		end = min(end, up/dy)
	} else if up < 0 {
		return 0, vec3{}, false
	}
	if !(t <= end) {
		return 0, vec3{}, false
	}
	i, j := g.cell(ox+float64(dx*t), g.Width), g.cell(oz+float64(dz*t), g.Depth)
	from := t
	for seen := -1; ; {
		b := j/bandCells*g.across + i/bandCells
		if b != seen {
			seen = b
			nx, nz := crossing(i/bandCells, bandCells*g.step, ox, dx), crossing(j/bandCells, bandCells*g.step, oz, dz)
			out := min(nx, nz, end)
			// Lowest where it comes in or where it goes out.
			if low := oy + float64(dy*t); min(low, low+float64(dy*(out-t))) > g.y+float64(g.bands[b].hi) {
				if out >= end {
					return 0, vec3{}, false
				}
				t = out
				ci, cj := i/bandCells*bandCells, j/bandCells*bandCells
				if nx <= nz {
					i = ci + bandCells
					if dx < 0 {
						i = ci - 1
					}
					j = min(max(g.cell(oz+float64(dz*t), g.Depth), cj), cj+bandCells-1)
				} else {
					j = cj + bandCells
					if dz < 0 {
						j = cj - 1
					}
					i = min(max(g.cell(ox+float64(dx*t), g.Width), ci), ci+bandCells-1)
				}
				if i < 0 || j < 0 || i > g.Width-2 || j > g.Depth-2 {
					return 0, vec3{}, false
				}
				continue
			}
		}
		nx, nz := crossing(i, g.step, ox, dx), crossing(j, g.step, oz, dz)
		out := min(nx, nz, end)
		// Over the cell's two triangles in turn: they meet where the ray is
		// as far into the cell along X as along Z.
		lead := (ox - float64(float64(i)*g.step)) - (oz - float64(float64(j)*g.step))
		mid, right := out, lead+float64((dx-dz)*t) > 0 || (lead+float64((dx-dz)*t) == 0 && dx >= dz)
		if dx != dz {
			if m := -lead / (dx - dz); m > t && m < out {
				mid = m
			}
		}
		for leg := range 2 {
			a, z := t, mid
			if leg == 1 {
				if mid == out {
					break
				}
				a, z, right = mid, out, !right
			}
			y, sx, sz := g.plane(i, j, right)
			// The height above the triangle's plane, and how it changes.
			above := oy + float64(dy*a) - y -
				float64(sx*(ox+float64(dx*a)-float64(float64(i)*g.step))) - float64(sz*(oz+float64(dz*a)-float64(float64(j)*g.step)))
			fall := float64(sx*dx) + float64(sz*dz) - dy
			switch {
			case a == 0 && above < 0:
				return 0, neg(d), true
			case a == from && above < -seam && side != (vec3{}):
				return float32(a), side, true
			case above < 0 || (above == 0 && fall > 0):
				return float32(a), facingBack(upright(sx, sz), d), true
			case fall > 0:
				if hit := a + above/fall; hit <= z {
					return float32(hit), upright(sx, sz), true
				}
			}
		}
		if out >= end {
			return 0, vec3{}, false
		}
		t = out
		if nx <= nz {
			i++
			if dx < 0 {
				i -= 2
			}
		} else {
			j++
			if dz < 0 {
				j -= 2
			}
		}
		if i < 0 || j < 0 || i > g.Width-2 || j > g.Depth-2 {
			return 0, vec3{}, false
		}
	}
}

// facingBack returns the normal n, or the way back along d if n does not
// face it, as on the upper rim of a side.
func facingBack(n, d vec3) vec3 {
	if dot(n, d) < 0 {
		return n
	}
	return neg(d)
}

// cell returns the cell of a row of n samples that holds the place x.
func (g *ground) cell(x float64, n int) int {
	return int(min(max(x/g.step, 0), float64(n-2)))
}

// crossing returns when a ray at o + d*t leaves the k-th of a row of cells
// of the given size.
func crossing(k int, size, o, d float64) float64 {
	switch {
	case d > 0:
		return (float64(float64(k+1)*size) - o) / d
	case d < 0:
		return (float64(float64(k)*size) - o) / d
	}
	return math.Inf(1)
}

// refreshDecks publishes a complete set of finite solids immediately,
// including for queries between SetGround and the next simulation step.
// Leave the component keys alone. Rebuilding those also calls addDecks.
func (sp *space) refreshDecks() {
	sp.statics = slices.DeleteFunc(sp.statics, func(s shape) bool { return s.deck })
	sp.hasDecks = false
	for i := range sp.grounds {
		if len(sp.grounds[i].Decks) > 0 {
			sp.hasDecks = true
			break
		}
	}
	sp.addDecks()
	sp.tree.build(sp.statics)
	sp.rebuilt++
}

func (sp *space) addDecks() {
	if !sp.hasDecks {
		return
	}
	for i := range sp.grounds {
		g := &sp.grounds[i]
		for _, d := range g.Decks {
			s := shape{id: d.ID, box: true, deck: true, layer: g.Layer, mask: physics.AllLayers, center: d.Center, half: d.HalfExtents, rot: quat{W: 1}}
			s.bounds()
			sp.statics = append(sp.statics, s)
		}
	}
	slices.SortStableFunc(sp.statics, byID)
}
