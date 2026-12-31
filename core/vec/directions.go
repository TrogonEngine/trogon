package vec

// Mat3 is a column-major 3×3 matrix. Element (row, column) is m[3*column+row].
type Mat3 [9]float32

// Vec3s stores one batch of vectors as three equally sized component slices.
type Vec3s struct{ X, Y, Z []float32 }

// TransformDirections multiplies each vector in src by m, without translation
// or normalization. For example, use the inverse transpose of the model's
// linear transform to update a batch of normals. All six slices must be the
// same length. An exact in-place update is supported. Other overlaps are
// unsupported. For simulation code, use [TransformDirectionsScalar].
func TransformDirections(dst, src Vec3s, m Mat3) {
	transformDirections(dst, src, m, AVX2() || NEON())
}

// TransformDirectionsScalar is the portable reference for [TransformDirections].
func TransformDirectionsScalar(dst, src Vec3s, m Mat3) {
	transformDirections(dst, src, m, false)
}

func transformDirections(dst, src Vec3s, m Mat3, vector bool) {
	dx, dy, dz := dst.X, dst.Y, dst.Z
	sx, sy, sz := src.X, src.Y, src.Z
	n := len(dx)
	if len(dy) != n || len(dz) != n || len(sx) != n || len(sy) != n || len(sz) != n {
		panic("vec: TransformDirections: slices differ in length")
	}
	i := 0
	if vector && n >= 4 {
		directionBlocks(dx, dy, dz, sx, sy, sz, m)
		i = n &^ 3
	}
	for ; uint(i) < uint(n); i++ {
		x, y, z := sx[i], sy[i], sz[i]
		dx[i] = float32(x*m[0]) + float32(y*m[3]) + float32(z*m[6])
		dy[i] = float32(x*m[1]) + float32(y*m[4]) + float32(z*m[7])
		dz[i] = float32(x*m[2]) + float32(y*m[5]) + float32(z*m[8])
	}
}
