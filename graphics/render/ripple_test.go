package render

import (
	"errors"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestRippleValidation(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	o, err := r.NewOcean(OceanConfig{Grid: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	if err := o.EnableRipples(RippleConfig{}); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal(err)
	}
	if err := o.EnableRipples(RippleConfig{Width: 1, Grid: 256, Speed: 3}); err == nil || errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal("unstable integration", err)
	}
	p := new(gfx.FramePacket)
	if err := o.Append(p, OceanFrame{Impacts: []WaterImpact{{Radius: 1, Height: .1}}}); err == nil || len(p.Instances) != 0 {
		t.Fatal("impact without field", err)
	}
	if err := o.Append(p, OceanFrame{}); err != nil || len(p.Instances) != 1 {
		t.Fatal("ordinary water lost", err)
	}
}

func TestVulkanRippleImpact(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	s := newStage(t, 128, 96, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, DisableRayTracing: true})
	r, p := s.r, s.p
	dev := r.dev
	r.dev = inspectStreamBuffer{dev}
	o, err := r.NewOcean(OceanConfig{Grid: 128, Radius: 96, Amplitude: .001})
	r.dev = dev
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	const base = 1 << 34
	if err := o.EnableRipples(RippleConfig{Center: [2]float64{base, -4}, Width: 16, Grid: 128}); err != nil {
		t.Fatal(err)
	}
	f := OceanFrame{Center: mgl32.Vec3{0, 0, -4}, Origin: [2]float64{base, 0}, Impacts: []WaterImpact{{Radius: 1, Height: .12, Position: mgl32.Vec2{0, -4}}}}
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 2, 0}, f.Center, mgl32.Vec3{0, 1, 0})
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.4, -1, .2}, Color: mgl32.Vec3{1, 1, 1}}
	width := len(o.axis)
	first := width*(width/2) + width/2
	got := make([]byte, 6*meshVertexStride)
	m, _ := r.meshes.Get(meshHandle(o.mesh))
	sample := func(tick int) (height, slope [6]float32) {
		t.Helper()
		f.Seconds = float64(tick) / 60
		p.Instances = p.Instances[:0]
		if err := o.Append(p, f); err != nil {
			t.Fatal(err)
		}
		s.draw()
		if err := dev.(gfx.BufferReader).ReadBuffer(m.vbuf, uint64(first*meshVertexStride), got); err != nil {
			t.Fatal(err)
		}
		for i := range height {
			k := i * meshVertexStride
			cpu := o.data[first*meshVertexStride+k:]
			height[i] = readStreamFloat(got[k+4:]) - readStreamFloat(cpu[4:])
			slope[i] = readStreamFloat(got[k+12:]) - readStreamFloat(cpu[12:])
			if !finite(height[i], slope[i]) || mgl32.Abs(height[i]) > .201 {
				t.Fatal("unstable", tick, i, height, slope)
			}
		}
		return
	}
	y, n := sample(0)
	t.Log("impact", y, n)
	if math.Abs(float64(y[0]-.12)) > .004 || y[1] <= 0 || y[2] != 0 || mgl32.Abs(n[1]) < .02 {
		t.Fatal("missing geometric impact", y, n)
	}
	f.Impacts = nil
	f.Center[0], f.Origin[0] = -8, base+8
	rebased, _ := sample(0)
	if rebased != y {
		t.Fatal("moved during rebase", y, rebased)
	}
	for tick := 6; tick <= 30; tick += 6 {
		y, n = sample(tick)
	}
	t.Log("after half a second", y, n)
	if mgl32.Abs(y[2]) < .005 || mgl32.Abs(y[0]) > .06 || mgl32.Abs(y[5]) > .001 {
		t.Fatal("wave did not propagate", y, n)
	}
	y, n = sample(80)
	if y != ([6]float32{}) || n != ([6]float32{}) {
		t.Fatal("stale field after seek", y, n)
	}
}

// Water ripples by its own depth, wherever its surface and bed lie.
func TestVulkanRippleLake(t *testing.T) {
	for _, sea := range []*SeaConfig{nil, {Wind: 1, Foam: -1}} {
		s, o, read := seaStage(t, 64, 64, OceanConfig{Grid: 128, Radius: 96, Amplitude: .001, Sea: sea})
		if err := o.EnableRipples(RippleConfig{Width: 16, Grid: 128}); err != nil {
			t.Fatal(err)
		}
		m, _ := s.r.meshes.Get(meshHandle(o.mesh))
		got := make([]byte, len(o.data))
		middle := len(o.axis)*len(o.axis)/2*meshVertexStride + 4
		height := func(f OceanFrame) float32 {
			s.p.Instances = s.p.Instances[:0]
			if err := o.Append(s.p, f); err != nil {
				t.Fatal(err)
			}
			if err := read.ReadBuffer(m.vbuf, 0, got); err != nil {
				t.Fatal(err)
			}
			return readStreamFloat(got[middle:])
		}
		for i, c := range []struct{ level, bed, want float32 }{{0, -2, .12}, {3, 1, .12}, {3, -5, .12}, {3, 3.5, 0}} {
			f := OceanFrame{Bed: func(x, z float32) float32 { return c.bed }, Seconds: 10 * float64(i)}
			if c.level != 0 {
				f.Channel = []WaterNode{{mgl32.Vec2{-20, 0}, 20, c.level}, {mgl32.Vec2{20, 0}, 20, c.level}, {mgl32.Vec2{80, 0}, 5, 0}}
			}
			rest := height(f)
			f.Impacts = []WaterImpact{{Radius: 1, Height: .12}}
			if up := height(f) - rest; mgl32.Abs(up-c.want) > .004 {
				t.Errorf("sea %v, level %v over a bed at %v: the impact raises the water by %v", sea != nil, c.level, c.bed, up)
			}
		}
	}
}
