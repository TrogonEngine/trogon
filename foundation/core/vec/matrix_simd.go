//go:build goexperiment.simd && (amd64 || arm64)

package vec

import "simd/archsimd"

// One register per column. Read the entire left operand before writing
// to dst so both documented in-place forms, including a == b, are safe.
func mulColumns(dst, a, b []Mat4) {
	if len(a) != len(dst) || len(b) != len(dst) {
		panic("vec: MulMat4Batch: slices differ in length")
	}
	for i := range dst {
		x := archsimd.LoadFloat32x4(a[i][0:4])
		y := archsimd.LoadFloat32x4(a[i][4:8])
		z := archsimd.LoadFloat32x4(a[i][8:12])
		w := archsimd.LoadFloat32x4(a[i][12:16])
		for col := 0; col < 16; col += 4 {
			v := x.Mul(archsimd.BroadcastFloat32x4(b[i][col]))
			v = v.Add(y.Mul(archsimd.BroadcastFloat32x4(b[i][col+1])))
			v = v.Add(z.Mul(archsimd.BroadcastFloat32x4(b[i][col+2])))
			v = v.Add(w.Mul(archsimd.BroadcastFloat32x4(b[i][col+3])))
			v.Store(dst[i][col : col+4])
		}
	}
}

// Affine matrices ignore both source bottom rows. Preserve the scalar
// translation addition and write a canonical bottom row even for aliases.
func mulAffineColumns(dst, a, b []Mat4) {
	if len(a) != len(dst) || len(b) != len(dst) {
		panic("vec: BuildJointPalette: slices differ in length")
	}
	for i := range dst {
		x := archsimd.LoadFloat32x4(a[i][0:4])
		y := archsimd.LoadFloat32x4(a[i][4:8])
		z := archsimd.LoadFloat32x4(a[i][8:12])
		w := archsimd.LoadFloat32x4(a[i][12:16])
		for col := 0; col < 16; col += 4 {
			v := x.Mul(archsimd.BroadcastFloat32x4(b[i][col]))
			v = v.Add(y.Mul(archsimd.BroadcastFloat32x4(b[i][col+1])))
			v = v.Add(z.Mul(archsimd.BroadcastFloat32x4(b[i][col+2])))
			if col == 12 {
				v = v.Add(w)
			}
			v.Store(dst[i][col : col+4])
		}
		// Scalar lane insertion here can alternate legacy SSE and AVX
		// instructions per column. Store constants after the vector loop.
		dst[i][3], dst[i][7], dst[i][11], dst[i][15] = 0, 0, 0, 1
	}
}

// Vectorize across directions so all four lanes hold useful data, without
// padding 3-component inputs or reading across the end of a component slice.
func directionBlocks(dx, dy, dz, sx, sy, sz []float32, m Mat3) {
	n := len(dx)
	if len(dy) != n || len(dz) != n || len(sx) != n || len(sy) != n || len(sz) != n {
		panic("vec: TransformDirections: slices differ in length")
	}
	dy, dz = dy[:n:n], dz[:n:n]
	sx, sy, sz = sx[:n:n], sy[:n:n], sz[:n:n]
	a, b, c := archsimd.BroadcastFloat32x4(m[0]), archsimd.BroadcastFloat32x4(m[1]), archsimd.BroadcastFloat32x4(m[2])
	d, e, f := archsimd.BroadcastFloat32x4(m[3]), archsimd.BroadcastFloat32x4(m[4]), archsimd.BroadcastFloat32x4(m[5])
	g, h, j := archsimd.BroadcastFloat32x4(m[6]), archsimd.BroadcastFloat32x4(m[7]), archsimd.BroadcastFloat32x4(m[8])
	for i := 0; i <= n-4; i += 4 {
		x := archsimd.LoadFloat32x4(sx[i : i+4])
		y := archsimd.LoadFloat32x4(sy[i : i+4])
		z := archsimd.LoadFloat32x4(sz[i : i+4])
		x.Mul(a).Add(y.Mul(d)).Add(z.Mul(g)).Store(dx[i : i+4])
		x.Mul(b).Add(y.Mul(e)).Add(z.Mul(h)).Store(dy[i : i+4])
		x.Mul(c).Add(y.Mul(f)).Add(z.Mul(j)).Store(dz[i : i+4])
	}
}
