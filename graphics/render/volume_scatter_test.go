package render

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestVolumeScatteringBudget(t *testing.T) {
	for _, n := range []int{-1, 1, 9} {
		d := null.New(null.Config{})
		r, err := New(d, Config{VolumeScatteringOrders: n})
		if err == nil {
			_ = r.Close()
			t.Errorf("accepted %d orders", n)
		}
		_ = d.Close()
	}
}

func scatterStage(t *testing.T, orders int) *stage {
	t.Helper()
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, VolumeScatteringOrders: orders})
	s.looksDown(5)
	s.p.Environment.Intensity = .00001
	s.p.Environment.Exposure = 1
	dev := s.r.dev
	s.r.dev = readableStorage{dev}
	smoke := s.volume(block(t, 2, gfx.VolumePoint{Density: 1}))
	s.r.dev = dev
	s.p.Volumes = []gfx.Volume{{Volume: smoke, Transform: mgl32.Ident4(), Density: 2, Albedo: mgl32.Vec3{1, 1, 1}}}
	s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{.8, 0, 0}, Color: mgl32.Vec3{0, 1, 0}, Intensity: 4, Range: .48}}
	return s
}

// Measure only the lamp's green excess, outside its direct range.
func scatterSignal(px []mgl32.Vec3, x, y int) float64 {
	v := px[64*y+x]
	return float64(v[1] - v[0])
}

func TestVulkanVolumeJoin(t *testing.T) {
	s := scatterStage(t, 2)
	whole := s.settle(2)
	single := s.p.Volumes[0]
	s.p.Volumes = []gfx.Volume{single, single}
	for i, x := range []float32{-.5, .5} {
		s.p.Volumes[i].Transform = mgl32.Translate3D(x, 0, 0).Mul4(mgl32.Scale3D(.5, 1, 1))
	}
	split := s.settle(2)
	slices.Reverse(s.p.Volumes)
	reversed := s.settle(2)
	var power, err, delta, left float64
	for y := 26; y < 38; y++ {
		for x := 28; x < 36; x++ {
			a := scatterSignal(whole, x, y)
			b := scatterSignal(split, x, y)
			c := scatterSignal(reversed, x, y)
			power += a * a
			err += (a - b) * (a - b)
			delta += (b - c) * (b - c)
			if x < 32 {
				left += b
			}
		}
	}
	t.Logf("join relative RMS %.5f, reversed %.5f, left %.5f", math.Sqrt(err/power), math.Sqrt(delta/power), left/48)
	if left < .05 || power <= 0 || math.Sqrt(err/power) > .12 || math.Sqrt(delta/power) > .005 {
		t.Error("discontinuity at plume boundary")
	}
	// Two coincident half-density volumes must give the same result.
	single.Density *= .5
	s.p.Volumes = []gfx.Volume{single, single}
	overlap := s.settle(2)
	a, b := scatterSignal(whole, 31, 32), scatterSignal(overlap, 31, 32)
	if math.Abs(a-b) > .02*a {
		t.Errorf("overlap %.6g, whole %.6g", b, a)
	}
}

func TestVulkanVolumePhase(t *testing.T) {
	s := scatterStage(t, 2)
	s.p.Lights[0].Position = mgl32.Vec3{.59, -.65, 0}
	read := func(g float32) float64 {
		s.p.Volumes[0].Anisotropy = g
		px := s.settle(1)
		sum := 0.0
		for y := 29; y < 35; y++ {
			for x := 30; x < 33; x++ {
				sum += scatterSignal(px, x, y)
			}
		}
		return sum / 18
	}
	lo, hi := math.Inf(1), 0.0
	for k := 0; k <= 8; k++ {
		s.p.Volumes[0].Transform = mgl32.HomogRotate3DY(float32(k) * math.Pi / 16)
		v := read(.55)
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	forward, isotropic, back := read(.55), read(0), read(-.55)
	t.Logf("90 degree variation %.4f, forward %.5f, isotropic %.5f, backward %.5f", hi/lo-1, forward, isotropic, back)
	if lo <= 0 || hi > 1.15*lo || forward < 1.1*isotropic || isotropic < 1.1*back {
		t.Error("directional scattering")
	}
}

func TestVulkanVolumeOrders(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	type chamber struct{ density, albedo float32 }
	cases := []chamber{{1, .45}, {3, .7}, {5, .95}}
	var energy [4][3]float64
	for index, orders := range []int{2, 3, 4, 6} {
		t.Run(fmt.Sprint(orders), func(t *testing.T) {
			s := scatterStage(t, orders)
			// Close the box just outside the smoke. Leave the camera inside.
			for axis := range 3 {
				for _, sign := range []float32{-1, 1} {
					at, size := mgl32.Vec3{}, mgl32.Vec3{6, 6, 6}
					at[axis] = sign * 5.5
					size[axis] = .08
					s.put(shapes.CubeMesh(), matte(.001), at, size)
				}
			}
			var imageSum [3]float64
			for j, c := range cases {
				s.p.Volumes[0].Density = c.density
				s.p.Volumes[0].Albedo = mgl32.Vec3{c.albedo, c.albedo, c.albedo}
				px := s.settle(2)
				for y := 19; y < 45; y++ {
					for x := 19; x < 45; x++ {
						imageSum[j] += scatterSignal(px, x, y)
					}
				}
				// In thick smoke more orders can bring light to the camera
				// even as the energy of each successive order decreases.
				// Integrate all grid nodes with trapezoidal boundary weights.
				buf := make([]byte, 8*plumeCells)
				grid := &s.r.plumes
				if err := s.r.dev.(gfx.BufferReader).ReadBuffer(grid.light, 4*uint64(grid.uniforms.Items[0].Place[2]), buf); err != nil {
					t.Fatal(err)
				}
				for k := range plumeCells {
					v := binary.LittleEndian.Uint32(buf[k*8+4:])
					weight := 1.0
					for _, pos := range []int{k % plumeGrid, k / plumeGrid % plumeGrid, k / plumeGrid / plumeGrid} {
						if pos == 0 || pos == plumeGrid-1 {
							weight *= .5
						}
					}
					energy[index][j] += weight * math.Ldexp(float64((v>>9)&511), int(v>>27)-24)
				}
			}
			var timings []time.Duration
			for range 3 {
				s.p.Frame++
				samples, err := s.r.ProfileFrame(s.p)
				if err != nil {
					t.Fatal(err)
				}
				for _, sample := range samples {
					if sample.Name == "volume-light" {
						timings = append(timings, sample.GPU)
					}
				}
			}
			slices.Sort(timings)
			t.Logf("orders %d, grid %.3f, camera %.5f, lighting times %v", orders, energy[index], imageSum, timings)
		})
	}
	for j, c := range cases {
		a, b, d, e := energy[0][j], energy[1][j], energy[2][j], energy[3][j]
		if !(a > 0 && b > a && d > b && e >= d && e < a/(1-float64(c.albedo)) && (d-b) < (b-a) && .5*(e-d) < (d-b)) {
			t.Errorf("chamber %+v failed to converge: %g %g %g %g", c, a, b, d, e)
		}
	}
}
