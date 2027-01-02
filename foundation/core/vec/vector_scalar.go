//go:build !goexperiment.simd || (!amd64 && !arm64)

package vec

const blendWidth = 8

// NEON reports whether the binary includes ARM64 vector kernels.
func NEON() bool { return false }

func mixBlocks(dst, src []float32, g float32)       { MixIntoScalar(dst, src, g) }
func mulColumns(dst, a, b []Mat4)                   { MulMat4BatchScalar(dst, a, b) }
func mulAffineColumns(dst, a, b []Mat4)             { BuildJointPaletteScalar(dst, a, b) }
func blendBlocks(dst, a, b []float32, u, v float32) { BlendScalar(dst, a, b, u, v) }
func directionBlocks(dx, dy, dz, sx, sy, sz []float32, m Mat3) {
	TransformDirectionsScalar(Vec3s{dx, dy, dz}, Vec3s{sx, sy, sz}, m)
}
