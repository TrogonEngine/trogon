// Command framebudget measures completed offscreen frames on physical Vulkan
// adapters. Each frame includes queue completion but excludes presentation.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"slices"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

type result struct {
	Scene                             string
	Frames                            int
	MedianMS, P95MS, P99MS, MaximumMS float64
	OverBudget                        int
	PeakTrackedBytes                  uint64
	NativeRays                        bool
}

type report struct {
	Adapter, Driver, Tier, Preset          string
	Width, Height, SceneWidth, SceneHeight uint32
	BudgetMS                               float64
	StartupMS                              float64
	ShaderHits, ShaderMisses               uint64
	Measurements                           []result
}

func ms(t time.Duration) float64 { return float64(t) / float64(time.Millisecond) }

func distribution(times []time.Duration, budget time.Duration) result {
	n := len(times)
	slices.Sort(times)
	percentile := func(q int) float64 { return ms(times[(q*n+99)/100-1]) }
	median := ms(times[n/2])
	if n%2 == 0 {
		median = (median + ms(times[n/2-1])) / 2
	}
	late := 0
	for _, t := range times {
		if t > budget {
			late++
		}
	}
	return result{Frames: n, MedianMS: median, P95MS: percentile(95), P99MS: percentile(99), MaximumMS: ms(times[n-1]), OverBudget: late}
}

func main() {
	preset := flag.String("preset", "", "Low, Default or High (empty selects the device tier)")
	count := flag.Int("frames", 120, "measured frames per workload, minimum 100")
	flag.Parse()
	if err := run(*preset, *count); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(preset string, count int) (err error) {
	if count < 100 || count > 10000 {
		return fmt.Errorf("choose 100 to 10000 frames per workload")
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dev.Close()) }()
	caps := dev.Caps()
	out := report{Adapter: caps.Adapter, Driver: caps.Driver, Tier: caps.DeviceType.String(), Width: 960, Height: 540}
	var budget time.Duration
	switch caps.DeviceType {
	case gfx.DeviceIntegratedGPU:
		budget = time.Second / 30
		if preset == "" {
			preset = "Low"
		}
	case gfx.DeviceDiscreteGPU:
		budget = time.Second / 60
		if preset == "" {
			preset = "Default"
		}
	default:
		return fmt.Errorf("a physical integrated or discrete GPU is required")
	}
	out.Preset, out.BudgetMS = preset, ms(budget)
	start := time.Now()
	r, err := render.New(dev, render.Config{Preset: preset, AntiAliasing: render.AATemporal, ShadowSize: 512, ProbeSize: 32,
		GPUInstances: true, GPUShadowCulling: true, GPUClusters: true, NoBackgroundPrewarm: true, HardwareRayQueries: preset == "High" && caps.DeviceType == gfx.DeviceDiscreteGPU})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	if err = r.PrewarmBuiltins(); err != nil {
		return err
	}
	meshes, err := testscene.Upload(r)
	if err != nil {
		return err
	}
	p := &gfx.FramePacket{Views: []gfx.View{testscene.View(out.Width, out.Height)}, Instances: testscene.AppendInstances(nil, meshes), Sun: testscene.Sun()}
	p.Sun.Shadows = true
	draw := func() error {
		deadline := time.Now().Add(30 * time.Second)
		p.Frame++
		for {
			if e := r.PrewarmFrame(p); e != nil {
				return e
			}
			if r.Settled(0).Settled {
				return nil
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("frame %d failed to settle", p.Frame)
			}
			time.Sleep(time.Millisecond)
		}
	}
	if err = draw(); err != nil {
		return err
	}
	out.StartupMS = ms(time.Since(start))
	base := r.Stats()
	out.SceneWidth, out.SceneHeight = base.InternalWidth, base.InternalHeight
	view := &p.Views[0]
	orbit := func(a float64) {
		eye := mgl32.Vec3{float32(15 * math.Sin(a)), 8.5, float32(15 * math.Cos(a))}
		view.View = mgl32.LookAtV(eye, mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0, 1, 0})
	}
	measure := func(name string, update func(int) error) error {
		samples := make([]time.Duration, count)
		peak := uint64(0)
		for i := range samples {
			start := time.Now()
			if e := update(i); e != nil {
				return e
			}
			if e := draw(); e != nil {
				return e
			}
			samples[i] = time.Since(start)
			peak = max(peak, r.Stats().Memory.Total)
		}
		m := distribution(samples, budget)
		m.Scene, m.PeakTrackedBytes, m.NativeRays = name, peak, r.HardwareRayQueriesActive()
		out.Measurements = append(out.Measurements, m)
		return nil
	}
	last := len(p.Instances) - 1
	if err = measure("first use", func(i int) error {
		old := p.Instances[last].Mesh
		id, e := r.CreateMesh(shapes.SphereMesh(12+i%7, 24+i%13))
		if e != nil {
			return e
		}
		p.Instances[last].Mesh = id
		return r.DestroyMesh(old)
	}); err != nil {
		return err
	}
	if err = measure("travel", func(i int) error { orbit(.6 + float64(i)*.012); return nil }); err != nil {
		return err
	}
	view.Lens.Cut = true
	if err = measure("teleport", func(i int) error { orbit(float64(i) * 2.4); return nil }); err != nil {
		return err
	}
	view.Lens.Cut = false
	orbit(.6)
	figure := shapes.CubeMesh()
	figure.Skin = make([]gfx.Influence, len(figure.Vertices)/figure.Format.Floats())
	for i := range figure.Skin {
		if figure.Vertices[i*figure.Format.Floats()+1] > 0 {
			figure.Skin[i].Joints[0] = 1
		}
		figure.Skin[i].Weights[0] = 1
	}
	mesh, err := r.CreateMesh(figure)
	if err != nil {
		return err
	}
	p.Instances = p.Instances[:1]
	for i := range 256 {
		pal, joints := p.AddPalette(2)
		joints[0], joints[1] = mgl32.Ident4(), mgl32.Ident4()
		model := mgl32.Translate3D((float32(i%16)-7.5)*.8, .55, (float32(i/16)-7.5)*.75).Mul4(mgl32.Scale3D(.15, .55, .11))
		p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, Palette: pal, MotionID: uint64(i + 1), Transform: model, Color: mgl32.Vec4{.9, .15, .08, 1}})
	}
	if err = draw(); err != nil {
		return err
	}
	if err = measure("crowd", func(i int) error {
		for j := range p.Palettes {
			p.Joints[2*j+1] = mgl32.Translate3D(float32(.5*math.Sin(float64(i)*.1+float64(j))), 0, 0)
		}
		return nil
	}); err != nil {
		return err
	}
	if r.Stats().JointOverflows != 0 {
		return fmt.Errorf("crowd exceeded palette capacity")
	}
	out.ShaderHits, out.ShaderMisses = dev.ShaderCacheStats()
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(out)
}
