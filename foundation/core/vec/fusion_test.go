package vec_test

import (
	"bytes"
	"math"
	"os"
	"os/exec"
	"regexp"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

// The tests in this file guard the determinism rule of blueprint §3: scalar
// simulation math must give the same bits in every binary, so no product may
// be fused into a following addition (see the package documentation for the
// Go specification's wording).
//
// Two things make a fused multiply-add visible:
//
//   - On a target where the compiler fuses (arm64, and amd64 from
//     GOAMD64=v3 for most expression shapes), a fused kernel gives different
//     bits from the reference, whose products are rounded by construction.
//     The known-answer cases below make the difference certain for the
//     products they cover; the random comparisons in the other test files
//     catch the rest with high probability.
//   - On a target where the compiler never fuses (amd64 at the default
//     GOAMD64=v1) those tests cannot fail, so
//     TestScalarTierHasNoFusedInstructions compiles the package for arm64
//     and inspects the instructions. It is the only check that covers every
//     product on every host.

// Factors whose exact product is not a float32 and rounds upwards:
// (1 + 3·2⁻¹³)(1 + 5·2⁻¹³) = 1 + 2⁻¹⁰ + 15·2⁻²⁶, and 15·2⁻²⁶ is ⅞ of the
// spacing of float32 values just above 1.
const (
	fuseX = float32(1 + 3.0/8192)
	fuseY = float32(1 + 5.0/8192)
)

// TestProductsAreRoundedBeforeSums gives each kernel sums of the form
// x*y + z with z == -round(x*y). Rounded first, the sum is exactly zero; a
// fused multiply-add keeps the exact product and returns the rounding error
// instead, -2⁻²⁶ here. Every product of every such sum takes a turn at being
// x*y, with z placed where a fusion would pick it up: in the term before it,
// or after it for the first term.
func TestProductsAreRoundedBeforeSums(t *testing.T) {
	rounded := mul(fuseX, fuseY)
	if exact := float64(fuseX) * float64(fuseY); float64(rounded) <= exact {
		t.Fatalf("test data: the product %v must round upwards, got %v", exact, rounded)
	}

	t.Run("MixInto", func(t *testing.T) {
		dst := []float32{-rounded}
		vec.MixIntoScalar(dst, []float32{fuseX}, fuseY)
		if dst[0] != 0 {
			t.Fatalf("dst = %g, want 0: the product was fused into the sum", dst[0])
		}
	})

	t.Run("CullAABBs", func(t *testing.T) {
		// The box is a point whose distance from the plane is
		// x*y - round(x*y)*1: zero, so visible, unless the first product is
		// fused, when it is negative. Each axis carries x*y in turn.
		for axis := range 3 {
			other := neighbourTerm(axis)
			var normal, point [3]float32
			normal[axis], point[axis] = fuseX, fuseY
			normal[other], point[other] = -rounded, 1
			b := newAABBs(1)
			setBox(b, 0, point[0], point[1], point[2], point[0], point[1], point[2])
			plane := vec.Plane{X: normal[0], Y: normal[1], Z: normal[2]}
			if n := vec.CullAABBsScalar(make([]uint32, 1), []vec.Plane{plane}, b); n != 1 {
				t.Errorf("axis %d: box culled: the plane distance was computed with a fused product", axis)
			}
		}
		// The plane's D follows the three products: x*y*1 + 0 + 0 + D.
		b := newAABBs(1)
		setBox(b, 0, fuseY, 0, 0, fuseY, 0, 0)
		if n := vec.CullAABBsScalar(make([]uint32, 1), []vec.Plane{{X: fuseX, D: -rounded}}, b); n != 1 {
			t.Error("box culled: the plane distance was computed with a fused product")
		}
	})

	// Element (r, c) of a×b is the sum over k of a(r,k)*b(k,c). Term k is
	// x*y, another term is -round(x*y)*1, and the rest are zero.
	mulCase := func(r, c, k int) (a, b vec.Mat4) {
		other := neighbourTerm(k)
		a[k*4+r], b[c*4+k] = fuseX, fuseY
		a[other*4+r], b[c*4+other] = -rounded, 1
		return a, b
	}
	t.Run("MulMat4Batch", func(t *testing.T) {
		dst := make([]vec.Mat4, 1)
		for r := range 4 {
			for c := range 4 {
				for k := range 4 {
					a, b := mulCase(r, c, k)
					vec.MulMat4BatchScalar(dst, []vec.Mat4{a}, []vec.Mat4{b})
					if got := dst[0][c*4+r]; got != 0 {
						t.Errorf("element (%d,%d), term %d: got %g, want 0: a product was fused into the sum", r, c, k, got)
					}
				}
			}
		}
	})
	t.Run("BuildJointPalette", func(t *testing.T) {
		dst := make([]vec.Mat4, 1)
		for r := range 3 {
			for c := range 4 {
				for k := range 3 {
					a, b := mulCase(r, c, k)
					vec.BuildJointPaletteScalar(dst, []vec.Mat4{a}, []vec.Mat4{b})
					if got := dst[0][c*4+r]; got != 0 {
						t.Errorf("element (%d,%d), term %d: got %g, want 0: a product was fused into the sum", r, c, k, got)
					}
				}
			}
			// The translation column ends with a(r,3) unmultiplied.
			var a, b vec.Mat4
			a[r], b[12] = fuseX, fuseY
			a[12+r] = -rounded
			vec.BuildJointPaletteScalar(dst, []vec.Mat4{a}, []vec.Mat4{b})
			if got := dst[0][12+r]; got != 0 {
				t.Errorf("element (%d,3): got %g, want 0: a product was fused into the sum", r, got)
			}
		}
	})

	t.Run("LerpTransforms", func(t *testing.T) {
		// A blend is a*(1-t) + b*t. The kernel derives 1-t itself, so the
		// known answer is the reference's, for values chosen so that the two
		// products nearly cancel and both are inexact: fusing either one
		// then changes the sum, which the test checks before relying on it.
		const alpha = float32(1.0 / 3)
		u := 1 - alpha
		va, vb := fuseX, math.Float32frombits(0xc0000bfd) // about -2.0007317
		want := mul(va, u) + mul(vb, alpha)
		fusedA := float32(math.FMA(float64(va), float64(u), float64(mul(vb, alpha))))
		fusedB := float32(math.FMA(float64(vb), float64(alpha), float64(mul(va, u))))
		if fusedA == want || fusedB == want {
			t.Fatalf("test data: fused results %g and %g must both differ from %g", fusedA, fusedB, want)
		}

		// Every position and scale component holds that pair, and so do
		// three of the four rotation components; the fourth, a different
		// one each round, is large and positive so that the shorter-arc
		// test leaves b as it is.
		a, b, dst := newTransforms(1), newTransforms(1), newTransforms(1)
		for big := range 4 {
			ta := transform{va, va, va, va, va, va, va, va, va, va}
			tb := transform{vb, vb, vb, vb, vb, vb, vb, vb, vb, vb}
			ta[3+big], tb[3+big] = 4, 4
			setTransform(a, 0, ta)
			setTransform(b, 0, tb)
			vec.LerpTransformsScalar(dst, a, b, alpha)
			got, ref := getTransform(dst, 0), refLerp(ta, tb, alpha)
			if !sameTransform(got, ref) {
				t.Errorf("got  %v\nwant %v\na product was fused into a sum", got, ref)
			}
			for _, c := range []int{0, 1, 2, 7, 8, 9} {
				if got[c] != want {
					t.Errorf("component %d = %g, want %g", c, got[c], want)
				}
			}
		}

		// The shorter-arc test is a four-term dot product. Rounded, it is
		// exactly zero here and b is used as it is; fused, it is negative
		// and b is negated, which changes the whole result.
		for k := range 4 {
			other := neighbourTerm(k)
			qa, qb := transform{7: 1, 8: 1, 9: 1}, transform{7: 1, 8: 1, 9: 1}
			qa[3+k], qb[3+k] = fuseX, fuseY
			qa[3+other], qb[3+other] = -rounded, 1
			setTransform(a, 0, qa)
			setTransform(b, 0, qb)
			vec.LerpTransformsScalar(dst, a, b, 0.25)
			if got, ref := getTransform(dst, 0), refLerp(qa, qb, 0.25); !sameTransform(got, ref) {
				t.Errorf("rotation term %d:\ngot  %v\nwant %v\nthe dot product was computed with a fused product", k, got, ref)
			}
		}
	})
}

// neighbourTerm returns the index of the term that a fused multiply-add of
// term k would take as its addend in a left-to-right sum: the running total
// ends with term k-1, except for the first term, which pairs with the second.
func neighbourTerm(k int) int {
	if k == 0 {
		return 1
	}
	return k - 1
}

// fusedInstruction matches the arm64 fused multiply-add family in compiler
// output: FMADDS, FMSUBD, FNMADDS, FNMSUBD and so on.
var fusedInstruction = regexp.MustCompile(`\bFN?M(ADD|SUB)[SD]\b`)

// TestScalarTierHasNoFusedInstructions compiles this package for arm64,
// where the compiler fuses x*y + z whenever the language allows it, and
// fails if the output holds a fused multiply-add. It is what catches a
// missing float32(...) conversion on a development machine or CI runner that
// does not fuse.
func TestScalarTierHasNoFusedInstructions(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles the package for arm64")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("go command not found: %v", err)
	}
	// -S prints the assembly of the package being compiled. The go command
	// caches and replays compiler output, so this is cheap when nothing
	// changed.
	cmd := exec.Command(goTool, "build", "-gcflags=-S", ".")
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0", "GOFLAGS=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build for arm64: %v\n%s", err, out)
	}
	// Guard against a vacuous pass: the listing must be there and must
	// contain the kernels' unfused arithmetic.
	for _, want := range []string{"vec.MulMat4BatchScalar", "vec.MixIntoScalar", "FMULS", "FADDS"} {
		if !bytes.Contains(out, []byte(want)) {
			t.Fatalf("the arm64 listing does not mention %s; the check saw no code (%d bytes of output)", want, len(out))
		}
	}
	for _, line := range bytes.Split(out, []byte("\n")) {
		if fusedInstruction.Match(line) {
			t.Errorf("fused multiply-add in the scalar tier: %s", bytes.TrimSpace(line))
		}
	}
}
