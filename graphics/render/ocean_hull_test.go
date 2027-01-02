package render

import (
	"bytes"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestHullContact(t *testing.T) {
	h := WaterlineHull{Along: mgl32.Vec2{1, 0}, HalfLength: 2, DistanceScale: 1,
		HalfBeam: 1}
	for _, p := range [][3]float32{{0, 0, -1}, {-2, 0, 0}, {0, 1, 0}, {5, 5, 5}, {1, 2, 1}} {
		if d := h.Distance(p[0], p[1]); d != p[2] {
			t.Fatal(p, d)
		}
	}
	if !h.valid() {
		t.Fatal("valid hull")
	}
	h.Along = mgl32.Vec2{}
	if h.valid() {
		t.Fatal("accepted zero direction")
	}
}

// Real buffer readback. Check both directions of the CPU/GPU handoff,
// bed revision changes, open water, and the lazy GI snapshot after the
// caller has recycled its hull data.
func TestVulkanResidentSwell(t *testing.T) {
	s, o, read := seaStageWithHost(t, 64, 64, OceanConfig{Grid: 176, Radius: 180, Amplitude: .151, WindAngle: 1.2740903, Workers: 6}, true)
	ref, f := coastalOcean(t, 1)
	f.Wakes = wakeSequence()
	m, _ := s.r.meshes.Get(meshHandle(o.mesh))
	var p gfx.FramePacket
	data := make([]byte, len(o.data))
	var worst float32
	for j := range 10 {
		f.BedRevision = uint64(1 + j/5)
		f.Seconds = .13 * float64(j)
		f.Bed = func(x, z float32) float32 { return x*.02 + z*.01 - float32(f.BedRevision)*.3 }
		f.Hulls = []WaterlineHull{{Center: mgl32.Vec2{float32(j) * .07, -34}, Along: mgl32.Vec2{.8, .6}, HalfLength: 2, DistanceScale: 2.6, HalfBeam: .7, Clip: 3.1, Stern: [4]float32{0, -.4, 0, -.2}, Bow: [4]float32{0, -.5, -.1}}}
		if j == 4 || j == 7 {
			f.Hulls = nil
		}
		if j == 6 {
			f.BedRevision = 0
		}
		if j >= 8 {
			f.Bed = nil
		}
		p.Reset()
		if err := ref.Append(&p, f); err != nil {
			t.Fatal(err)
		}
		if j == 3 || j == 4 {
			f.Bed = func(x, z float32) float32 { panic("static bed resampled") }
		}
		if err := o.Append(s.p, f); err != nil {
			t.Fatal(err)
		}
		if got := o.gpuSwell && m.swell.resident; got != (j >= 2 && j != 6) {
			t.Fatalf("frame %d resident=%v", j, got)
		}
		clear(f.Hulls)
		if err := read.ReadBuffer(m.vbuf, 0, data); err != nil {
			t.Fatal(err)
		}
		for k := 0; k < len(data); k += 4 {
			d := float32(math.Abs(float64(readStreamFloat(data[k:]) - readStreamFloat(ref.data[k:]))))
			limit := float32(2e-5)
			if lane := k % meshVertexStride / 4; lane == 3 || lane == 5 {
				limit = 1e-4
			}
			if !(d < limit) {
				t.Fatalf("frame %d vertex %d lane %d difference %g", j, k/meshVertexStride, k%meshVertexStride/4, d)
			}
			if k%meshVertexStride == 44 {
				worst = max(worst, d)
			}
		}
		for x := -5; x <= 5; x++ {
			y, ok := o.HeightAt(float32(x), -34)
			if yy, hit := ref.HeightAt(float32(x), -34); ok != hit || y != yy {
				t.Fatalf("frame %d height %g vs %g", j, y, yy)
			}
		}
		if !bytes.Equal(o.live.host(), ref.data) {
			t.Fatalf("frame %d stale host mesh", j)
		}
	}
	t.Log("maximum contact error", worst)
}
