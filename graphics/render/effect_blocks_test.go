package render

import (
	"bytes"
	"encoding/binary"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"math"
	"os"
	"testing"
)

func TestVulkanEmitterBlocks(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s, d := newParityStage(t, 64, 64, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff})
	p := s.p
	p.GPUEmitters = []gfx.GPUEmitter{{Count: 4096, Seed: 17, Lifetime: 90, Burst: true, Origin: mgl32.Vec3{0, 0, -3}, Velocity: mgl32.Vec3{.1}, Spread: mgl32.Vec3{.8, .5, .3}, Start: mgl32.Vec2{.02, .02}, End: mgl32.Vec2{.02, .02}, Color: mgl32.Vec4{1, .5, .1, 1}}}
	e := &p.GPUEmitters[0]
	run := func(tick uint64, want uint32) []byte {
		t.Helper()
		p.Tick = tick
		p.Frame++
		s.draw()
		st, err := s.r.ReadEffectStats(0)
		if err != nil || len(st) != 1 || st[0].Visible != want || st[0].Admitted != want {
			t.Fatalf("tick %d stats %v want %d err %v", tick, st, want, err)
		}
		b := &s.r.views[0].effects
		t.Logf("tick %d blocks %d visible %d", tick, b.count, st[0].Visible)
		raw := make([]byte, int(want)*instanceStride)
		if err := d.ReadBuffer(b.output, 0, raw); err != nil {
			t.Fatal(err)
		}
		return raw
	}
	a := run(15, 4096)
	for j := 1; j < 16; j++ {
		if bytes.Equal(a[:effectBlock], a[j*effectBlock:(j+1)*effectBlock]) {
			t.Fatal("repeated slots", j)
		}
	}
	if bytes.Equal(a, run(25, 4096)) || !bytes.Equal(a, run(15, 4096)) {
		t.Fatal("replay changed")
	}
	e.Count, e.Significance = 1027, .5
	run(15, 514)
	e.Count, e.Significance = 513, 1
	e.Ribbon = true
	e.Spread = mgl32.Vec3{}
	data := run(15, 513)
	for i := range 513 {
		u := math.Float32frombits(binary.LittleEndian.Uint32(data[i*instanceStride+19*4:]))
		if abs32(u-float32(i+1)/513) > .00001 {
			t.Fatal("ribbon seam", i, u)
		}
	}
}

func TestVulkanEmitterMerge(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s, d := newParityStage(t, 64, 64, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff})
	p := s.p
	p.Tick = 10
	a := gfx.GPUEmitter{ExactSort: true, Count: 300, Seed: 13, Lifetime: 90, Burst: true, Origin: mgl32.Vec3{0, 0, -3}, Spread: mgl32.Vec3{.36, .25, .87}, Start: mgl32.Vec2{.13, .13}, End: mgl32.Vec2{.13, .13}, Color: mgl32.Vec4{1, 0, 0, .08}}
	b := a
	b.Count = 211
	b.Seed = 57
	b.Color = mgl32.Vec4{0, 0, 1, .11}
	p.GPUEmitters = []gfx.GPUEmitter{a, b}
	run := func() ([]byte, []byte) {
		t.Helper()
		p.Frame++
		img := s.draw()
		if center := img.NRGBAAt(32, 32); center.R < 25 || center.B < 25 {
			t.Fatal("missing emitter", center)
		}
		fx := &s.r.views[0].effects
		var command [16]byte
		if err := d.ReadBuffer(fx.args, uint64(fx.count*(plumeSlabs+2))*32, command[:]); err != nil {
			t.Fatal(err)
		}
		if n := binary.LittleEndian.Uint32(command[4:]); n != 511 {
			t.Fatalf("merged %d", n)
		}
		data := make([]byte, 511*instanceStride)
		if err := d.ReadBuffer(fx.output, uint64(fx.count)*effectBlock, data); err != nil {
			t.Fatal(err)
		}
		prior := float32(-5)
		for i := range 511 {
			z := math.Float32frombits(binary.LittleEndian.Uint32(data[i*instanceStride+8:]))
			if !(prior <= z && z < -2) {
				t.Fatal("depth order", i, z, prior)
			}
			prior = z
		}
		t.Log("merged", img.NRGBAAt(32, 32))
		return data, img.Pix
	}
	raw, pix := run()
	p.GPUEmitters[0], p.GPUEmitters[1] = p.GPUEmitters[1], p.GPUEmitters[0]
	raw2, pix2 := run()
	if !bytes.Equal(raw, raw2) || !bytes.Equal(pix, pix2) {
		t.Fatal("order dependent")
	}
}

func TestVulkanRibbonTolerance(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s, d := newParityStage(t, 192, 192, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff})
	s.p.GPUEmitters = []gfx.GPUEmitter{{Count: 256, Lifetime: 60, Burst: true, Ribbon: true, RibbonPixels: .25, Origin: mgl32.Vec3{-1, 0, -3}, Velocity: mgl32.Vec3{2, 0, 0}, Color: mgl32.Vec4{1, 1, 1, 1}, Start: mgl32.Vec2{.04, .04}, End: mgl32.Vec2{.04, .04}}}
	e := &s.p.GPUEmitters[0]
	run := func() uint32 {
		t.Helper()
		s.p.Frame++
		s.draw()
		st, err := s.r.ReadEffectStats(0)
		if err != nil || len(st) != 1 || st[0].Admitted == 0 || st[0].Visible != st[0].Admitted {
			t.Fatal(st, err)
		}
		n := st[0].Visible
		data := make([]byte, int(n)*instanceStride)
		if err := d.ReadBuffer(s.r.views[0].effects.output, 0, data); err != nil {
			t.Fatal(err)
		}
		var end uint32
		for j := range n {
			spin := math.Float32frombits(binary.LittleEndian.Uint32(data[int(j)*instanceStride+88:]))
			code := uint32(-spin - 64)
			if code/4095 != end || code%4095 <= end {
				t.Fatal("UV gap", j, end, code)
			}
			end = code % 4095
		}
		if end != 4094 {
			t.Fatal("UV range", end)
		}
		t.Logf("distance %g gravity %g segments %d", -e.Origin[2], e.Acceleration[1], n)
		return n
	}
	if n := run(); n != 1 {
		t.Fatal("straight ribbon", n)
	}
	e.Velocity[1] = 4
	e.Acceleration[1] = -8
	near := run()
	e.Origin[2] = -36
	if far := run(); far >= near || near >= e.Count {
		t.Fatal("curve density", near, far)
	}
}
