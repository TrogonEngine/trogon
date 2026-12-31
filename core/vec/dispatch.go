package vec

// CullAABBs is [CullAABBsScalar] on the fastest tier built in. Not for
// simulation code.
func CullAABBs(visible []uint32, planes []Plane, boxes AABBs) int {
	if n := len(boxes.MinX); AVX2() && n >= 8 && boxes.uniform() && len(visible) >= n {
		return cullBoxes(visible[:n], planes, boxes)
	}
	return CullAABBsScalar(visible, planes, boxes)
}

// MulMat4Batch is [MulMat4BatchScalar] on the fastest tier built in. Not for
// simulation code.
func MulMat4Batch(dst, a, b []Mat4) {
	if AVX2() || NEON() {
		mulColumns(dst, a, b)
		return
	}
	MulMat4BatchScalar(dst, a, b)
}

// BuildJointPalette is [BuildJointPaletteScalar] on the fastest tier built
// in. Not for simulation code.
func BuildJointPalette(palette, joints, inverseBind []Mat4) {
	if AVX2() || NEON() {
		mulAffineColumns(palette, joints, inverseBind)
		return
	}
	BuildJointPaletteScalar(palette, joints, inverseBind)
}

// LerpTransforms is [LerpTransformsScalar] on the fastest tier built in. Not
// for simulation code.
func LerpTransforms(dst, a, b Transforms, t float32) {
	if dst.Len() < blendWidth || !(AVX2() || NEON()) {
		LerpTransformsScalar(dst, a, b, t)
		return
	}
	if prepareTransforms(dst, a, b, t) {
		return
	}
	u := 1 - t
	blendBlocks(dst.PosX, a.PosX, b.PosX, u, t)
	blendBlocks(dst.PosY, a.PosY, b.PosY, u, t)
	blendBlocks(dst.PosZ, a.PosZ, b.PosZ, u, t)
	blendBlocks(dst.ScaleX, a.ScaleX, b.ScaleX, u, t)
	blendBlocks(dst.ScaleY, a.ScaleY, b.ScaleY, u, t)
	blendBlocks(dst.ScaleZ, a.ScaleZ, b.ScaleZ, u, t)
	nlerp(dst, a, b, u, t)
}

// Blend writes a[i]*u + b[i]*v to dst, automatically choosing the
// available vector width. Products are rounded separately. For a linear
// interpolation, use weights 1-t and t. All slices must have equal length.
// Either input may be dst. Other overlaps are unsupported.
func Blend(dst, a, b []float32, u, v float32) {
	if len(a) != len(dst) || len(b) != len(dst) {
		panic("vec: Blend: slices differ in length")
	}
	if (AVX2() || NEON()) && len(dst) >= blendWidth {
		blendBlocks(dst, a, b, u, v)
		return
	}
	lerp(dst, a, b, u, v)
}

// MixInto is [MixIntoScalar] on the fastest tier built in. Not for
// simulation code.
func MixInto(dst, src []float32, gain float32) {
	if AVX2() || NEON() {
		mixBlocks(dst, src, gain)
		return
	}
	MixIntoScalar(dst, src, gain)
}
