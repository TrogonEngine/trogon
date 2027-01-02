package vec

import "math"

// SphereFrustum holds up to six planes. Prepare it once per projection
// and reuse it across disjoint instance ranges. Its zero value accepts
// every sphere. All fields are immutable after construction.
type SphereFrustum struct {
	planes [6]Plane
	scales [6]float32
	count  int
	wide   bool
}

// PrepareSphereFrustum copies planes so callers can reuse their scratch.
// For more than six planes, use SphereMask.
func PrepareSphereFrustum(planes []Plane) SphereFrustum {
	if len(planes) > 6 {
		panic("vec: more than six frustum planes")
	}
	f := SphereFrustum{count: len(planes), wide: AVX2()}
	copy(f.planes[:], planes)
	for i, p := range planes {
		f.scales[i] = -float32(math.Sqrt(float64(float32(p.X*p.X) + float32(p.Y*p.Y) + float32(p.Z*p.Z))))
	}
	return f
}

// Mask has the same bit layout and boundary rules as SphereMask. Input
// slices may overlap each other. The destination must be independent.
func (f *SphereFrustum) Mask(out []byte, s Spheres) {
	xs, ys, zs, rs := s.X, s.Y, s.Z, s.Radius
	n := len(xs)
	if len(ys) != n || len(zs) != n || len(rs) != n || len(out) < (n+7)/8 {
		panic("vec: SphereFrustum.Mask: inconsistent lengths")
	}
	if uint(f.count) > uint(len(f.planes)) {
		panic("vec: invalid frustum plane count")
	}
	planes := f.planes[:f.count]
	mask := out[:(n+7)/8]
	i := 0
	if f.wide && n >= 8 {
		frustumBlocks(mask, s, f)
		i = n &^ 7
	}
	for ; i < n; i++ {
		if i < 0 || i/8 >= len(mask) {
			panic("vec: short sphere mask")
		}
		if i&7 == 0 {
			mask[i/8] = 0
		}
		visible := true
		for j, p := range planes {
			d := float32(xs[i]*p.X) + float32(ys[i]*p.Y) + float32(zs[i]*p.Z) + p.D
			if d < f.scales[j]*rs[i] {
				visible = false
				break
			}
		}
		if visible {
			mask[i/8] |= 1 << uint(i&7)
		}
	}
}
