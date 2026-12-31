//go:build goexperiment.simd

package vec

import "simd/archsimd"

const blendWidth = 4

// NEON reports whether the binary includes ARM64 vector kernels.
func NEON() bool { return true }

// Blend and LerpTransforms validate lengths before calling this helper.
// Load both inputs before writing so dst can safely alias either input.
func blendBlocks(dst, a, b []float32, u, v float32) {
	n := len(dst)
	if len(a) != n || len(b) != n {
		panic("vec: Blend: slices differ in length")
	}
	a, b = a[:n:n], b[:n:n]
	x, y := archsimd.BroadcastFloat32x4(u), archsimd.BroadcastFloat32x4(v)
	i := 0
	for ; i <= n-4; i += 4 {
		left := archsimd.LoadFloat32x4(a[i : i+4]).Mul(x)
		right := archsimd.LoadFloat32x4(b[i : i+4]).Mul(y)
		left.Add(right).Store(dst[i : i+4])
	}
	for ; uint(i) < uint(n); i++ {
		dst[i] = float32(a[i]*u) + float32(b[i]*v)
	}
}

func mixBlocks(dst, src []float32, gain float32) {
	if len(src) != len(dst) {
		panic("vec: MixInto: dst and src differ in length")
	}
	src = src[:len(dst):len(dst)]
	g := archsimd.BroadcastFloat32x4(gain)
	i := 0
	for ; i <= len(dst)-4; i += 4 {
		v := archsimd.LoadFloat32x4(src[i : i+4]).Mul(g)
		archsimd.LoadFloat32x4(dst[i : i+4]).Add(v).Store(dst[i : i+4])
	}
	for ; uint(i) < uint(len(dst)); i++ {
		dst[i] += float32(src[i] * gain)
	}
}
