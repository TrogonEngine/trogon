package render

import (
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestShoalLightOptIn(t *testing.T) {
	for _, on := range []bool{false, true} {
		g := &gfx.SurfaceGraph{OceanCaustics: on}
		code, err := surfaceWGSL(g)
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{"fn shoal_light(", "sun_focus *= shoal_light(", "fn shoal_packet("} {
			if got := strings.Count(code, part); got != 0 && !on || on && got != 1 {
				t.Errorf("OceanCaustics = %t, fragment %q appears %d times", on, part, got)
			}
		}
		if on {
			focus := strings.Index(code, "sun_focus *= shoal_light(")
			if focus < 0 || focus >= strings.Index(code, "sun_vis*sun_focus") {
				t.Error("focus must modulate the shadowed sun")
			}
		}
	}
}

func TestShoreSwells(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	o, err := r.NewOcean(OceanConfig{ShoreBreak: true, Grid: 32, Radius: 95, Amplitude: .151, WindAngle: 1.28})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	mat, _ := r.material(o.mat)
	if mat.lit.Shader != oceanShader || mat.refractive {
		t.Fatal("ocean should share the single background pass")
	}
	dry, _ := o.shoreProfile(-.18)
	edge, steep := o.shoreProfile(0)
	deep, harmonic := o.shoreProfile(2)
	if dry != 0 || edge < .4 || edge > .45 || steep <= 0 || deep != 1 || harmonic != 0 {
		t.Fatal("unexpected run-up or crest profile", dry, edge, steep, deep, harmonic)
	}
	// Observe several sets at the same fixed point. Compare floating
	// queries to actual displaced vertices throughout the wave cycle.
	var low, high, last, peakMin, peakMax float32 = 0, 0, 0, 10, -10
	rising, crests := false, 0
	for i := range 301 {
		f := OceanFrame{Seconds: float64(i) * .1, Bed: func(float32, float32) float32 { return -.34 }}
		if err = o.Append(&gfx.FramePacket{}, f); err != nil {
			t.Fatal(err)
		}
		k := len(o.axis) * len(o.axis) / 2
		p := readStreamVec(o.data[k*meshVertexStride:])
		y, ok := o.HeightAt(p[0], p[2])
		if !ok || mgl32.Abs(y-p[1]) > 1e-4 || !(y > -.34 && y < .45) {
			t.Fatal("height mismatch", i, p, y)
		}
		low, high = min(low, y), max(high, y)
		if y < last && rising && last > 0 {
			crests++
			peakMin, peakMax = min(peakMin, last), max(peakMax, last)
		}
		rising, last = y > last, y
	}
	t.Logf("30 s, %d peaks, range %.3f..%.3f m, crest heights %.3f..%.3f m", crests, low, high, peakMin, peakMax)
	if high-low < .12 || crests < 5 || peakMax-peakMin < .05 {
		t.Fatal("missing variation in shallow sets")
	}
}

// Compare an unbroken, uniform bottom with the same field interrupted by
// a dry, finite obstacle. The far side still receives a diffracted wave.
func TestSwellBarrier(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	o, err := r.NewOcean(OceanConfig{ShoreBreak: true, Grid: 32, Radius: 70, Amplitude: .151, WindAngle: 1.4307963})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	const n = 41
	cells := make([]WaterCell, n*n)
	for i := range cells {
		cells[i] = WaterCell{Depth: .56, Bed: -.56}
	}
	bake := func() *WaveRefraction {
		basin, err := NewCatchment(mgl32.Vec2{-10, -10}, .5, n, cells)
		if err != nil {
			t.Fatal(err)
		}
		field, err := o.Refract(basin)
		if err != nil {
			t.Fatal(err)
		}
		return field
	}
	free := bake()
	k := len(cells) / 2
	for i := k - 3; i <= k+3; i++ {
		cells[i] = WaterCell{Bed: .25, Blocked: [2]bool{true, true}}
		cells[i-1].Blocked[0] = true
		cells[i-n].Blocked[1] = true
	}
	field := bake()
	if field.gain == nil || field.gain[k][0] != 0 || field.gain[k-n][0] <= 1.2 || field.gain[k+n][0] >= .75 || field.gain[k+n][0] <= 0 {
		t.Fatal("missing blocked cell, reflection or lee")
	}
	if field.delay[k+n][0] <= free.delay[k+n][0]+.1 {
		t.Fatal("direct transmission through a sealed face")
	}
	t.Logf("relative amplitude at incident face %.2f, inside %.2f, in lee %.2f", field.gain[k-n][0], field.gain[k][0], field.gain[k+n][0])
	for i := range 4 {
		if err := o.Append(&gfx.FramePacket{}, OceanFrame{Seconds: float64(i) * .17, Refraction: field, Bed: func(float32, float32) float32 { return -.56 }}); err != nil {
			t.Fatal(err)
		}
		if y, ok := o.HeightAt(0, 0); !ok || mgl32.Abs(y) > 1e-6 {
			t.Fatal("displaced solid", y, ok)
		}
	}
}
