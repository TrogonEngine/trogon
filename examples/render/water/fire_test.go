//go:build !(js && wasm)

package main

import (
	"os"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

// Let the null device validate the desktop smoke commands without a GPU.
type smokeDevice struct{ *null.Device }

func (d smokeDevice) Caps() gfx.Caps {
	caps := d.Device.Caps()
	caps.Backend = gfx.BackendVulkan
	return caps
}

func TestBrazierTicks(t *testing.T) {
	d := null.New(null.Config{})
	defer d.Close()
	r, err := render.New(smokeDevice{d}, render.Config{NoBackgroundPrewarm: true, DisableRayTracing: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	smoke, err := r.NewSmoke(render.SmokeConfig{Grid: 24})
	if err != nil {
		t.Fatal(err)
	}
	s := set{fire: brazierFire{smoke: smoke}}
	sc := scene{frame: func(s *set, p *gfx.FramePacket, tick int, on bool) error { return s.fire.append(p, tick) }}
	p := new(gfx.FramePacket)
	var first gfx.Light
	var initial []gfx.Billboard
	for i, tick := range []int{0, 0, 1, 7, 0} {
		if err := s.packet(p, &sc, 160, 90, tick, true); err != nil {
			t.Fatal(err)
		}
		if p.Frame != uint64(i+1) || s.fire.steps != ignitionTicks+tick || len(p.Volumes) != 1 || p.Volumes[0].Volume != smoke.VolumeID() || len(p.Lights) != 1 || len(p.Billboards) == 0 {
			t.Fatal("incorrect frame or fire step", i, tick, p.Frame, s.fire.steps)
		}
		if i == 0 {
			first = p.Lights[0]
			initial = slices.Clone(p.Billboards)
		}
		if (p.Lights[0] == first) != (tick == 0) || slices.Equal(initial, p.Billboards) != (tick == 0) {
			t.Fatal("light or sparks out of sync", i, tick)
		}
	}
}

// Hold the camera, liquid particles and plinth fixed. Remove the coal
// light and embers so they cannot make a frozen volume pass this test.
func TestVulkanBrazierMotion(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	const w, h = 384, 216
	sc := scene{setup: (*set).afterglow, frame: afterglow, ticks: 8}
	s, done, err := open(&sc)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := done(); err != nil {
			t.Error(err)
		}
	}()
	p := new(gfx.FramePacket)
	if err := s.settle(p, &sc, w, h, true); err != nil {
		t.Fatal(err)
	}
	v := p.Volumes[0]
	capture := func(tick int) []byte {
		p.Volumes = p.Volumes[:0]
		if err := s.fire.append(p, tick); err != nil {
			t.Fatal(err)
		}
		p.Lights = nil
		p.Billboards = nil
		if len(p.Volumes) != 1 || p.Volumes[0] != v {
			t.Fatal("volume placement changed")
		}
		for range 12 {
			p.Frame++
			if err := s.r.Render(p); err != nil {
				t.Fatal(err)
			}
		}
		pix := make([]byte, w*h*4)
		if err := s.r.ReadView(0, pix); err != nil {
			t.Fatal(err)
		}
		return pix
	}
	first := capture(sc.ticks)
	still := capture(sc.ticks)
	later := capture(sc.ticks + 30)
	for _, region := range []struct {
		name      string
		low, high int
	}{{"fire", 8, 93}, {"reflection", 118, 183}} {
		var control, changed int
		for y := region.low; y < region.high; y++ {
			for x := w/2 - 36; x < w/2+36; x++ {
				at := 4 * (y*w + x)
				hot := func(pix []byte) bool { return int(pix[at])-int(pix[at+2]) > 70 }
				if hot(first) != hot(still) {
					control++
				}
				if hot(still) != hot(later) {
					changed++
				}
			}
		}
		t.Log(region.name, "silhouette pixels changed, stationary", control, "moving", changed)
		if changed < 80 || changed <= control*3 {
			t.Fatal(region.name, "does not follow the simulation")
		}
	}
}
