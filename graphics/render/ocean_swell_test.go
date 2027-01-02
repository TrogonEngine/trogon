package render

import (
	"bytes"
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Include both handoff directions, shallow water, changes of origin,
// and the portable GI fallback. Read the actual device buffer.
func TestVulkanSwellParity(t *testing.T) {
	for _, shore := range []bool{false, true} {
		cfg := OceanConfig{Grid: 176, Radius: 180, Amplitude: .151, WindAngle: 1.2740903, Workers: 6, ShoreBreak: shore, ShoreSeed: 963854}
		t.Run(map[bool]string{false: "open", true: "packets"}[shore], func(t *testing.T) { checkSwellParity(t, cfg) })
	}
}
func checkSwellParity(t *testing.T, cfg OceanConfig) {
	s, o, read := seaStageWithHost(t, 64, 64, cfg, true)
	cfg.Workers = 1
	ref, f := coastalTestScene(t, cfg)
	f.Wakes = wakeSequence()
	var p gfx.FramePacket
	m, _ := s.r.meshes.Get(meshHandle(o.mesh))
	data := make([]byte, len(o.data))
	f.Waterline = func(x, z float32) float32 {
		if x < -9 || x > 9 {
			return float32(math.Inf(1))
		}
		return x*x*.1 - 1
	}
	worst := float32(0)
	for j := range 10 {
		if j == 5 {
			f.Center[0] += .375
		}
		if j == 9 {
			f.Refraction = nil
		}
		f.Calm = float32(j) * .1
		f.Origin = [2]float64{8e6 + .25*float64(j), -3e6}
		f.Seconds = 86400 + .17*float64(j)
		f.Bed = func(x, z float32) float32 { return .06*x + .015*z - float32(j)*.2 }
		p.Reset()
		if err := ref.Append(&p, f); err != nil {
			t.Fatal(err)
		}
		if err := o.Append(s.p, f); err != nil {
			t.Fatal(err)
		}
		if want := j < 9 && j%5 >= 2; want != o.gpuSwell {
			t.Fatalf("frame %d: GPU swells %v, want %v", j, o.gpuSwell, want)
		}
		if err := read.ReadBuffer(m.vbuf, 0, data); err != nil {
			t.Fatal(err)
		}
		for k := 0; k < len(data); k += 4 {
			d := float32(math.Abs(float64(readStreamFloat(data[k:]) - readStreamFloat(ref.data[k:]))))
			// The transverse projection is well conditioned on the GPU.
			// The host subtracts squared lengths, so the normal near
			// the wedge axis can differ by ~0.005 degrees.
			tolerance := float32(2e-5)
			if lane := k % meshVertexStride / 4; lane == 3 || lane == 5 {
				tolerance = 1e-4
			}
			if !(d < tolerance) {
				t.Fatalf("frame %d vertex %d lane %d: %g vs %g", j, k/meshVertexStride, k%meshVertexStride/4, readStreamFloat(data[k:]), readStreamFloat(ref.data[k:]))
			}
			worst = max(worst, d)
		}
		for i := -40; i <= 40; i++ {
			x, z := float32(i)+.125, float32(i%11)-34
			y, ok := o.HeightAt(x, z)
			if want, hit := ref.HeightAt(x, z); ok != hit || y != want {
				t.Fatalf("frame %d: height %g,%v vs %g,%v", j, y, ok, want, hit)
			}
		}
		if j == 3 || j == 8 {
			if !bytes.Equal(o.live.host(), ref.data) {
				t.Fatalf("frame %d: host mesh diverged", j)
			}
		}
	}
	t.Log("max absolute component error", worst)
}

// Exercise the lazy surface without a graphics adapter. In particular,
// the game reuses its wake slice as soon as Append returns.
func TestSwellHostSnapshot(t *testing.T) {
	o, f := coastalOcean(t, 1)
	f.Wakes = wakeSequence()
	f.Bed = func(x, z float32) float32 { return -.1 + z*.025 }
	f.Waterline = func(x, z float32) float32 { return x - 4 }
	f.Calm = .38
	var p gfx.FramePacket
	for range 3 {
		f.Seconds += .1
		p.Reset()
		if err := o.Append(&p, f); err != nil {
			t.Fatal(err)
		}
		if o.gpuSwell {
			t.Fatal("null device ran GPU swells")
		}
	}
	expected := bytes.Clone(o.data)
	y, ok := o.HeightAt(3.75, 4.5)
	if !ok {
		t.Fatal("missing reference height")
	}
	o.scratch = make([]byte, len(o.data))
	o.swellInputs(f)
	o.surface, o.data = o.pending, o.scratch
	clear(f.Wakes)
	clear(o.columns)
	if got, hit := o.HeightAt(3.75, 4.5); !hit || got != y {
		t.Fatalf("retained height %g, want %g", got, y)
	}
	o.restoreSwell()
	if !bytes.Equal(o.data, expected) {
		t.Fatal("lazy GI reconstruction changed the published mesh")
	}
}
