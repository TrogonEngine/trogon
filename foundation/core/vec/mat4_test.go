package vec_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

var identity = vec.Mat4{
	1, 0, 0, 0,
	0, 1, 0, 0,
	0, 0, 1, 0,
	0, 0, 0, 1,
}

func translation(x, y, z float32) vec.Mat4 {
	m := identity
	m[12], m[13], m[14] = x, y, z
	return m
}

func scaling(x, y, z float32) vec.Mat4 {
	m := identity
	m[0], m[5], m[10] = x, y, z
	return m
}

// refMulMat4 is the textbook triple loop: element (r, c) is the sum over k
// of a(r, k)*b(k, c), added in order of k.
func refMulMat4(a, b vec.Mat4) vec.Mat4 {
	var out vec.Mat4
	for c := range 4 {
		for r := range 4 {
			sum := mul(a[r], b[c*4])
			for k := 1; k < 4; k++ {
				sum += mul(a[k*4+r], b[c*4+k])
			}
			out[c*4+r] = sum
		}
	}
	return out
}

// refMulAffine is refMulMat4 for matrices whose bottom row is taken to be
// (0, 0, 0, 1).
func refMulAffine(a, b vec.Mat4) vec.Mat4 {
	var out vec.Mat4
	for c := range 4 {
		for r := range 3 {
			sum := mul(a[r], b[c*4])
			for k := 1; k < 3; k++ {
				sum += mul(a[k*4+r], b[c*4+k])
			}
			if c == 3 {
				sum += a[12+r]
			}
			out[c*4+r] = sum
		}
	}
	out[15] = 1
	return out
}

// mulBatch describes one of the two matrix-product kernels so that the
// shared contract (lengths, aliasing, batching) is tested once for both.
type mulBatch struct {
	name   string
	kernel func(dst, a, b []vec.Mat4)
	ref    func(a, b vec.Mat4) vec.Mat4
	inputs func(n int, seed uint64) []vec.Mat4
}

var mulBatches = []mulBatch{
	{"MulMat4Batch", vec.MulMat4BatchScalar, refMulMat4,
		func(n int, seed uint64) []vec.Mat4 { return randMat4s(newRand(seed), n) }},
	{"BuildJointPalette", vec.BuildJointPaletteScalar, refMulAffine,
		func(n int, seed uint64) []vec.Mat4 { return randAffines(newRand(seed), n) }},
}

func TestMulMat4BatchCases(t *testing.T) {
	// 90 degrees about Z: x -> y, y -> -x.
	rotZ := vec.Mat4{
		0, 1, 0, 0,
		-1, 0, 0, 0,
		0, 0, 1, 0,
		0, 0, 0, 1,
	}
	counting := vec.Mat4{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	tests := []struct {
		name       string
		a, b, want vec.Mat4
	}{
		{"identity on the left", identity, counting, counting},
		{"identity on the right", counting, identity, counting},
		// a×b applies b first: scale, then translate, leaves the
		// translation unscaled.
		{"translate × scale", translation(1, 2, 3), scaling(2, 3, 4), vec.Mat4{
			2, 0, 0, 0,
			0, 3, 0, 0,
			0, 0, 4, 0,
			1, 2, 3, 1,
		}},
		{"scale × translate", scaling(2, 3, 4), translation(1, 2, 3), vec.Mat4{
			2, 0, 0, 0,
			0, 3, 0, 0,
			0, 0, 4, 0,
			2, 6, 12, 1,
		}},
		{"rotate × translate", rotZ, translation(1, 0, 0), vec.Mat4{
			0, 1, 0, 0,
			-1, 0, 0, 0,
			0, 0, 1, 0,
			0, 1, 0, 1,
		}},
		{"translate × translate", translation(1, 2, 3), translation(10, 20, 30), translation(11, 22, 33)},
		// Every element distinct, worked by hand from the definition:
		// element (r, c) = sum over k of a(r, k)*b(k, c).
		{"counting squared", counting, counting, vec.Mat4{
			90, 100, 110, 120,
			202, 228, 254, 280,
			314, 356, 398, 440,
			426, 484, 542, 600,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dst := make([]vec.Mat4, 1)
			vec.MulMat4BatchScalar(dst, []vec.Mat4{tt.a}, []vec.Mat4{tt.b})
			if !sameMat4(dst[0], tt.want) {
				t.Fatalf("got\n%v\nwant\n%v", dst[0], tt.want)
			}
			if ref := refMulMat4(tt.a, tt.b); !sameMat4(ref, tt.want) {
				t.Fatalf("the reference disagrees with the table: %v", ref)
			}
		})
	}
}

func TestMulBatchMatchesReference(t *testing.T) {
	for _, k := range mulBatches {
		t.Run(k.name, func(t *testing.T) {
			for _, n := range batchLengths {
				a, b := k.inputs(n, 10), k.inputs(n, 11)
				dst := make([]vec.Mat4, n)
				k.kernel(dst, a, b)
				for i := range dst {
					if want := k.ref(a[i], b[i]); !sameMat4(dst[i], want) {
						t.Fatalf("n = %d: dst[%d] =\n%v\nwant\n%v", n, i, dst[i], want)
					}
				}
			}
		})
	}
}

// TestMulBatchInPlace proves dst may be a, b, or both.
func TestMulBatchInPlace(t *testing.T) {
	for _, k := range mulBatches {
		t.Run(k.name, func(t *testing.T) {
			const n = 9
			a, b := k.inputs(n, 20), k.inputs(n, 21)
			want := make([]vec.Mat4, n)
			square := make([]vec.Mat4, n)
			for i := range want {
				want[i] = k.ref(a[i], b[i])
				square[i] = k.ref(a[i], a[i])
			}
			check := func(name string, got, want []vec.Mat4) {
				t.Helper()
				for i := range got {
					if !sameMat4(got[i], want[i]) {
						t.Fatalf("%s: element %d =\n%v\nwant\n%v", name, i, got[i], want[i])
					}
				}
			}

			dst := append([]vec.Mat4(nil), a...)
			k.kernel(dst, dst, b)
			check("dst is a", dst, want)

			dst = append([]vec.Mat4(nil), b...)
			k.kernel(dst, a, dst)
			check("dst is b", dst, want)

			dst = append([]vec.Mat4(nil), a...)
			k.kernel(dst, dst, dst)
			check("dst is a and b", dst, square)
		})
	}
}

func TestMulBatchPreconditions(t *testing.T) {
	for _, k := range mulBatches {
		for _, lens := range [][3]int{{3, 4, 4}, {4, 3, 4}, {4, 4, 3}, {5, 4, 4}, {0, 1, 1}, {1, 0, 0}} {
			mustPanic(t, k.name, func() {
				k.kernel(make([]vec.Mat4, lens[0]), make([]vec.Mat4, lens[1]), make([]vec.Mat4, lens[2]))
			})
		}
		// Nothing to do is not an error.
		k.kernel(nil, nil, nil)
		k.kernel([]vec.Mat4{}, nil, []vec.Mat4{})
	}
}

// TestMulMat4BatchNonFinite proves NaN and Inf stay inside the product they
// belong to and reach the elements the definition says they reach.
func TestMulMat4BatchNonFinite(t *testing.T) {
	a := []vec.Mat4{identity, identity, identity}
	b := []vec.Mat4{translation(1, 2, 3), translation(1, 2, 3), translation(1, 2, 3)}
	a[1][0] = nan     // a(0,0): poisons row 0 of the product
	b[1][13] = posInf // b(1,3): reaches column 3
	dst := make([]vec.Mat4, 3)
	vec.MulMat4BatchScalar(dst, a, b)

	if !sameMat4(dst[0], translation(1, 2, 3)) || !sameMat4(dst[2], translation(1, 2, 3)) {
		t.Fatalf("a NaN in element 1 leaked into its neighbours:\n%v\n%v", dst[0], dst[2])
	}
	if want := refMulMat4(a[1], b[1]); !sameMat4(dst[1], want) {
		t.Fatalf("got\n%v\nwant\n%v", dst[1], want)
	}
	if dst[1][0] == dst[1][0] {
		t.Fatalf("element (0,0) = %v, want NaN", dst[1][0])
	}
	if dst[1][13] != posInf {
		t.Fatalf("element (1,3) = %v, want +Inf", dst[1][13])
	}
	if dst[1][5] != 1 || dst[1][10] != 1 {
		t.Fatalf("finite elements changed: %v", dst[1])
	}
}

func TestBuildJointPaletteCases(t *testing.T) {
	// A joint that has not moved from its bind pose skins to the identity.
	bind := translation(1, 2, 3)
	inverseBind := translation(-1, -2, -3)
	palette := make([]vec.Mat4, 1)
	vec.BuildJointPaletteScalar(palette, []vec.Mat4{bind}, []vec.Mat4{inverseBind})
	if !sameMat4(palette[0], identity) {
		t.Fatalf("joint at its bind pose: palette =\n%v\nwant the identity", palette[0])
	}

	// A joint moved by (10, 0, 0) from its bind pose moves vertices by the
	// same amount.
	vec.BuildJointPaletteScalar(palette, []vec.Mat4{translation(11, 2, 3)}, []vec.Mat4{inverseBind})
	if !sameMat4(palette[0], translation(10, 0, 0)) {
		t.Fatalf("moved joint: palette =\n%v\nwant a translation by (10, 0, 0)", palette[0])
	}
}

// TestBuildJointPaletteIsAffineProduct proves the two halves of the kernel's
// contract: on affine inputs it equals the full product (zeros may differ in
// sign), and it never reads the bottom rows.
func TestBuildJointPaletteIsAffineProduct(t *testing.T) {
	const n = 33
	r := newRand(30)
	joints, inverseBind := randAffines(r, n), randAffines(r, n)
	palette, full := make([]vec.Mat4, n), make([]vec.Mat4, n)
	vec.BuildJointPaletteScalar(palette, joints, inverseBind)
	vec.MulMat4BatchScalar(full, joints, inverseBind)
	for i := range palette {
		if palette[i] != full[i] { // ==, so that +0 equals -0
			t.Fatalf("joint %d: palette =\n%v\nfull product =\n%v", i, palette[i], full[i])
		}
	}

	// Garbage in the bottom rows changes nothing, and the output's bottom
	// row is exactly (0, 0, 0, 1).
	for i := range joints {
		for _, j := range []int{3, 7, 11, 15} {
			joints[i][j], inverseBind[i][j] = randFloat(r, 9), nan
		}
	}
	dirty := make([]vec.Mat4, n)
	vec.BuildJointPaletteScalar(dirty, joints, inverseBind)
	for i := range dirty {
		if !sameMat4(dirty[i], palette[i]) {
			t.Fatalf("joint %d: the bottom rows of the inputs were read:\n%v\nwant\n%v", i, dirty[i], palette[i])
		}
		if dirty[i][3] != 0 || dirty[i][7] != 0 || dirty[i][11] != 0 || dirty[i][15] != 1 {
			t.Fatalf("joint %d: bottom row = %v %v %v %v, want 0 0 0 1",
				i, dirty[i][3], dirty[i][7], dirty[i][11], dirty[i][15])
		}
	}
}
