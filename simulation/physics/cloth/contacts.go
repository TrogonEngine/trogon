//god3:sim

package cloth

import "math"

const smallNet = 192

// Solver retains the spatial index between projections. It stores indices,
// never references to particle slices. Each pass rebuilds the index.
type Solver struct {
	heads  []int
	points []entry
}

type cell [3]int
type entry struct {
	key  cell
	next int
}

func key(p V, scale float32) cell {
	return cell{int(math.Floor(float64(p[0] * scale))), int(math.Floor(float64(p[1] * scale))), int(math.Floor(float64(p[2] * scale)))}
}

func (s *Solver) bucket(c cell) int {
	return (c[0]*73856093 ^ c[1]*19349663 ^ c[2]*83492791) & (len(s.heads) - 1)
}

func (s *Solver) index(pos []V, scale float32) {
	if len(s.points) < len(pos) {
		n := 1
		for n < len(pos) {
			n *= 2
		}
		s.points = make([]entry, n)
		s.heads = make([]int, n*2)
	} else {
		clear(s.heads)
	}
	// Zero is an empty list. Prepend in reverse for a stable traversal.
	for i := len(pos) - 1; i >= 0; i-- {
		k := key(pos[i], scale)
		b := s.bucket(k)
		s.points[i] = entry{k, s.heads[b]}
		s.heads[b] = i + 1
	}
}

// Each vertex occupies exactly one cell, even when a query covers several
// colliding buckets. A giant stretched face falls back to a bounded scan.
func (s *Solver) query(lo, hi cell, count int, visit func(int)) {
	ncells := float64(hi[0]-lo[0]+1) * float64(hi[1]-lo[1]+1) * float64(hi[2]-lo[2]+1)
	if ncells > float64(count) {
		for i := range count {
			visit(i)
		}
		return
	}
	for x := lo[0]; x <= hi[0]; x++ {
		for y := lo[1]; y <= hi[1]; y++ {
			for z := lo[2]; z <= hi[2]; z++ {
				k := cell{x, y, z}
				for h := s.heads[s.bucket(k)]; h != 0; {
					p := s.points[h-1]
					if p.key == k {
						visit(h - 1)
					}
					h = p.next
				}
			}
		}
	}
}

// A new row often clears all earlier particles. Keep the highest Y before
// that row as a conservative bound, even for panels which are not ordered.
// Check for the first contact without modifying the net. Once points can
// move, resume the original traversal from that particle in the same order.
func smallContacts(pos []V, pinned []bool, gap float32) {
	high := float32(-math.MaxFloat32)
	squared := gap * gap
	before, row := high, 0
	for i := range pos {
		p := &pos[i]
		y := p[1]
		if y-high >= gap {
			row, before, high = i, high, y
			continue
		}
		first := 0
		if y-before >= gap {
			first = row
		}
		for j := first; j < i; j++ {
			q := &pos[j]
			dx := q[0] - p[0]
			if dx*dx >= squared {
				continue
			}
			if dy := q[1] - y; float32(math.Abs(float64(dy))) < gap {
				dz := q[2] - p[2]
				if float32(dx*dx)+float32(dy*dy)+float32(dz*dz) >= squared {
					continue
				}
				resolveSmallContacts(pos, pinned, gap, i)
				return
			}
		}
		if y > high {
			high = y
		}
	}
}

func resolveSmallContacts(pos []V, pinned []bool, gap float32, start int) {
	for i := start; i < len(pos); i++ {
		for j := 0; j < i; j++ {
			if pos[i][1]-pos[j][1] < gap && pos[j][1]-pos[i][1] < gap {
				particle(pos, pinned, i, j, gap)
			}
		}
	}
}

func (s *Solver) contacts(pos []V, pinned []bool, faces [][3]int, gap float32) {
	r := V{gap, gap, gap}
	if len(pos) <= smallNet {
		smallContacts(pos, pinned, gap)
	} else {
		scale := .5 / gap
		s.index(pos, scale)
		for i, p := range pos {
			s.query(key(sub(p, r), scale), key(add(p, r), scale), len(pos), func(j int) {
				if j < i {
					particle(pos, pinned, i, j, gap)
				}
			})
		}
	}
	if len(faces) == 0 || len(pos) <= 128 && len(faces) >= 32 && clearPanel(pos, faces, gap) {
		return
	}
	s.faceContacts(pos, pinned, faces, gap)
}

func (s *Solver) faceContacts(pos []V, pinned []bool, faces [][3]int, gap float32) {
	// Use typical edge size for the triangle grid, independent of the
	// thickness. A thin sail can have hundreds of thicknesses per edge.
	var sum float32
	for _, f := range faces {
		sum += length(sub(pos[f[1]], pos[f[0]]))
	}
	scale := 1 / max(gap*2, sum/float32(len(faces)))
	s.index(pos, scale)
	for _, f := range faces {
		a, b, c := pos[f[0]], pos[f[1]], pos[f[2]]
		var lo, hi V
		for d := range 3 {
			lo[d] = min(a[d], b[d], c[d]) - gap
			hi[d] = max(a[d], b[d], c[d]) + gap
		}
		s.query(key(lo, scale), key(hi, scale), len(pos), func(i int) {
			if i == f[0] || i == f[1] || i == f[2] {
				return
			}
			// Neighbouring fabric usually shares a cell but sits outside
			// this panel's thickness. Avoid a barycentric solve for it.
			p := pos[i]
			for axis := range 3 {
				if p[axis] < lo[axis] || p[axis] > hi[axis] {
					return
				}
			}
			faceContact(pos, pinned, i, f, gap)
		})
	}
}

// closest gives barycentric weights of the closest point in the triangle,
// including its edge regions. The caller has excluded degenerate faces.
func closest(p, a, b, c V) V {
	ab, ac, ap := sub(b, a), sub(c, a), sub(p, a)
	d1, d2 := dot(ab, ap), dot(ac, ap)
	if d1 <= 0 && d2 <= 0 {
		return V{1, 0, 0}
	}
	bp := sub(p, b)
	d3, d4 := dot(ab, bp), dot(ac, bp)
	if d3 >= 0 && d4 <= d3 {
		return V{0, 1, 0}
	}
	vc := float32(d1*d4) - float32(d3*d2)
	if vc <= 0 && d1 >= 0 && d3 <= 0 {
		t := d1 / (d1 - d3)
		return V{1 - t, t, 0}
	}
	cp := sub(p, c)
	d5, d6 := dot(ab, cp), dot(ac, cp)
	if d6 >= 0 && d5 <= d6 {
		return V{0, 0, 1}
	}
	vb := float32(d5*d2) - float32(d1*d6)
	if vb <= 0 && d2 >= 0 && d6 <= 0 {
		t := d2 / (d2 - d6)
		return V{1 - t, 0, t}
	}
	va := float32(d3*d6) - float32(d5*d4)
	if va <= 0 && d4 >= d3 && d5 >= d6 {
		t := (d4 - d3) / ((d4 - d3) + (d5 - d6))
		return V{0, 1 - t, t}
	}
	return scale(V{va, vb, vc}, 1/(va+vb+vc))
}

func faceOverlap(pos []V, i int, f [3]int, gap float32) (n, w, d V, hit bool) {
	a, b, c := pos[f[0]], pos[f[1]], pos[f[2]]
	n = cross(sub(b, a), sub(c, a))
	if dot(n, n) < 1e-18 {
		return
	}
	w = closest(pos[i], a, b, c)
	d = sub(pos[i], madd(madd(scale(a, w[0]), b, w[1]), c, w[2]))
	if dot(d, d) >= gap*gap {
		return
	}
	return n, w, d, true
}

func faceContact(pos []V, pinned []bool, i int, f [3]int, gap float32) {
	n, w, d, hit := faceOverlap(pos, i, f, gap)
	if !hit {
		return
	}
	// Equal inverse masses for free nodes. Weight each correction by the
	// gradient of signed separation to avoid translating the whole net.
	var inv float32
	if !pinned[i] {
		inv = 1
	}
	for k, j := range f {
		if !pinned[j] {
			inv += float32(w[k] * w[k])
		}
	}
	if inv < 1e-8 {
		return
	}
	dist := length(d)
	if dist > 1e-7 {
		n = scale(d, 1/dist)
	} else {
		n = normalize(n)
	}
	corr := scale(n, (gap-dist)/inv)
	if !pinned[i] {
		pos[i] = add(pos[i], corr)
	}
	for k, j := range f {
		if !pinned[j] {
			pos[j] = madd(pos[j], corr, -w[k])
		}
	}
}
