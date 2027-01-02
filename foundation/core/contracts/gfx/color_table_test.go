package gfx

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func cubeText(size int, f func(r, g, b float32) mgl32.Vec3) string {
	var s strings.Builder
	fmt.Fprintf(&s, "LUT_3D_SIZE %d\n", size)
	for b := range size {
		for g := range size {
			for r := range size {
				k := 1 / float32(size-1)
				c := f(float32(r)*k, float32(g)*k, float32(b)*k)
				fmt.Fprintf(&s, "%g %g %g\n", c[0], c[1], c[2])
			}
		}
	}
	return s.String()
}

func closeTo(a, b mgl32.Vec3, eps float32) bool { return a.Sub(b).Len() <= eps }

func TestParseCube(t *testing.T) {
	text := "\ufeff# made by hand\r\nTITLE \"Warm # night\"\r\nDOMAIN_MIN 0 0 0\r\nDOMAIN_MAX 1 1 1\r\n" +
		cubeText(17, func(r, g, b float32) mgl32.Vec3 { return mgl32.Vec3{.5 * r, g, 1 - b} })
	table, err := ParseCube([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if table.Title != "Warm # night" || table.Size != 17 || len(table.Cube) != 17*17*17 {
		t.Fatalf("%q %d %d", table.Title, table.Size, len(table.Cube))
	}
	// A cube that is linear in each channel comes out exactly, wherever the
	// tetrahedron; red must run fastest.
	for _, c := range []mgl32.Vec3{{}, {1, 1, 1}, {.31, .77, .02}, {.9, .1, .4}, {.2, .3, .93}, {.63, .9, .77}} {
		if got := table.Look(c); !closeTo(got, mgl32.Vec3{.5 * c[0], c[1], 1 - c[2]}, 1e-5) {
			t.Errorf("%v became %v", c, got)
		}
	}
	if got := table.Look(mgl32.Vec3{4, -2, .5}); !closeTo(got, mgl32.Vec3{.5, 0, .5}, 1e-5) {
		t.Error("outside the domain:", got)
	}
	for _, size := range []int{2, 33, 64, 65} {
		got, err := ParseCube([]byte(cubeText(size, func(r, g, b float32) mgl32.Vec3 { return mgl32.Vec3{b, r, g} })))
		if err != nil || !closeTo(got.Look(mgl32.Vec3{.2, .5, .7}), mgl32.Vec3{.7, .2, .5}, 1e-5) {
			t.Error(size, err)
		}
	}
}

func TestParseCubeCurves(t *testing.T) {
	table, err := ParseCube([]byte("LUT_1D_SIZE 3\nLUT_1D_INPUT_RANGE -1 1\n0 0 0\n.5 .25 0\n1 1 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := table.Look(mgl32.Vec3{0, .5, .5}); !closeTo(got, mgl32.Vec3{.5, .625, .5}, 1e-6) {
		t.Error(got)
	}
	// Both tables: the curve first.
	text := "LUT_1D_SIZE 2\nLUT_3D_SIZE 2\nLUT_3D_INPUT_RANGE 0 2\n0 0 0\n2 2 2\n"
	for i := range 8 {
		text += fmt.Sprintf("%d %d %d\n", i&1, i>>1&1, i>>2)
	}
	if table, err = ParseCube([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if got := table.Look(mgl32.Vec3{.25, .5, 1}); !closeTo(got, mgl32.Vec3{.25, .5, 1}, 1e-6) {
		t.Error(got)
	}
}

func TestParseCubeErrors(t *testing.T) {
	for text, want := range map[string]string{
		"":                                       "0 colours",
		"0 0 0\n":                                "before",
		"LUT_3D_SIZE 1\n":                        "between 2 and 256",
		"LUT_3D_SIZE 257\n":                      "between 2 and 256",
		"LUT_1D_SIZE 2\n0 0 0\n":                 "1 colours in place of 2",
		"LUT_1D_SIZE 2\n0 0 0\n1 1 1\n1 1 1\n":   "more colours",
		"LUT_1D_SIZE 2\n0 0\n1 1 1\n":            "in place of 3",
		"LUT_1D_SIZE 2\n0 0 x\n1 1 1\n":          "not a number",
		"LUT_1D_SIZE 2\n0 0 1e99\n1 1 1\n":       "not a number",
		"LUT_2D_SIZE 2\n":                        "unknown keyword",
		"LUT_1D_SIZE 2\n0 0 0\nDOMAIN_MIN 0 0 0": "after the first",
		"DOMAIN_MIN 1 1 1\nLUT_1D_SIZE 2\n0 0 0\n1 1 1\n": "empty domain",
	} {
		if _, err := ParseCube([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
}

// Tetrahedra keep a neutral ramp neutral even where the cube is strongly
// curved around it, which trilinear interpolation does not.
func TestColorTableNeutral(t *testing.T) {
	table, err := ParseCube([]byte(cubeText(5, func(r, g, b float32) mgl32.Vec3 {
		y := r * r
		spread := max(r, g, b) - min(r, g, b)
		return mgl32.Vec3{y + spread, g * g, b * b}
	})))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 101 {
		v := float32(i) / 100
		if c := table.Look(mgl32.Vec3{v, v, v}); math.Abs(float64(c[0]-c[1])) > 1e-6 || math.Abs(float64(c[1]-c[2])) > 1e-6 {
			t.Fatalf("grey %v became %v", v, c)
		}
	}
}

func TestColorTableBlob(t *testing.T) {
	a, err := ParseCube([]byte("TITLE \"x\"\n" + cubeText(9, func(r, g, b float32) mgl32.Vec3 { return mgl32.Vec3{g, b * b, -r} })))
	if err != nil {
		t.Fatal(err)
	}
	a.Curve, a.CurveMax = []mgl32.Vec3{{}, {.2, .3, .4}, {1, 1, 1}}, mgl32.Vec3{1, 1, 1}
	data, err := EncodeColorTable(a)
	if err != nil {
		t.Fatal(err)
	}
	b, err := OpenColorTable(data)
	if err != nil {
		t.Fatal(err)
	}
	c := mgl32.Vec3{.4, .8, .15}
	if b.Title != "x" || !closeTo(a.Look(c), b.Look(c), .001) {
		t.Error(b.Title, a.Look(c), b.Look(c))
	}
	for _, bad := range [][]byte{nil, data[:20], data[:len(data)-1], append([]byte("X"), data[1:]...)} {
		if _, err := OpenColorTable(bad); err == nil {
			t.Error("opened a damaged table")
		}
	}
	if half := a.Resize(5); half.Size != 5 || !closeTo(half.Look(c), a.Look(c), .02) {
		t.Error("resized", half.Look(c), a.Look(c))
	}
	if ColorTableOf("") != 0 || ColorTableOf("a") == 0 || ColorTableOf("a") == ColorTableOf("b") {
		t.Error("identifiers")
	}
}

func FuzzParseCube(f *testing.F) {
	f.Add([]byte("LUT_1D_SIZE 2\n0 0 0\n1 1 1\n"))
	f.Add([]byte(cubeText(2, func(r, g, b float32) mgl32.Vec3 { return mgl32.Vec3{r, g, b} })))
	f.Fuzz(func(t *testing.T, data []byte) {
		table, err := ParseCube(data)
		if err != nil {
			return
		}
		if c := table.Look(mgl32.Vec3{.5, .1, .9}); c[0]-c[0] != 0 {
			t.Fatal(c)
		}
	})
}
