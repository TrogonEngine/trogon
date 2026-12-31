package vec

import "math"

// The scalar reference tier. Every product that feeds a sum is written
// float32(x*y) so that it cannot be fused into a multiply-add; see the
// package documentation before changing any expression here.

// CullAABBsScalar tests every box against every plane and writes the indices
// of the boxes that pass to visible, in ascending order. It returns how many
// it wrote.
//
// A box passes unless it lies entirely outside some plane, so a box that
// straddles or touches a plane passes. For a view frustum this is the usual
// conservative test: nothing visible is culled, and a box near a frustum
// corner may pass although it is outside. With no planes every box passes.
// NaN never culls: a plane distance that comes out NaN counts as inside.
//
// visible must have room for every box, len(visible) >= boxes.Len(), and the
// six box slices must have equal lengths. Elements of visible from the
// returned count up to boxes.Len() are left with unspecified values;
// elements past boxes.Len() are not touched.
func CullAABBsScalar(visible []uint32, planes []Plane, boxes AABBs) int {
	if !boxes.uniform() {
		panic("vec: CullAABBs: the AABBs slices differ in length")
	}
	n := boxes.Len()
	if len(visible) < n {
		panic("vec: CullAABBs: visible is shorter than the number of boxes")
	}
	// visible doubles as the pass/fail mask until the final compaction, so
	// the kernel needs no scratch memory.
	mask := visible[:n]
	for i := range mask {
		mask[i] = 1
	}
	for _, p := range planes {
		xs, ys, zs := boxes.support(p)
		cullPlane(mask, xs, ys, zs, p)
	}
	count := 0
	for i, m := range mask {
		if m != 0 {
			// count <= i, so this never overwrites a mask entry not yet read.
			mask[count] = uint32(i)
			count++
		}
	}
	return count
}

// support selects the same corner for the scalar and SIMD paths.
func (boxes AABBs) support(p Plane) (xs, ys, zs []float32) {
	// Only the box corner furthest along the plane's normal matters: if
	// that corner is outside, the whole box is. Which corner that is
	// depends on the plane alone, so it is chosen once per plane and the
	// loop over boxes reads the same three slices throughout.
	xs, ys, zs = boxes.MaxX, boxes.MaxY, boxes.MaxZ
	if p.X < 0 {
		xs = boxes.MinX
	}
	if p.Y < 0 {
		ys = boxes.MinY
	}
	if p.Z < 0 {
		zs = boxes.MinZ
	}
	return xs, ys, zs
}

// cullPlane clears mask[i] for every corner (xs[i], ys[i], zs[i]) outside p.
// The three slices have len(mask) elements.
func cullPlane(mask []uint32, xs, ys, zs []float32, p Plane) {
	xs, ys, zs = xs[:len(mask)], ys[:len(mask)], zs[:len(mask)]
	for i := range mask {
		d := float32(p.X*xs[i]) + float32(p.Y*ys[i]) + float32(p.Z*zs[i]) + p.D
		// Load, select, store: the compiler turns this shape into a
		// conditional move, where a conditional store would be a branch
		// that real scenes make unpredictable.
		m := mask[i]
		if d < 0 {
			m = 0
		}
		mask[i] = m
	}
}

// MulMat4BatchScalar sets dst[i] to the matrix product a[i]×b[i] for every i.
//
// The three slices must have the same length. dst may be the same slice as a
// or b; slices that overlap at different offsets are not supported.
func MulMat4BatchScalar(dst, a, b []Mat4) {
	if len(a) != len(dst) || len(b) != len(dst) {
		panic("vec: MulMat4Batch: slices differ in length")
	}
	for i := range dst {
		mulMat4(&dst[i], &a[i], &b[i])
	}
}

// mulMat4 sets dst to a×b. Every element is read before any is written, so
// dst may be a or b.
func mulMat4(dst, a, b *Mat4) {
	a00, a10, a20, a30 := a[0], a[1], a[2], a[3]
	a01, a11, a21, a31 := a[4], a[5], a[6], a[7]
	a02, a12, a22, a32 := a[8], a[9], a[10], a[11]
	a03, a13, a23, a33 := a[12], a[13], a[14], a[15]

	b00, b10, b20, b30 := b[0], b[1], b[2], b[3]
	b01, b11, b21, b31 := b[4], b[5], b[6], b[7]
	b02, b12, b22, b32 := b[8], b[9], b[10], b[11]
	b03, b13, b23, b33 := b[12], b[13], b[14], b[15]

	dst[0] = float32(a00*b00) + float32(a01*b10) + float32(a02*b20) + float32(a03*b30)
	dst[1] = float32(a10*b00) + float32(a11*b10) + float32(a12*b20) + float32(a13*b30)
	dst[2] = float32(a20*b00) + float32(a21*b10) + float32(a22*b20) + float32(a23*b30)
	dst[3] = float32(a30*b00) + float32(a31*b10) + float32(a32*b20) + float32(a33*b30)

	dst[4] = float32(a00*b01) + float32(a01*b11) + float32(a02*b21) + float32(a03*b31)
	dst[5] = float32(a10*b01) + float32(a11*b11) + float32(a12*b21) + float32(a13*b31)
	dst[6] = float32(a20*b01) + float32(a21*b11) + float32(a22*b21) + float32(a23*b31)
	dst[7] = float32(a30*b01) + float32(a31*b11) + float32(a32*b21) + float32(a33*b31)

	dst[8] = float32(a00*b02) + float32(a01*b12) + float32(a02*b22) + float32(a03*b32)
	dst[9] = float32(a10*b02) + float32(a11*b12) + float32(a12*b22) + float32(a13*b32)
	dst[10] = float32(a20*b02) + float32(a21*b12) + float32(a22*b22) + float32(a23*b32)
	dst[11] = float32(a30*b02) + float32(a31*b12) + float32(a32*b22) + float32(a33*b32)

	dst[12] = float32(a00*b03) + float32(a01*b13) + float32(a02*b23) + float32(a03*b33)
	dst[13] = float32(a10*b03) + float32(a11*b13) + float32(a12*b23) + float32(a13*b33)
	dst[14] = float32(a20*b03) + float32(a21*b13) + float32(a22*b23) + float32(a23*b33)
	dst[15] = float32(a30*b03) + float32(a31*b13) + float32(a32*b23) + float32(a33*b33)
}

// BuildJointPaletteScalar builds a skinning palette: palette[i] is
// joints[i]×inverseBind[i], the matrix that takes a vertex from its bind
// pose to joint i's current pose. joints holds each joint's current
// transform in the space the mesh is skinned in.
//
// Joint and inverse-bind matrices are affine, and the kernel relies on it:
// it reads only the upper three rows of each input and takes the bottom row
// to be (0, 0, 0, 1), which is also the bottom row it writes. For affine
// inputs the result equals [MulMat4BatchScalar]'s, except that a zero may
// differ in sign.
//
// The three slices must have the same length. palette may be the same slice
// as joints or inverseBind; slices that overlap at different offsets are not
// supported.
func BuildJointPaletteScalar(palette, joints, inverseBind []Mat4) {
	if len(joints) != len(palette) || len(inverseBind) != len(palette) {
		panic("vec: BuildJointPalette: slices differ in length")
	}
	for i := range palette {
		mulAffine(&palette[i], &joints[i], &inverseBind[i])
	}
}

// mulAffine sets dst to a×b, taking the bottom row of a and of b to be
// (0, 0, 0, 1). Every element is read before any is written, so dst may be a
// or b.
func mulAffine(dst, a, b *Mat4) {
	a00, a10, a20 := a[0], a[1], a[2]
	a01, a11, a21 := a[4], a[5], a[6]
	a02, a12, a22 := a[8], a[9], a[10]
	a03, a13, a23 := a[12], a[13], a[14]

	b00, b10, b20 := b[0], b[1], b[2]
	b01, b11, b21 := b[4], b[5], b[6]
	b02, b12, b22 := b[8], b[9], b[10]
	b03, b13, b23 := b[12], b[13], b[14]

	dst[0] = float32(a00*b00) + float32(a01*b10) + float32(a02*b20)
	dst[1] = float32(a10*b00) + float32(a11*b10) + float32(a12*b20)
	dst[2] = float32(a20*b00) + float32(a21*b10) + float32(a22*b20)
	dst[3] = 0

	dst[4] = float32(a00*b01) + float32(a01*b11) + float32(a02*b21)
	dst[5] = float32(a10*b01) + float32(a11*b11) + float32(a12*b21)
	dst[6] = float32(a20*b01) + float32(a21*b11) + float32(a22*b21)
	dst[7] = 0

	dst[8] = float32(a00*b02) + float32(a01*b12) + float32(a02*b22)
	dst[9] = float32(a10*b02) + float32(a11*b12) + float32(a12*b22)
	dst[10] = float32(a20*b02) + float32(a21*b12) + float32(a22*b22)
	dst[11] = 0

	dst[12] = float32(a00*b03) + float32(a01*b13) + float32(a02*b23) + a03
	dst[13] = float32(a10*b03) + float32(a11*b13) + float32(a12*b23) + a13
	dst[14] = float32(a20*b03) + float32(a21*b13) + float32(a22*b23) + a23
	dst[15] = 1
}

// LerpTransformsScalar blends each transform of a towards the matching
// transform of b by t and writes the result to dst. It is what render
// interpolation between the previous and the current tick uses, with t the
// frame's alpha.
//
// Position and scale are interpolated linearly, a*(1-t) + b*t per component.
// Rotation is a normalized linear interpolation along the shorter arc: if
// the two quaternions are more than a quarter turn apart in quaternion space
// (negative dot product), b's is negated first, which names the same
// rotation; the blend is then scaled to unit length.
//
// t == 0 copies a and t == 1 copies b, bit for bit and without normalizing,
// so a blend at either end shows exactly the stored state. t is not clamped:
// values outside 0..1 extrapolate.
//
// Rotations must be unit quaternions. If a blended quaternion has zero
// length (an all-zero input), its four components come out as NaN or Inf.
// NaN and Inf in any input stay within the transform that holds them.
//
// dst, a and b must hold the same number of transforms, each with ten slices
// of equal length. dst may be a or b; component slices that overlap at
// different offsets are not supported.
func LerpTransformsScalar(dst, a, b Transforms, t float32) {
	if prepareTransforms(dst, a, b, t) {
		return
	}
	u := 1 - t
	lerp(dst.PosX, a.PosX, b.PosX, u, t)
	lerp(dst.PosY, a.PosY, b.PosY, u, t)
	lerp(dst.PosZ, a.PosZ, b.PosZ, u, t)
	lerp(dst.ScaleX, a.ScaleX, b.ScaleX, u, t)
	lerp(dst.ScaleY, a.ScaleY, b.ScaleY, u, t)
	lerp(dst.ScaleZ, a.ScaleZ, b.ScaleZ, u, t)
	nlerp(dst, a, b, u, t)
}

// prepareTransforms validates the batch and returns true when an endpoint
// copy completed the operation.
func prepareTransforms(dst, a, b Transforms, t float32) bool {
	if !dst.uniform() || !a.uniform() || !b.uniform() {
		panic("vec: LerpTransforms: the Transforms slices differ in length")
	}
	if a.Len() != dst.Len() || b.Len() != dst.Len() {
		panic("vec: LerpTransforms: dst, a and b differ in length")
	}
	if t == 0 || t == 1 {
		src := a
		if t == 1 {
			src = b
		}
		copy(dst.PosX, src.PosX)
		copy(dst.PosY, src.PosY)
		copy(dst.PosZ, src.PosZ)
		copy(dst.RotX, src.RotX)
		copy(dst.RotY, src.RotY)
		copy(dst.RotZ, src.RotZ)
		copy(dst.RotW, src.RotW)
		copy(dst.ScaleX, src.ScaleX)
		copy(dst.ScaleY, src.ScaleY)
		copy(dst.ScaleZ, src.ScaleZ)
		return true
	}
	return false
}

// BlendScalar is the portable reference for [Blend].
func BlendScalar(dst, a, b []float32, u, v float32) {
	if len(a) != len(dst) || len(b) != len(dst) {
		panic("vec: Blend: slices differ in length")
	}
	lerp(dst, a, b, u, v)
}

// lerp sets dst[i] to a[i]*u + b[i]*t. a and b have len(dst) elements.
func lerp(dst, a, b []float32, u, t float32) {
	a, b = a[:len(dst)], b[:len(dst)]
	for i := range dst {
		dst[i] = float32(a[i]*u) + float32(b[i]*t)
	}
}

// nlerp writes the normalized blend of the rotations of a and b to dst. All
// twelve rotation slices have the same length.
func nlerp(dst, a, b Transforms, u, t float32) {
	dx := dst.RotX
	dy, dz, dw := dst.RotY[:len(dx)], dst.RotZ[:len(dx)], dst.RotW[:len(dx)]
	ax, ay, az, aw := a.RotX[:len(dx)], a.RotY[:len(dx)], a.RotZ[:len(dx)], a.RotW[:len(dx)]
	bx, by, bz, bw := b.RotX[:len(dx)], b.RotY[:len(dx)], b.RotZ[:len(dx)], b.RotW[:len(dx)]
	for i := range dx {
		qax, qay, qaz, qaw := ax[i], ay[i], az[i], aw[i]
		qbx, qby, qbz, qbw := bx[i], by[i], bz[i], bw[i]

		// q and -q are the same rotation. Blending towards whichever of b
		// and -b is nearer to a takes the shorter arc.
		dot := float32(qax*qbx) + float32(qay*qby) + float32(qaz*qbz) + float32(qaw*qbw)
		tb := t
		if dot < 0 {
			tb = -t
		}
		x := float32(qax*u) + float32(qbx*tb)
		y := float32(qay*u) + float32(qby*tb)
		z := float32(qaz*u) + float32(qbz*tb)
		w := float32(qaw*u) + float32(qbw*tb)

		lenSq := float32(x*x) + float32(y*y) + float32(z*z) + float32(w*w)
		inv := 1 / float32(math.Sqrt(float64(lenSq)))
		dx[i] = x * inv
		dy[i] = y * inv
		dz[i] = z * inv
		dw[i] = w * inv
	}
}

// MixIntoScalar adds src scaled by gain to dst: dst[i] += src[i]*gain. It is
// the inner loop of audio mixing.
//
// dst and src must have the same length. They may be the same slice; slices
// that overlap at different offsets are not supported.
func MixIntoScalar(dst, src []float32, gain float32) {
	if len(src) != len(dst) {
		panic("vec: MixInto: dst and src differ in length")
	}
	for i := range dst {
		dst[i] += float32(src[i] * gain)
	}
}
