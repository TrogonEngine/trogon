//go:build !goexperiment.simd || !amd64

package vec

// AVX2 reports whether this binary can use its AVX2 kernels on this CPU.
func AVX2() bool { return false }

// AVX512 reports whether this binary can use AVX-512 kernels on this CPU.
func AVX512() bool { return false }

// Unreachable when AVX2 is a constant false.
func planeSpheres([]byte, Spheres, Plane, float32)  {}
func frustumBlocks([]byte, Spheres, *SphereFrustum) {}
func cullBoxes(v []uint32, p []Plane, b AABBs) int  { return CullAABBsScalar(v, p, b) }
