package vec

import "math"

// Spheres stores centres and nonnegative radii in separate slices of equal
// length. Pack once in draw order to reuse the data for many light frusta.
type Spheres struct {
	X, Y, Z, Radius []float32
}

// SphereMask marks the spheres which are not wholly outside any plane.
// Bit i%8 of visible[i/8] corresponds to sphere i. Extra bits are zero,
// extra bytes are untouched. Plane normals need not have unit length.
// As with CullAABBs, a zero or unordered distance never rejects a sphere.
// For presentation only.
func SphereMask(visible []byte, planes []Plane, s Spheres) {
	sphereMask(visible, planes, s, AVX2())
}

// SphereMaskScalar is the portable reference for [SphereMask].
func SphereMaskScalar(visible []byte, planes []Plane, s Spheres) {
	sphereMask(visible, planes, s, false)
}

func sphereMask(out []byte, planes []Plane, s Spheres, vector bool) {
	xs, ys, zs, rs := s.X, s.Y, s.Z, s.Radius
	n := len(xs)
	if len(ys) != n || len(zs) != n || len(rs) != n || len(out) < (n+7)/8 {
		panic("vec: SphereMask: inconsistent lengths")
	}
	mask := out[:(n+7)/8]
	for i := range mask {
		mask[i] = 255
	}
	if tail := n % 8; tail != 0 && len(mask) > 0 {
		mask[len(mask)-1] = (1 << tail) - 1
	}
	for _, p := range planes {
		length := float32(math.Sqrt(float64(float32(p.X*p.X) + float32(p.Y*p.Y) + float32(p.Z*p.Z))))
		i := 0
		if vector {
			planeSpheres(mask, s, p, -length)
			i = n - n%8
		}
		for ; i < n; i++ {
			if i < 0 || i/8 >= len(mask) {
				panic("vec: short sphere mask")
			}
			d := float32(xs[i]*p.X) + float32(ys[i]*p.Y) + float32(zs[i]*p.Z) + p.D
			if d < -length*rs[i] {
				mask[i/8] &^= 1 << uint(i%8)
			}
		}
	}
}
