//go:build goexperiment.simd

package vec

import "simd/archsimd"

const blendWidth = 8

// NEON reports whether the binary includes ARM64 vector kernels.
func NEON() bool { return false }

// AVX2 reports whether this binary can use its AVX2 kernels on this CPU.
func AVX2() bool { return archsimd.X86.AVX2() }

// AVX512 reports whether this binary can use AVX-512 kernels on this CPU.
func AVX512() bool { return AVX2() && archsimd.X86.AVX512() }

// The caller has validated all three lengths. Each block loads both
// sources before writing, including when an input aliases the output.
func blendBlocks(dst, a, b []float32, u, v float32) {
	n := len(dst)
	if len(a) != n || len(b) != n {
		panic("vec: Blend: slices differ in length")
	}
	a, b = a[:n:n], b[:n:n]
	i := 0
	if n >= 16 && AVX512() {
		x, y := archsimd.BroadcastFloat32x16(u), archsimd.BroadcastFloat32x16(v)
		for ; i <= n-16; i += 16 {
			left := archsimd.LoadFloat32x16(a[i : i+16]).Mul(x)
			right := archsimd.LoadFloat32x16(b[i : i+16]).Mul(y)
			left.Add(right).Store(dst[i : i+16])
		}
	}
	if i >= 0 && i <= n-8 {
		x, y := archsimd.BroadcastFloat32x8(u), archsimd.BroadcastFloat32x8(v)
		for ; i <= n-8; i += 8 {
			left := archsimd.LoadFloat32x8(a[i : i+8]).Mul(x)
			right := archsimd.LoadFloat32x8(b[i : i+8]).Mul(y)
			left.Add(right).Store(dst[i : i+8])
		}
	}
	for ; uint(i) < uint(n); i++ {
		dst[i] = float32(a[i]*u) + float32(b[i]*v)
	}
}

// Round each product before adding, in the scalar order. In particular,
// never contract the plane test: a last-bit change can hide a caster.
func planeSpheres(mask []byte, s Spheres, p Plane, radiusScale float32) {
	x, y := archsimd.BroadcastFloat32x8(p.X), archsimd.BroadcastFloat32x8(p.Y)
	z, d := archsimd.BroadcastFloat32x8(p.Z), archsimd.BroadcastFloat32x8(p.D)
	r := archsimd.BroadcastFloat32x8(radiusScale)
	xs, ys, zs, rs := s.X, s.Y, s.Z, s.Radius
	n := len(xs)
	if len(ys) != n || len(zs) != n || len(rs) != n {
		panic("vec: bad sphere lengths")
	}
	// Matching capacities let the compiler prove each eight-element load
	// is in range from the single loop bound. Same for boxes and mixing.
	ys, zs, rs = ys[:n:n], zs[:n:n], rs[:n:n]
	for i := 0; i <= n-8; i += 8 {
		if i/8 >= len(mask) {
			panic("vec: short sphere mask")
		}
		dist := archsimd.LoadFloat32x8(xs[i : i+8]).Mul(x)
		dist = dist.Add(archsimd.LoadFloat32x8(ys[i : i+8]).Mul(y))
		dist = dist.Add(archsimd.LoadFloat32x8(zs[i : i+8]).Mul(z)).Add(d)
		limit := archsimd.LoadFloat32x8(rs[i : i+8]).Mul(r)
		mask[i/8] &^= dist.Less(limit).ToBits()
	}
}

// Keep four input vectors live across the planes. A rejected group of
// eight needs no more work for this projection. As in planeSpheres the
// products are rounded separately, including at exact contact.
func frustumBlocks(mask []byte, s Spheres, f *SphereFrustum) {
	xs, ys, zs, rs := s.X, s.Y, s.Z, s.Radius
	n := len(xs)
	if len(ys) != n || len(zs) != n || len(rs) != n || uint(f.count) > uint(len(f.planes)) {
		panic("vec: invalid frustum inputs")
	}
	ys, zs, rs = ys[:n:n], zs[:n:n], rs[:n:n]
	planes := f.planes[:f.count]
	for i := 0; i <= n-8; i += 8 {
		if i/8 >= len(mask) {
			panic("vec: short sphere mask")
		}
		x := archsimd.LoadFloat32x8(xs[i : i+8])
		y := archsimd.LoadFloat32x8(ys[i : i+8])
		z := archsimd.LoadFloat32x8(zs[i : i+8])
		r := archsimd.LoadFloat32x8(rs[i : i+8])
		visible := uint8(255)
		for j, p := range planes {
			d := x.Mul(archsimd.BroadcastFloat32x8(p.X))
			d = d.Add(y.Mul(archsimd.BroadcastFloat32x8(p.Y)))
			d = d.Add(z.Mul(archsimd.BroadcastFloat32x8(p.Z))).Add(archsimd.BroadcastFloat32x8(p.D))
			limit := r.Mul(archsimd.BroadcastFloat32x8(f.scales[j]))
			visible &^= d.Less(limit).ToBits()
			if visible == 0 {
				break
			}
		}
		mask[i/8] = visible
	}
}

func cullBoxes(mask []uint32, planes []Plane, boxes AABBs) int {
	for i := range mask {
		mask[i] = 1
	}
	for _, p := range planes {
		xs, ys, zs := boxes.support(p)
		planeBoxes(mask, xs, ys, zs, p)
	}
	count := 0
	for i, m := range mask {
		if m != 0 && uint(count) < uint(len(mask)) {
			mask[count] = uint32(i)
			count++
		}
	}
	return count
}

func planeBoxes(mask []uint32, xs, ys, zs []float32, p Plane) {
	x, y := archsimd.BroadcastFloat32x8(p.X), archsimd.BroadcastFloat32x8(p.Y)
	z, d := archsimd.BroadcastFloat32x8(p.Z), archsimd.BroadcastFloat32x8(p.D)
	n := len(mask)
	if len(xs) != n || len(ys) != n || len(zs) != n {
		panic("vec: bad box lengths")
	}
	xs, ys, zs = xs[:n:n], ys[:n:n], zs[:n:n]
	for i := 0; i <= n-8; i += 8 {
		dist := archsimd.LoadFloat32x8(xs[i : i+8]).Mul(x)
		dist = dist.Add(archsimd.LoadFloat32x8(ys[i : i+8]).Mul(y))
		dist = dist.Add(archsimd.LoadFloat32x8(zs[i : i+8]).Mul(z)).Add(d)
		outside := dist.Less(archsimd.Float32x8{}).ToInt32x8().AsUint32x8()
		archsimd.LoadUint32x8(mask[i : i+8]).AndNot(outside).Store(mask[i : i+8])
	}
	for i := n - n%8; i < n; i++ {
		if float32(xs[i]*p.X)+float32(ys[i]*p.Y)+float32(zs[i]*p.Z)+p.D < 0 {
			mask[i] = 0
		}
	}
}

func mixBlocks(dst, src []float32, gain float32) {
	g := archsimd.BroadcastFloat32x8(gain)
	if len(src) != len(dst) {
		panic("vec: MixInto: dst and src differ in length")
	}
	src = src[:len(dst):len(dst)]
	for i := 0; i <= len(dst)-8; i += 8 {
		v := archsimd.LoadFloat32x8(src[i : i+8]).Mul(g)
		archsimd.LoadFloat32x8(dst[i : i+8]).Add(v).Store(dst[i : i+8])
	}
	for i := len(dst) - len(dst)%8; i < len(dst); i++ {
		dst[i] += float32(src[i] * gain)
	}
}
