package render

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func fanBlade(t *testing.T) *LiquidField {
	t.Helper()
	mesh := shapes.CubeMesh()
	for k := 0; k < len(mesh.Vertices); k += mesh.Format.Floats() {
		mesh.Vertices[k] *= .70
		mesh.Vertices[k+1] *= .12
		mesh.Vertices[k+2] *= .15
	}
	f, err := NewMeshDistanceField(mesh, .05)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestSmokeMeshField(t *testing.T) {
	f := fanBlade(t)
	for _, point := range []struct {
		p    mgl32.Vec3
		want float32
	}{
		{mgl32.Vec3{}, -.12}, {mgl32.Vec3{.64, 0, 0}, -.06},
		{mgl32.Vec3{.73, 0, 0}, .03}, {mgl32.Vec3{0, 0, -.175}, .025},
	} {
		if d := f.sampleSolid(point.p); !within(d, point.want, .006) {
			t.Errorf("sample %v = %v, want %v", point.p, d, point.want)
		}
	}
	broken := shapes.CubeMesh()
	broken.Indices[0] = math.MaxUint32
	if _, err := NewMeshDistanceField(broken, .1); err == nil {
		t.Error("accepted missing vertex")
	}
}

func TestVulkanSmokeObstacles(t *testing.T) {
	const n = 33
	const count = n * n * n
	s := volumeStage(t, Config{AntiAliasing: AAOff})
	dev := s.r.dev
	s.r.dev = readableStorage{dev}
	volume, err := s.r.NewSmoke(SmokeConfig{Grid: n, Turbulence: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer volume.Close()
	step := SmokeStep{Width: 3.2, Seconds: 1. / 30, Wind: mgl32.Vec3{2, .4, 0}, Sources: []SmokeSource{
		{Position: mgl32.Vec3{1.15, .65, 1.6}, Radius: .34, Density: 12, Heat: 3, Updraft: 14},
	}}
	// Four side walls, end caps, and a sealed partition at x=2.3.
	duct, err := NewLiquidField(mgl32.Vec3{}, mgl32.Vec3{3.2, 3.2, 3.2}, .1, func(p mgl32.Vec3) float32 {
		bound := min(p[0], p[1], p[2], 3.2-p[0], 3.2-p[1], 3.2-p[2]) - .25
		return min(bound, mgl32.Abs(p[0]-2.3)-.11)
	})
	if err != nil {
		t.Fatal(err)
	}
	solids := []SmokeSolid{{Field: duct}, {Field: fanBlade(t), Position: mgl32.Vec3{1.2, 1.65, 1.6}, Spin: mgl32.Vec3{0, 3, 0}}}
	if err := volume.StepWithSolids(step, []SmokeSolid{{}}); err == nil {
		t.Fatal("accepted missing obstacle")
	}
	before := volume.size
	for tick := range 100 {
		solids[1].Rotation = mgl32.QuatRotate(float32(tick)*step.Seconds*3, mgl32.Vec3{0, 1, 0})
		if err := volume.StepWithSolids(step, solids); err != nil {
			t.Fatal(err)
		}
	}
	if volume.size != before+8*count {
		t.Fatal("obstacle memory", volume.size-before)
	}
	read := func(id gfx.BufferID, bytes int) []byte {
		out := make([]byte, bytes)
		if err := dev.(gfx.BufferReader).ReadBuffer(id, 0, out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	raw := read(volume.state[0], 16*count)
	push := read(volume.push, 8*count)
	var mass, high, leak, pre, post, drive float64
	var fluid int
	for k := range count {
		xyz := [3]int{k % n, k / n % n, k / (n * n)}
		density := float64(halfValue(raw[16*k+6:]))
		wall := volume.wallData[8*k:]
		if wall[7]&128 != 0 {
			if density != 0 || halfValue(raw[16*k+8:]) != 0 {
				t.Fatal("hot gas inside obstacle", xyz)
			}
			for j := range 3 {
				expected := halfValue(wall[2*j:])
				if halfValue(raw[16*k+j*2:]) != expected {
					t.Fatal("wall velocity mismatch", xyz)
				}
				drive += math.Abs(float64(expected))
			}
			continue
		}
		mass += density
		if xyz[1] > 19 {
			high += density
		}
		if xyz[0] >= 25 {
			leak += density
		}
		before := float64(math.Float32frombits(binary.LittleEndian.Uint32(push[k*8+4:])))
		var after float64
		for j, offset := range []int{1, n, n * n} {
			if xyz[j] == 0 || xyz[j] == n-1 {
				t.Fatal("duct not sealed", xyz)
			}
			after += float64(halfValue(raw[16*k+2*j:]) - halfValue(raw[16*(k-offset)+2*j:]))
		}
		pre += before * before
		post += after * after
		fluid++
	}
	t.Logf("mass %.4f, downstream %.4f, leakage %.6f, wall motion %.2f, divergence RMS %.6f to %.6f", mass, high, leak, drive, math.Sqrt(pre/float64(fluid)), math.Sqrt(post/float64(fluid)))
	if !(mass > 0 && high > .01*mass && leak == 0 && drive > 0 && post < .25*pre) {
		t.Error("sealed fan duct")
	}
	step.Reset = true
	step.Sources[0].Position = solids[1].Position
	if err := volume.Step(step); err != nil {
		t.Fatal(err)
	}
	clear := read(volume.state[2], 16*count)
	if halfValue(clear[16*(12+n*(16+n*16))+6:]) <= 0 {
		t.Error("fan survived removal")
	}
}
