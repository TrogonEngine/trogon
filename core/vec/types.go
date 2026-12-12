package vec

// Mat4 is a 4×4 float32 matrix stored in column-major order: the element in
// row r and column c is m[c*4+r], and a transform's translation is
// m[12], m[13], m[14]. This is the layout of a WGSL mat4x4<f32> and of
// mathgl's mgl32.Mat4, so values convert between the types directly.
//
// Vectors are columns: the product a×b applies b first, then a.
type Mat4 [16]float32

// Plane is the plane of points (x, y, z) with X*x + Y*y + Z*z + D == 0.
// The normal (X, Y, Z) points to the plane's inside: a point is inside when
// the expression is positive or zero. The normal need not have unit length.
type Plane struct {
	X, Y, Z, D float32
}

// AABBs is a batch of axis-aligned bounding boxes in structure-of-arrays
// form. Box i spans MinX[i]..MaxX[i], MinY[i]..MaxY[i] and MinZ[i]..MaxZ[i].
// All six slices must have the same length.
type AABBs struct {
	MinX, MinY, MinZ []float32
	MaxX, MaxY, MaxZ []float32
}

// Len returns the number of boxes, taken from MinX.
func (b AABBs) Len() int { return len(b.MinX) }

// uniform reports whether the six slices have the same length.
func (b AABBs) uniform() bool {
	n := len(b.MinX)
	return len(b.MinY) == n && len(b.MinZ) == n &&
		len(b.MaxX) == n && len(b.MaxY) == n && len(b.MaxZ) == n
}

// Transforms is a batch of translation-rotation-scale transforms in
// structure-of-arrays form. Transform i has position (PosX[i], PosY[i],
// PosZ[i]), rotation quaternion (RotX[i], RotY[i], RotZ[i], RotW[i]) with W
// the scalar part, and scale (ScaleX[i], ScaleY[i], ScaleZ[i]). All ten
// slices must have the same length.
type Transforms struct {
	PosX, PosY, PosZ       []float32
	RotX, RotY, RotZ, RotW []float32
	ScaleX, ScaleY, ScaleZ []float32
}

// Len returns the number of transforms, taken from PosX.
func (t Transforms) Len() int { return len(t.PosX) }

// uniform reports whether the ten slices have the same length.
func (t Transforms) uniform() bool {
	n := len(t.PosX)
	return len(t.PosY) == n && len(t.PosZ) == n &&
		len(t.RotX) == n && len(t.RotY) == n && len(t.RotZ) == n && len(t.RotW) == n &&
		len(t.ScaleX) == n && len(t.ScaleY) == n && len(t.ScaleZ) == n
}
