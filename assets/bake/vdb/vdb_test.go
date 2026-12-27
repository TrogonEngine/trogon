package vdb

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

func open(t testing.TB, data []byte) *File {
	t.Helper()
	f, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// Two frames that Blender 5.1.2 baked with OpenVDB 13, and what the Python
// module of that library reads from them.
func TestAgreesWithOpenVDB(t *testing.T) {
	for _, c := range []struct {
		file, grid string
		half       bool
		active     int
		sum        float64
		a, b       float32 // at 4 5 3 and 5 4 2
		hi         [3]int32
	}{
		{"half_0003", "density", true, 312, 70.00196921825409, 0.006099700927734375, 0.0216827392578125, [3]int32{8, 8, 7}},
		{"half_0003", "flame", true, 252, 95.95661449432373, 0.07403564453125, 0.151611328125, [3]int32{8, 8, 6}},
		{"half_0003", "temperature", true, 312, 310.7619325518608, 0.0202178955078125, 0.076904296875, [3]int32{8, 8, 7}},
		{"float_0003", "density", false, 312, 70.00562624190525, 0.006099855527281761, 0.02167700044810772, [3]int32{8, 8, 7}},
		{"float_0003", "flame", false, 252, 95.95568600844126, 0.07401005178689957, 0.15161439776420593, [3]int32{8, 8, 6}},
		{"float_0003", "temperature", false, 312, 310.7714235508756, 0.020210862159729004, 0.07689639925956726, [3]int32{8, 8, 7}},
	} {
		data, err := os.ReadFile("testdata/" + c.file + ".vdb")
		if err != nil {
			t.Fatal(err)
		}
		f := open(t, data)
		g, err := f.Float(c.grid, 1000)
		if err != nil {
			t.Fatal(err)
		}
		active, sum := 0, 0.
		for i := range g.Leaves {
			for k, v := range g.Leaves[i].Values {
				if g.Leaves[i].Active[k/64]>>(k%64)&1 != 0 {
					active++
					sum += float64(v)
				}
			}
		}
		if active != c.active || math.Abs(sum-c.sum) > 1e-9 || g.At(4, 5, 3) != c.a || g.At(5, 4, 2) != c.b || g.Class != "fog volume" {
			t.Errorf("%s %s: %d voxels, sum %v, %v %v, class %q", c.file, c.grid, active, sum, g.At(4, 5, 3), g.At(5, 4, 2), g.Class)
		}
		if lo, hi, _ := g.Bounds(0); lo != [3]int32{1, 1, 1} || hi != c.hi {
			t.Errorf("%s %s: from %v to %v", c.file, c.grid, lo, hi)
		}
		if s := g.Transform.Col(1)[1]; math.Abs(s-.2) > 1e-7 {
			t.Errorf("voxels of %v", s)
		}
		for _, i := range f.Grids {
			if i.Half != c.half {
				t.Errorf("%s: half floats %v", i.Name, i.Half)
			}
		}
	}
}

// Every way to store the values of a node, and tiles of every size.
func TestStorage(t *testing.T) {
	kind, data := scaling(mgl64.Vec3{1, 2, 3}, mgl64.Vec3{.5, .5, .5})
	voxels := cube(-3, 11, func(x, y, z int32) float32 { return float32(x+4) + float32(y+4)/16 + float32(z+4)/256 })
	delete(voxels, [3]int32{2, 2, 2})
	far := [3]int32{5000, -70, 300}
	voxels[far] = 7
	tiles := []Tile{{[3]int32{16, 0, 0}, 8, 3, true}, {[3]int32{128, 0, 0}, 128, 4, true}, {[3]int32{0, 4096, 0}, 4096, 5, true}, {[3]int32{24, 0, 0}, 8, 6, false}}
	hole, other := [3]int32{2, 2, 2}, [3]int32{12, 11, 11} // inactive, in a leaf that holds more
	for _, off := range []map[[3]int32]float32{nil, {hole: -.5}, {hole: 9}, {hole: 9, other: -.5}, {hole: 9, other: 8}, {hole: 9, other: 8, {13, 11, 11}: 7.5}} {
		for compression := range uint32(4) {
			for _, half := range []bool{false, true} {
				g := &testGrid{name: "density", class: "fog volume", background: .5, mapKind: kind, mapData: data, voxels: voxels, tiles: tiles, off: off}
				f := open(t, file(compression, half, &testGrid{name: "v", kind: "Tree_vec3s_5_4_3", mapKind: kind, mapData: data}, g))
				got, err := f.Float("density", 1000)
				if err != nil {
					t.Fatal(compression, half, len(off), err)
				}
				check := func(p [3]int32, want float32) {
					t.Helper()
					if v := got.At(p[0], p[1], p[2]); v != want && !(half && math.Abs(float64(v-want)) < .01) {
						t.Fatalf("compression %d, half %v, %d others: %v is %v, want %v", compression, half, len(off), p, v, want)
					}
				}
				for p, v := range voxels {
					check(p, v)
				}
				for p, v := range off {
					check(p, v)
				}
				check([3]int32{14, 11, 11}, .5)
				check([3]int32{-20, 0, 0}, .5)
				check([3]int32{20, 7, 1}, 3)
				check([3]int32{24, 7, 1}, 6)
				check([3]int32{200, 100, 1}, 4)
				check([3]int32{4000, 4100, 9}, 5)
				if got.Transform.At(1, 3) != 2 || got.Transform.At(2, 2) != .5 {
					t.Fatal(got.Transform)
				}
			}
		}
	}
}

func TestRejects(t *testing.T) {
	blosc, err := os.ReadFile("testdata/blosc.vdb")
	if err != nil {
		t.Fatal(err)
	}
	kind, data := scaling(mgl64.Vec3{}, mgl64.Vec3{1, 1, 1})
	one := map[[3]int32]float32{{}: 1}
	good := func() *testGrid {
		return &testGrid{name: "density", mapKind: kind, mapData: data, voxels: one}
	}
	set := good()
	set.class = "level set"
	bent := good()
	bent.mapKind = "NonlinearFrustumMap"
	vector := good()
	vector.kind = "Tree_vec3s_5_4_3"
	fog := good()
	fog.background = .1
	old := file(0, false, good())
	old[8] = 213
	for _, c := range []struct {
		name, says string
		data       []byte
	}{
		{"blosc", "zip", blosc}, {"level set", "level set", file(0, false, set)}, {"frustum", "Frustum", file(0, false, bent)},
		{"vector", "usual name", file(0, false, vector)}, {"background", "all space", file(0, false, fog)}, {"old", "213", old},
	} {
		f, err := Open(c.data)
		if err == nil {
			_, err = f.Volume(Options{})
		}
		if err == nil || !strings.Contains(err.Error(), c.says) || c.name != "vector" && !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if _, err := Open([]byte("not a volume at all")); err == nil {
		t.Error("read a text")
	}
	if _, err := open(t, file(0, false, good())).Float("density", 0); err == nil {
		t.Error("went past the limit of leaves")
	}
}

// Damaged files give an error or other values, never a crash.
func TestDamaged(t *testing.T) {
	kind, data := scaling(mgl64.Vec3{}, mgl64.Vec3{1, 1, 1})
	var files [][]byte
	for c := range uint32(4) {
		files = append(files, file(c, c == 2, &testGrid{name: "density", mapKind: kind, mapData: data, voxels: cube(0, 9, func(x, y, z int32) float32 { return float32(x + 1) })}))
	}
	rnd := rand.New(rand.NewPCG(3, 4))
	for i := range 800 {
		bad := slices.Clone(files[i%4])
		if i%3 == 0 {
			bad = bad[:rnd.IntN(len(bad))]
		}
		for range 1 + rnd.IntN(4) {
			if n := len(bad); n > 0 {
				at := rnd.IntN(n)
				if i%2 == 0 {
					at = rnd.IntN(min(n, 600))
				}
				bad[at] = byte(rnd.Uint32())
			}
		}
		if f, err := Open(bad); err == nil {
			_, _ = f.Volume(Options{MaxSide: 32, MaxLeaves: 64})
		}
	}
}

func TestVolumeKeepsVoxels(t *testing.T) {
	kind, data := scaling(mgl64.Vec3{1, 0, -1}, mgl64.Vec3{.5, .25, .5})
	value := func(x, y, z int32) float32 { return float32(1+x) + float32(y)*.1 + float32(z)*.01 }
	dense := &testGrid{name: "density", mapKind: kind, mapData: data, voxels: cube(0, 20, value)}
	// The flame has voxels twice the size.
	flameKind, flameData := scaling(mgl64.Vec3{1, 0, -1}, mgl64.Vec3{1, .5, 1})
	flame := &testGrid{name: "flame", mapKind: flameKind, mapData: flameData, voxels: cube(2, 6, func(x, y, z int32) float32 { return float32(x) })}
	f := open(t, file(3, false, dense, flame))
	near := func(a, b, within float32) bool { return mgl32.Abs(a-b) <= within }

	v, err := f.Volume(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if v.Bricks != [3]uint32{3, 3, 3} || !v.Min.ApproxEqualThreshold(mgl32.Vec3{.5, -.25, -1.5}, 1e-6) || !v.Max.ApproxEqualThreshold(mgl32.Vec3{12.5, 5.75, 10.5}, 1e-5) {
		t.Fatal(v.Bricks, v.Min, v.Max)
	}
	for _, p := range [][3]int32{{0, 0, 0}, {20, 20, 20}, {3, 17, 8}, {7, 8, 9}} {
		if got := v.At(uint32(p[0]+1), uint32(p[1]+1), uint32(p[2]+1)); !near(got.Density, value(p[0], p[1], p[2]), 1e-3) {
			t.Fatal(p, got, value(p[0], p[1], p[2]))
		}
	}
	if v.At(0, 5, 5).Density != 0 || v.At(22, 5, 5).Density != 0 {
		t.Fatal("no margin")
	}
	// Voxel 9 of density is 4.5 of the flame.
	if got := v.At(10, 10, 10).Emission; !near(got, 4.5, .03) {
		t.Fatal("flame", got)
	}

	// Z up: file (x, y, z) is (x, z, -y).
	v, err = f.Volume(Options{ZUp: true, Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	size := v.Max.Sub(v.Min)
	at := func(p mgl32.Vec3) float32 {
		var c [3]uint32
		for k := range 3 {
			c[k] = uint32(math.Round(float64((p[k] - v.Min[k]) / size[k] * float32(v.Bricks[k]*gfx.VolumeBrick))))
		}
		return v.At(c[0], c[1], c[2]).Density
	}
	if got, want := at(mgl32.Vec3{2 * (1 + 3*.5), 2 * (-1 + 8*.5), -2 * 17 * .25}), value(3, 17, 8); !near(got, want, 1e-3) {
		t.Fatal("turned", got, want)
	}

	// A coarser grid keeps the amount of smoke.
	amount := func(v *gfx.VolumeData) float64 {
		size, sum := v.Max.Sub(v.Min), 0.
		for z := range v.Bricks[2] * 8 {
			for y := range v.Bricks[1] * 8 {
				for x := range v.Bricks[0] * 8 {
					sum += float64(v.At(x, y, z).Density)
				}
			}
		}
		return sum * float64(size[0]*size[1]*size[2]) / float64(v.Bricks[0]*v.Bricks[1]*v.Bricks[2]*512)
	}
	fine, _ := f.Volume(Options{})
	coarse, err := f.Volume(Options{MaxSide: 12})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := amount(fine), amount(coarse); coarse.Bricks != [3]uint32{2, 2, 2} || math.Abs(a-b) > .03*a {
		t.Fatal(coarse.Bricks, a, b)
	}
}

// A grid that is turned lands on straight cells in the right place.
func TestVolumeTurned(t *testing.T) {
	m := mgl64.Translate3D(3, 0, 0).Mul4(mgl64.HomogRotate3DZ(math.Pi / 4)).Mul4(mgl64.Scale3D(.1, .1, .1))
	g := &testGrid{name: "density", mapKind: "AffineMap", mapData: m[:], voxels: cube(0, 20, func(x, y, z int32) float32 { return 1 })}
	v, err := open(t, file(0, false, g)).Volume(Options{})
	if err != nil {
		t.Fatal(err)
	}
	// The square stands on its corner at x = 3, and is 2.8 high.
	if !(math.Abs(float64(v.Min[1])) < .15) || !(math.Abs(float64(v.Min[0])-1.5) < .15) {
		t.Fatal(v.Min, v.Max)
	}
	cell := (v.Max[0] - v.Min[0]) / float32(v.Bricks[0]*8)
	get := func(x, y float32) float32 {
		return v.At(uint32((x-v.Min[0])/cell+.5), uint32((y-v.Min[1])/cell+.5), 10).Density
	}
	if a, b, c := get(3, 1.4), get(3, .3), get(2, .3); a < .99 || b < .99 || c != 0 {
		t.Fatal(a, b, c)
	}
}

func TestVolumeEmpty(t *testing.T) {
	kind, data := scaling(mgl64.Vec3{}, mgl64.Vec3{1, 1, 1})
	v, err := open(t, file(2, true, &testGrid{name: "density", mapKind: kind, mapData: data})).Volume(Options{})
	if err != nil || len(v.Points) != 0 || v.Validate() != nil {
		t.Fatal(v, err)
	}
}

// One bad voxel or tile of a simulation leaves the rest of the smoke.
func TestVolumeNotFinite(t *testing.T) {
	kind, data := scaling(mgl64.Vec3{}, mgl64.Vec3{1, 1, 1})
	volume := func(half bool, bad float32) (v *gfx.VolumeData, warnings []string) {
		g := &testGrid{name: "density", mapKind: kind, mapData: data, tiles: []Tile{{[3]int32{32, 0, 0}, 8, bad, true}},
			voxels: cube(0, 20, func(x, y, z int32) float32 {
				if x == 3 && y == 4 && z == 5 {
					return bad
				}
				return 1
			})}
		v, err := open(t, file(0, half, g)).Volume(Options{Warn: func(format string, args ...any) { warnings = append(warnings, fmt.Sprintf(format, args...)) }})
		if err != nil {
			t.Fatal(err)
		}
		return v, warnings
	}
	want, warnings := volume(false, 0)
	if len(want.Points) == 0 || len(warnings) != 0 {
		t.Fatal(len(want.Points), warnings)
	}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		got, warnings := volume(false, float32(bad))
		if got.Bricks != want.Bricks || !slices.Equal(got.Points, want.Points) {
			t.Errorf("%v: %d bricks and %d points, want %d and %d", bad, got.Bricks, len(got.Points), want.Bricks, len(want.Points))
		}
		if len(warnings) != 1 || !strings.Contains(warnings[0], "2 values") {
			t.Errorf("%v: %q", bad, warnings)
		}
	}
}

// An entry of the list whose grid ends before it would be read over and over.
func TestGridListLoop(t *testing.T) {
	kind, data := scaling(mgl64.Vec3{}, mgl64.Vec3{1, 1, 1})
	b := file(0, false, &testGrid{name: "density", mapKind: kind, mapData: data, voxels: map[[3]int32]float32{{}: 1}})
	const count = 8 + 12 + 1 + 36 + 4 // of the grids, in front of the first entry
	binary.LittleEndian.PutUint32(b[count:], 2000)
	end := count + 4 + 4 + len("density") + 4 + len(floatTree) + 4 + 16
	binary.LittleEndian.PutUint64(b[end:], count+4)
	if f, err := Open(b); err == nil {
		t.Errorf("read %d grids", len(f.Grids))
	}
}
