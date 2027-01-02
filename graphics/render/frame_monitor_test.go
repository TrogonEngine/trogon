package render

import (
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestMonitorQuality(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{AntiAliasing: AAOff, Cascades: 3})
	defer closeAll(t, r, d)
	ms := time.Millisecond
	if err := r.SetFrameMonitor(MonitorConfig{History: 4, FrameBudget: 16 * ms, Views: []ViewBudget{{}, {Target: 2 * ms}}}); err != nil {
		t.Fatal(err)
	}
	p := packet(nil, 0)
	f := &monitoredFrame{scale: 1, size: [2]uint32{p.Views[0].Width, p.Views[0].Height}}
	f.samples = []PassSample{{Name: "opaque", View: 0, GPU: 9 * ms}, {Name: "clouds", View: 1, GPU: 21 * ms}}
	f.result.GPU = 30 * ms
	for range 40 {
		r.monitor.update(r, p, f)
	}
	if r.sceneScale() != 1 || r.ViewScale(1, 100, 100) != .5 || r.reduced(budgetCloud) {
		t.Fatal("secondary view affected main")
	}
	for i, name := range []string{"clouds", "shadows", "liquid"} {
		f.samples[0] = PassSample{Name: name, GPU: 21 * ms}
		f.result.GPU = 42 * ms
		for range 10 {
			r.monitor.update(r, p, f)
		}
		if !r.reduced(i) || r.sceneScale() != 1 {
			t.Fatal("pass budget", name, r.monitor.quality)
		}
		if i == budgetShadow && r.cascades() != 1 {
			t.Fatal("shadow quality unchanged")
		}
	}
	for range 16 {
		r.monitor.update(r, p, f)
	}
	if r.sceneScale() >= 1 {
		t.Fatal("global fallback missing")
	}
	for range 100 {
		r.monitor.quality.adjust(r, 5*ms, [3]time.Duration{})
	}
	if c, s, l := r.PassReductions(); c || s || l {
		t.Fatal("did not restore", c, s, l)
	}
	if err := r.SetFrameMonitor(MonitorConfig{}); err != nil || r.sceneScale() != 1 {
		t.Fatal(err, r.sceneScale())
	}
}

func TestMonitorIndependentTargets(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	defer closeAll(t, r, d)
	p := packet(nil, 0)
	p.Views = append(p.Views, p.Views[0])
	if err := r.SetFrameMonitor(MonitorConfig{History: 4, Views: []ViewBudget{{}, {VisiblePixels: 32 * 16}}}); err != nil {
		t.Fatal(err)
	}
	draw := func() {
		p.Frame++
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
	}
	draw()
	depth := r.views[1].depth
	if depth == 0 || r.views[1].w != 32 {
		t.Fatal("secondary target", r.views[1].w)
	}
	if err := r.SetResolutionScale(.75); err != nil {
		t.Fatal(err)
	}
	draw()
	if r.views[1].depth != depth || r.views[0].w != 48 {
		t.Fatal("main scale reset secondary allocation")
	}
	if err := r.SetFrameMonitor(MonitorConfig{}); err != nil {
		t.Fatal(err)
	}
	draw()
	if r.views[1].w != 48 {
		t.Fatal("secondary did not return to global scale")
	}
}

func TestMonitorAttribution(t *testing.T) {
	for _, tc := range []struct {
		s    PassSample
		want string
	}{
		{PassSample{Name: "stream", UploadBytes: 65536, Encode: time.Millisecond}, "upload (stream)"},
		{PassSample{Name: "opaque", Encode: time.Millisecond, Compilations: 1}, "compilation (opaque)"},
		{PassSample{Name: "particle simulation", GPU: time.Millisecond}, "simulation (particle simulation)"},
		{PassSample{Name: "opaque", GPU: time.Millisecond}, "rendering (opaque)"},
	} {
		if got := dominantWork([]PassSample{{Name: "other", GPU: time.Microsecond}, tc.s}); got != tc.want {
			t.Fatal(got)
		}
	}
}
func TestVulkanFrameMonitor(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s := newStage(t, 640, 384, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Transform: mgl32.Translate3D(0, 0, -4), Color: mgl32.Vec4{1, 1, 1, 1}}}
	p.Views = append(p.Views, p.Views[0])
	s.draw()
	if err := r.SetFrameMonitor(MonitorConfig{History: 6, Views: []ViewBudget{{}, {VisiblePixels: 320 * 192}}}); err != nil {
		t.Fatal(err)
	}
	for i := range 24 {
		p.Frame++
		if i == 9 {
			if _, err := r.ProfileFrame(p); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
	}
	data := r.FrameTimings()
	if len(data) != 6 || r.views[0].w != 640 || r.views[1].w != 320 || r.views[1].nativeW != 640 {
		t.Fatal("view dimensions or timing ring", r.views[0].w, r.views[1].w, len(data))
	}
	var measured [2]time.Duration
	for i, f := range data {
		if f.TimingError != nil || f.GPU <= 0 || i > 0 && f.Frame <= data[i-1].Frame || f.Frame >= p.Frame {
			t.Fatal(i, f.Frame, f.GPU, f.TimingError)
		}
		var cost [2]time.Duration
		var intervals [2]int
		for _, row := range f.Samples {
			if row.View >= 0 {
				cost[row.View] += row.GPU
				intervals[row.View] += row.GPUIntervals
				measured[row.View] += row.GPU
			}
		}
		if intervals[0] == 0 || intervals[1] == 0 {
			t.Fatal("missing view", cost)
		}
		if i == len(data)-1 {
			t.Log("costs", cost, "dominant", f.Dominant, "lag", p.Frame-f.Frame)
		}
	}
	if measured[0] <= 0 || measured[1] <= 0 {
		t.Fatal("timing unavailable", measured)
	}
	data[0].Samples[0].Name = "edited"
	if r.FrameTimings()[0].Samples[0].Name == "edited" {
		t.Fatal("borrowed timing data")
	}
	if err := r.SetFrameMonitor(MonitorConfig{}); err != nil {
		t.Fatal(err)
	}
	s.draw()
	if r.views[1].w != 640 {
		t.Fatal("scale left active", r.views[1].w)
	}
}

func TestVulkanMonitorUpload(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s := newStage(t, 128, 96, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Transform: mgl32.Translate3D(0, 0, -4), Color: mgl32.Vec4{1, 1, 1, 1}}}
	s.finish()
	payload := make([]byte, 65536)
	buffer, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "monitor.test", Size: uint64(len(payload)), Usage: gfx.BufferCopyDst | gfx.BufferVertex, Tag: gfx.MemInstance})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Defer(buffer.Resource())
	if err = r.SetFrameMonitor(MonitorConfig{History: 220}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 206; i++ {
		p.Frame = uint64(i)
		if i%100 == 0 {
			// Drain the preceding submissions before injecting a slow stream
			// so the test cannot drop this frame at the three-query limit.
			if err = r.dev.Wait(r.last); err != nil {
				t.Fatal(err)
			}
			end := r.BeginStreamingProfile("mesh upload")
			if end == nil {
				t.Fatal("missing streaming profiler")
			}
			if err = r.dev.WriteBuffer(buffer, 0, payload); err != nil {
				t.Fatal(err)
			}
			time.Sleep(12 * time.Millisecond)
			end(Residency{Resident: 1})
		}
		if err = r.Render(p); err != nil {
			t.Fatal(err)
		}
	}
	found := 0
	for _, f := range r.FrameTimings() {
		if f.Frame%100 != 0 {
			continue
		}
		if f.Dominant != "upload (mesh upload)" || f.Samples[0].UploadBytes != uint64(len(payload)) || f.Samples[0].Residency.Resident != 1 {
			t.Fatal("misattributed upload", f.Frame, f.Dominant, f.Samples[0])
		}
		t.Log(f.Frame, f.Dominant, f.Samples[0].UploadBytes)
		found++
	}
	if found != 2 {
		t.Fatal("missed uploads", found)
	}
}

func BenchmarkFrameMonitor(b *testing.B) {
	s := newStageOnDevice(b, null.New(null.Config{}), 128, 96, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Transform: mgl32.Translate3D(0, 0, -4), Color: mgl32.Vec4{1, 1, 1, 1}}}
	s.finish()
	for _, tc := range []struct {
		name    string
		history int
	}{{"off", 0}, {"every_frame", 120}} {
		b.Run(tc.name, func(b *testing.B) {
			if err := s.r.SetFrameMonitor(MonitorConfig{History: tc.history}); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				s.p.Frame++
				if err := s.r.Render(s.p); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
