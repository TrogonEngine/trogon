package vec

// This file selects the tier behind each kernel's unsuffixed name. Only the
// scalar tier exists, so every kernel forwards to its reference and the file
// carries no build tag. When a vector tier is added in files tagged
// goexperiment.simd, tag this file !goexperiment.simd: the signatures below
// are the contract those files implement.

// CullAABBs is [CullAABBsScalar] on the fastest tier built in. Not for
// simulation code.
func CullAABBs(visible []uint32, planes []Plane, boxes AABBs) int {
	return CullAABBsScalar(visible, planes, boxes)
}

// MulMat4Batch is [MulMat4BatchScalar] on the fastest tier built in. Not for
// simulation code.
func MulMat4Batch(dst, a, b []Mat4) {
	MulMat4BatchScalar(dst, a, b)
}

// BuildJointPalette is [BuildJointPaletteScalar] on the fastest tier built
// in. Not for simulation code.
func BuildJointPalette(palette, joints, inverseBind []Mat4) {
	BuildJointPaletteScalar(palette, joints, inverseBind)
}

// LerpTransforms is [LerpTransformsScalar] on the fastest tier built in. Not
// for simulation code.
func LerpTransforms(dst, a, b Transforms, t float32) {
	LerpTransformsScalar(dst, a, b, t)
}

// MixInto is [MixIntoScalar] on the fastest tier built in. Not for
// simulation code.
func MixInto(dst, src []float32, gain float32) {
	MixIntoScalar(dst, src, gain)
}
