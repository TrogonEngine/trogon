//god3:sim

package cloth

import (
	"math"
	"math/bits"
)

// Up to 128 particles fit in two machine words. Prefix masks give a
// constant-time interval query on each of the two widest axes. The third
// axis and exact triangle distance are checked only for the intersection.
type panelBins [65][2]uint64

func panelBin(x, origin, scale float32) int {
	return int(min(63, max(0, (x-origin)*scale)))
}

// This is a read-only rejection pass. As soon as a contact might move
// a point, fall back to the usual grid from the start, preserving the
// order of projections and the original per-pass grid snapshot.
func clearPanel(pos []V, faces [][3]int, gap float32) bool {
	lo, hi := pos[0], pos[0]
	for _, p := range pos[1:] {
		for j := range 3 {
			lo[j] = min(lo[j], p[j])
			hi[j] = max(hi[j], p[j])
		}
	}
	span := sub(hi, lo)
	x, y, z := 0, 1, 2
	if span[0] < span[2] {
		x, z = z, x
	}
	if span[1] < span[z] {
		y, z = z, y
	}
	sx, sy := 63/max(span[x], gap), 63/max(span[y], gap)
	// Stay on the grid for unrepresentable scales.
	if !(sx > 0 && sy > 0 && sx <= math.MaxFloat32 && sy <= math.MaxFloat32) {
		return false
	}
	var u, v panelBins
	for i, p := range pos {
		bit := uint64(1) << (i & 63)
		u[1+panelBin(p[x], lo[x], sx)][i>>6] |= bit
		v[1+panelBin(p[y], lo[y], sy)][i>>6] |= bit
	}
	for i := 1; i < len(u); i++ {
		u[i][0] |= u[i-1][0]
		u[i][1] |= u[i-1][1]
		v[i][0] |= v[i-1][0]
		v[i][1] |= v[i-1][1]
	}
	for _, f := range faces {
		a, b, c := pos[f[0]], pos[f[1]], pos[f[2]]
		left, right := min(a[x], b[x], c[x])-gap, max(a[x], b[x], c[x])+gap
		low, high := min(a[y], b[y], c[y])-gap, max(a[y], b[y], c[y])+gap
		l, r := &u[panelBin(left, lo[x], sx)], &u[1+panelBin(right, lo[x], sx)]
		d, t := &v[panelBin(low, lo[y], sy)], &v[1+panelBin(high, lo[y], sy)]
		for k := range 2 {
			for mask := (r[k] ^ l[k]) & (t[k] ^ d[k]); mask != 0; mask &= mask - 1 {
				i := 64*k + bits.TrailingZeros64(mask)
				if i == f[0] || i == f[1] || i == f[2] {
					continue
				}
				p := pos[i]
				if p[x] < left || p[x] > right || p[y] < low || p[y] > high ||
					p[z] < min(a[z], b[z], c[z])-gap || p[z] > max(a[z], b[z], c[z])+gap {
					continue
				}
				if _, _, _, hit := faceOverlap(pos, i, f, gap); hit {
					return false
				}
			}
		}
	}
	return true
}
