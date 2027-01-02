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
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestVulkanVolumeRefinement(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	const side = 192
	var profiles [3][side]float64
	for index, budget := range []int{0, 2048, plumeCells} {
		t.Run(fmt.Sprint(budget), func(t *testing.T) {
			s := newStage(t, side, side, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, DisableRayTracing: true, VolumeLightRefinement: budget})
			s.looksDown(3)
			s.p.Environment.Intensity = .00001
			s.p.Environment.Exposure = 1
			for _, sign := range []float32{-1, 1} {
				s.put(shapes.CubeMesh(), matte(.01), mgl32.Vec3{1.3, 0, sign * .828}, mgl32.Vec3{.03, 2, .8})
			}
			dev := s.r.dev
			s.r.dev = readableStorage{dev}
			smoke := s.volume(block(t, 2, gfx.VolumePoint{Density: 1}))
			s.r.dev = dev
			s.p.Volumes = []gfx.Volume{{Volume: smoke, Transform: mgl32.Scale3D(1, .3, 1), Density: 1.5}}
			s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{2.5, 0, 0}, Color: mgl32.Vec3{0, 1, 0}, Intensity: 30, Range: 8, Shadows: true}}
			px := s.settle(3)
			for y := range side {
				for x := side/2 - 6; x < side/2+6; x++ {
					v := px[y*side+x]
					profiles[index][y] += float64(v[1]-v[0]) / 12
				}
			}
			var timings []time.Duration
			for range 5 {
				s.p.Frame++
				stats, err := s.r.ProfileFrame(s.p)
				if err != nil {
					t.Fatal(err)
				}
				for _, pass := range stats {
					if pass.Name == "volume-light" {
						timings = append(timings, pass.GPU)
					}
				}
			}
			slices.Sort(timings)
			grid := &s.r.plumes
			count := 0
			if budget > 0 {
				buf := make([]byte, 4*plumeCells)
				base := grid.detail[0]
				if err := dev.(gfx.BufferReader).ReadBuffer(grid.light, 4*uint64(base), buf); err != nil {
					t.Fatal(err)
				}
				seen := make(map[uint32]bool)
				for k := range plumeCells {
					word := binary.LittleEndian.Uint32(buf[4*k:])
					if word == 0 {
						continue
					}
					if word < base+plumeCells || word+14 > base+grid.detail[2] || seen[word] {
						t.Fatalf("invalid refinement address %d", word)
					}
					seen[word] = true
					count++
				}
				if count == 0 || count > budget || budget == plumeCells && count != budget {
					t.Fatal("invalid refined count", count)
				}
			}
			t.Logf("%d active, %d extra bytes, lighting %v, slit %0.4f", count, gfx.MaxVolumes*4*grid.detail[2], timings, profiles[index][side/2-1:side/2+14])
		})
	}
	if t.Failed() {
		return
	}
	// Average the two shoulders. Interpolate the 90% and 10% crossings
	// against the dense peak so loss of beam contrast counts as error.
	peak := slices.Max(profiles[2][:])
	if !(peak > .001) {
		t.Fatal("missing slit")
	}
	var errors [2]float64
	var width [3]float64
	for k, p := range profiles {
		for _, sign := range []int{-1, 1} {
			edge := func(f float64) float64 {
				start := side / 2
				if sign < 0 {
					start--
				}
				for j := 1; j < side/2; j++ {
					a, b := p[start+sign*(j-1)], p[start+sign*j]
					if a >= f*peak && b < f*peak {
						return float64(j-1) + (a-f*peak)/(a-b)
					}
				}
				return 0
			}
			width[k] += .5 * (edge(.1) - edge(.9))
		}
		if k == 2 {
			continue
		}
		for j, v := range p {
			d := (v - profiles[2][j]) / peak
			errors[k] += d * d
		}
		errors[k] = math.Sqrt(errors[k] / side)
	}
	t.Logf("10-90 widths %.3f px, relative RMS %.6f", width, errors)
	if width[2] <= 0 || !(errors[1] < .75*errors[0]) || math.Abs(width[1]-width[2]) > .75 {
		t.Error("sparse grid failed to resolve the slit")
	}
}
