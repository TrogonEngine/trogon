package render

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestSmokeFuelRate(t *testing.T) {
	for _, n := range []float32{-1, 101, float32(math.NaN()), float32(math.Inf(1))} {
		if _, ok := (SmokeSource{Fuel: n}).rates(); ok {
			t.Errorf("accepted %v fuel rate", n)
		}
	}
}

func TestVulkanSmokeFuel(t *testing.T) {
	const n = 25
	s := volumeStage(t, Config{AntiAliasing: AAOff, SmokeGrid: n})
	dev := s.r.dev
	s.r.dev = readableStorage{dev}
	volume, err := s.r.NewSmoke(SmokeConfig{Grid: n, Turbulence: -1, Cooling: 3})
	if err != nil {
		t.Fatal(err)
	}
	s.r.dev = dev
	defer volume.Close()
	for _, local := range []bool{false, true} {
		step := SmokeStep{Width: 3, Seconds: 1. / 30, Reset: true, Sources: []SmokeSource{
			{Position: mgl32.Vec3{.75, .5, 1.125}, Radius: .38, Fuel: 8},
			{Position: mgl32.Vec3{2.25, .5, 1.125}, Radius: .38, Fuel: 8},
		}}
		advance := func(count int) {
			for range count {
				if local {
					err = volume.Step(step)
				} else {
					err = s.r.StepSmoke(step)
				}
				if err != nil {
					t.Fatal(err)
				}
				step.Reset = false
			}
		}
		type sample struct{ heat, soot, fuel, height, depth, peak float64 }
		read := func() [2]sample {
			var stats [2]sample
			buf, stride := s.r.shared.smoke.buffer[0], 32
			if local {
				buf, stride = volume.state[0], 16
				if volume.odd {
					buf = volume.state[2]
				}
			}
			raw := make([]byte, n*n*n*stride)
			if err := dev.(gfx.BufferReader).ReadBuffer(buf, 0, raw); err != nil {
				t.Fatal(err)
			}
			scalar := func(p []byte) float64 {
				if local {
					return float64(halfValue(p))
				}
				return float64(math.Float32frombits(binary.LittleEndian.Uint32(p)))
			}
			for j := range n * n * n {
				v := raw[j*stride:]
				gas := &stats[0]
				if j%n >= n/2 {
					gas = &stats[1]
				}
				soot := scalar(v[3*stride/8:])
				gas.soot += soot
				gas.height += float64(j/n%n) * soot
				gas.depth += float64(j/n/n) * soot
				gas.heat += scalar(v[stride/2:])
				gas.peak = max(gas.peak, scalar(v[stride/2:]))
				if local {
					gas.fuel += scalar(v[10:])
				} else {
					gas.fuel += scalar(v[28:])
				}
			}
			for j := range stats {
				gas := &stats[j]
				gas.height /= max(gas.soot, 1e-6)
				gas.depth /= max(gas.soot, 1e-6)
			}
			return stats
		}
		advance(5)
		cold := read()
		if cold[0].heat != 0 || cold[0].soot != 0 || cold[0].fuel <= 0 {
			t.Fatal("unlit fuel", cold)
		}
		step.Sources[0].Heat, step.Sources[1].Heat = 9, 9
		advance(6)
		step.Sources[0].Heat, step.Sources[1].Heat = 0, 0
		advance(8)
		lit := read()
		step.Sources[0].Fuel = 0
		step.Wind = mgl32.Vec3{0, 0, .9}
		advance(28)
		cut := read()
		t.Logf("volume %v, lit heat %.2f/%.2f, cut %.2f/%.2f, soot height %.2f to %.2f and depth %.2f to %.2f", local, lit[0].heat, lit[1].heat, cut[0].heat, cut[1].heat, lit[0].height, cut[0].height, lit[0].depth, cut[0].depth)
		if !(lit[0].soot > 1 && lit[0].heat > 1 && cut[0].heat < .3*cut[1].heat && cut[1].heat > .25*lit[1].heat && cut[0].soot > 1 && cut[0].height > lit[0].height && cut[0].depth > lit[0].depth+.25) {
			t.Error("fuel cutoff or wind response")
		}
		advance(35)
		last := read()
		t.Logf("peak heat with left burner off %.4f right %.4f", last[0].peak, last[1].peak)
		if !(last[0].peak < .12 && last[1].peak > .45) {
			t.Error("independent extinction")
		}
		step.Reset, step.Sources = true, nil
		advance(1)
		if read() != ([2]sample{}) {
			t.Fatal("reset retained gas")
		}
	}
}
