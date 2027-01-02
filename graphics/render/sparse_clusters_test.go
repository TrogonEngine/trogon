package render

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Match the entire packed CPU result, including cells cleared since the
// previous frame. Starting from a fresh buffer forces a full rebuild.
func checkPackedClusters(t *testing.T, name string, got, want *lightBuffers) {
	t.Helper()
	if got.clusterData != want.clusterData || !bytes.Equal(got.indexData, want.indexData) ||
		!bytes.Equal(got.lightData, want.lightData) || got.dirty || got.filled != want.filled {
		t.Fatalf("%s: mismatched packed clusters, index lengths %d / %d", name, len(got.indexData), len(want.indexData))
	}
	for _, b := range got.indexData[len(got.indexData):cap(got.indexData)] {
		if b != 0 {
			t.Fatalf("%s: trimmed mask retained a light", name)
		}
	}
}

func TestSparseClusterMasks(t *testing.T) {
	var lb lightBuffers
	lb.words = clusterWords(MaxLights)
	spans := make([]clusterSpan, MaxLights)
	last := clusterSpan{x0: 15, x1: 15, y0: 8, y1: 8, z0: 23, z1: 23}
	for i := range spans {
		spans[i] = noClusters()
	}
	build := func(buf *lightBuffers, n int) {
		buf.reset()
		for i := range n {
			buf.add(&gfx.Light{}, -1, spans[i])
		}
		buf.fill()
	}
	check := func(name string, n int, dirty bool) {
		t.Helper()
		var fresh lightBuffers
		fresh.words = lb.words
		lb.pending = false
		build(&lb, n)
		build(&fresh, n)
		checkPackedClusters(t, name, &lb, &fresh)
		if lb.pending != dirty {
			t.Fatalf("%s: pending=%v", name, lb.pending)
		}
	}
	check("initial", MaxLights, true)
	check("static", MaxLights, false)
	for _, i := range []int{0, 7, 8, 31, 32, 255, 256, MaxLights - 1} {
		spans[i] = last
	}
	check("last cell, eight lights", MaxLights, true)
	spans[MaxLights-1] = noClusters()
	check("shrink last word", MaxLights, true)
	spans[MaxLights-1] = clusterSpan{}
	check("empty to first cell", MaxLights, true)
	for _, i := range []int{0, 7, 8, 31, 32, 255, 256, MaxLights - 1} {
		spans[i] = noClusters()
	}
	check("clear all", MaxLights, true)
	for i := range 9 {
		spans[i] = clusterSpan{x1: int32(i)}
	}
	check("nine changed", MaxLights, true)
	check("shrink count", 4, true)
	check("restore count", MaxLights, true)
	lb.reset()
	lb.add(&gfx.Light{}, -1, last) // abandoned frame, never packed
	spans[1] = last
	check("interrupted", MaxLights, true)
	// Recreate a backend switch in which compute overwrites both buffers.
	lb.gpu = &viewClusterGPU{}
	lb.reset()
	lb.bounded = true
	lb.selectGPU(gpuClusterThreshold)
	lb.bounded = false
	for i := range spans {
		lb.add(&gfx.Light{}, -1, spans[i])
	}
	lb.filled, lb.dirty = len(spans), false
	lb.selectGPU(0)
	check("back to CPU", MaxLights, true)
	check("empty", 0, true)
	check("static empty", 0, false)
}

func sparseClusterLights() []gfx.Light {
	lights := make([]gfx.Light, DefaultLocalLights)
	for i := range lights {
		lights[i] = gfx.Light{Type: gfx.LightType(i % 2), Position: mgl32.Vec3{float32(i%16) - 8, 2, -float32(i / 16)}, Range: 5, Intensity: 1}
	}
	return lights
}

func sparseClusterFrame(lb *lightBuffers, lights []gfx.Light, view, proj mgl32.Mat4) {
	lb.reset()
	lb.setView(view, proj)
	for i := range lights {
		lb.add(&lights[i], -1, lightSpan(&lights[i], view, proj, 0.1))
	}
	lb.fill()
}

func TestSparseClusterSequences(t *testing.T) {
	lights := sparseClusterLights()
	view := mgl32.LookAtV(mgl32.Vec3{0, 3, 6}, mgl32.Vec3{}, mgl32.Vec3{0, 1, 0})
	proj := gfx.PerspectiveReverseZ(1, 16.0/9, 0.1)
	var lb lightBuffers
	for frame := range 55 {
		if frame%11 == 0 {
			proj[8] = 0.05 - proj[8]
		}
		if frame%13 == 0 {
			view[12] = 0.25 - view[12]
		}
		for j := range frame % 11 {
			k := (frame*23 + j*73) % len(lights)
			lights[k].Position[0] += float32(j+1) / 2
		}
		var fresh lightBuffers
		sparseClusterFrame(&lb, lights, view, proj)
		sparseClusterFrame(&fresh, lights, view, proj)
		checkPackedClusters(t, fmt.Sprint(frame), &lb, &fresh)
	}
	run := func() {
		lights[10].Position[0] = -lights[10].Position[0]
		sparseClusterFrame(&lb, lights, view, proj)
	}
	if n := testing.AllocsPerRun(50, run); n != 0 {
		t.Fatalf("%v allocations per sparse frame", n)
	}
}

// Keep this fixture compatible with the original full rebuild for paired runs.
func BenchmarkClusterSparse(b *testing.B) {
	view := mgl32.LookAtV(mgl32.Vec3{0, 3, 6}, mgl32.Vec3{}, mgl32.Vec3{0, 1, 0})
	proj := gfx.PerspectiveReverseZ(1, 16.0/9, 0.1)
	for _, changed := range []int{1, 8, 32} {
		b.Run(fmt.Sprint(changed), func(b *testing.B) {
			lights := sparseClusterLights()
			var lb lightBuffers
			dx := float32(0.5)
			frame := func() {
				for j := range changed {
					k := (8 + 73*j) % len(lights)
					lights[k].Position[0] += dx
				}
				dx = -dx
				sparseClusterFrame(&lb, lights, view, proj)
			}
			frame()
			frame()
			b.ReportAllocs()
			for b.Loop() {
				frame()
			}
		})
	}
}
