//go:build !nullbackend

package render

import (
	"errors"
	"fmt"
	"math"

	"github.com/trogonengine/gpu/fsr3"
	"github.com/trogonengine/gpu/temporalsr"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

type reconstructionBridge interface {
	Reconstruct(*fsr3.Frame, [3]uint64, [16]float32, [16]float32) error
}

type midpointBridge interface {
	record(*fidelityView, *gfx.CommandList)
	release(*fidelityView) error
	Close() error
}

type fidelityProvider struct {
	midpoint       midpointBridge
	reconstruction reconstructionBridge
	r              *Renderer
	lib            interface {
		Call(*fsr3.Frame) error
		Close() error
	}
	backend     gfx.Backend
	linear      bool
	interpolate bool
	views       map[int]*fidelityView
}

type fidelityView struct {
	genState          uint64
	prev              [16]float32
	hdr               bool
	guides            gfx.BindGroupID
	surface           gfx.TextureID
	front, frontDepth gfx.TextureID
	view, projection  [16]float32
	f                 fsr3.Frame
	images            []gfx.TextureID
	depth, motion     gfx.TextureID
	output            [2]gfx.BindGroupID
	pending           [3]gfx.SubmissionIndex
	failed            bool
}

// PrepareXeSS registers Vulkan extension and feature requirements before
// creating the window or device. Call release after creation, even on error.
func PrepareXeSS(path string) (release func(), err error) { return temporalsr.PrepareXeSS(path) }

// SetDLSS installs the NVIDIA Vulkan Super Resolution bridge.
func (r *Renderer) SetDLSS(path string) error {
	return r.setNativeScaler(path, "dlss", "NVIDIA DLSS", gfx.BackendVulkan, 0x10de)
}

// SetDLSSRayReconstruction installs the DLSS denoiser and upscaler
// with diffuse, specular, normal and roughness guides from the scene.
func (r *Renderer) SetDLSSRayReconstruction(path string) error {
	return r.setNativeScaler(path, "dlssd", "NVIDIA DLSS Ray Reconstruction", gfx.BackendVulkan, 0x10de)
}

// SetXeSS installs Intel XeSS-SR on a device created with PrepareXeSS.
// Intel also supports compatible GPUs from other vendors.
func (r *Renderer) SetXeSS(path string) error {
	return r.setNativeScaler(path, "xess", "Intel XeSS", gfx.BackendVulkan, 0)
}

// SetMetalFX installs Apple's MetalFX temporal scaler.
func (r *Renderer) SetMetalFX(path string) error {
	return r.setNativeScaler(path, "metalfx", "Apple MetalFX", gfx.BackendMetal, 0)
}

func (r *Renderer) setNativeScaler(path, symbol, name string, backend gfx.Backend, vendor uint32) error {
	if err := r.optionAllowed(name); err != nil {
		return err
	}
	caps := r.Caps()
	if r.aa != AATemporal || r.fsr() || caps.Backend != backend || (vendor != 0 && vendor != caps.VendorID) ||
		(caps.DeviceType != gfx.DeviceIntegratedGPU && caps.DeviceType != gfx.DeviceDiscreteGPU) {
		return fmt.Errorf("render: %s requires compatible %s hardware and temporal AA: %w", name, backend, gfx.ErrUnsupported)
	}
	var instance uintptr
	if backend == gfx.BackendVulkan {
		source, ok := r.dev.(interface{ VulkanScalerDevice() (uintptr, string) })
		if !ok {
			return gfx.ErrUnsupported
		}
		var prepared string
		instance, prepared = source.VulkanScalerDevice()
		if symbol == "dlssg" && (prepared == "" || path != prepared) {
			return fmt.Errorf("render: create the Vulkan device with PrepareDLSSG first: %w", gfx.ErrUnsupported)
		}
		if symbol == "xess" && (prepared == "" || path != prepared) {
			return fmt.Errorf("render: create the Vulkan device with PrepareXeSS first: %w", gfx.ErrUnsupported)
		}
	}
	scaler := symbol
	if scaler == "dlssg" {
		scaler = "dlss"
	}
	lib, err := temporalsr.Open(path, scaler, instance)
	if errors.Is(err, errors.ErrUnsupported) {
		return gfx.ErrUnsupported
	}
	if err != nil {
		return err
	}
	p := &fidelityProvider{r: r, lib: lib, linear: true, backend: backend, views: make(map[int]*fidelityView)}
	if symbol == "dlssd" {
		rr, ok := any(lib).(reconstructionBridge)
		if !ok {
			_ = lib.Close()
			return gfx.ErrUnsupported
		}
		p.reconstruction = rr
	}
	if symbol == "dlssg" {
		p.midpoint, err = openDLSSG(path, instance)
		if err != nil {
			_ = lib.Close()
			return err
		}
		p.interpolate = true
	}
	err = p.install(TemporalAdapter{Name: name, Backend: backend, VendorID: vendor})
	if err != nil && p.midpoint != nil {
		_ = p.midpoint.Close()
	}
	return err
}

// SetFSR3 enables AMD FidelityFX Super Resolution 3 with optional optical
// flow interpolation on Vulkan. Pass the absolute path of a trusted native
// library built with tools/fsr3/build.sh. Use SetTemporalAdapter(nil) to
// detach. Requires AATemporal and an infinite reverse-Z perspective.
func (r *Renderer) SetFSR3(path string, generate bool) error {
	if err := r.optionAllowed("FSR 3"); err != nil {
		return err
	}
	if r.aa != AATemporal || r.fsr() || r.Caps().Backend != gfx.BackendVulkan {
		return fmt.Errorf("render: FSR 3 requires Vulkan, AATemporal and no spatial upscaler: %w", gfx.ErrUnsupported)
	}
	required := gfx.FeatureNativeStorage
	if generate {
		required |= gfx.FeatureNativeStorageRead
	}
	if !r.Caps().Features.Has(required) {
		return fmt.Errorf("render: device lacks FSR 3 storage image support (interpolation %t): %w", generate, gfx.ErrUnsupported)
	}
	lib, err := fsr3.Open(path)
	if errors.Is(err, errors.ErrUnsupported) {
		return gfx.ErrUnsupported
	}
	if err != nil {
		return err
	}
	p := &fidelityProvider{r: r, lib: lib, backend: gfx.BackendVulkan, interpolate: generate, views: make(map[int]*fidelityView)}
	return p.install(TemporalAdapter{Name: "AMD FSR 3", Backend: gfx.BackendVulkan, Features: required})
}

func (p *fidelityProvider) motionFormat() gfx.TextureFormat {
	if p.linear {
		return gfx.FormatRG16Float
	}
	return hdrFormat
}

func (p *fidelityProvider) install(a TemporalAdapter) error {
	r, lib, generate := p.r, p.lib, p.interpolate
	keys := []gfx.PipelineKey{temporalKey(), r.scenePostKey(4|32, hdrFormat), fullscreenKey(fidelityShader, 1, gfx.FormatR32Float), fullscreenKey(fidelityShader, 2, p.motionFormat()), fullscreenKey(fidelityShader, 0, hdrFormat)}
	if generate {
		keys = append(keys, fullscreenKey(fidelityShader, 4, gfx.FormatRGBA8Unorm))
	}
	if p.reconstruction != nil {
		for _, flag := range []uint32{8, 16, 32} {
			keys = append(keys, fullscreenKey(fidelityShader, flag, hdrFormat))
		}
	}
	for _, key := range keys {
		if _, err := r.cache.Get(key); err != nil {
			_ = lib.Close()
			return err
		}
	}
	a.Upscale = p.upscale
	if generate {
		a.Generate = p.generate
	}
	if err := r.SetTemporalAdapter(&a); err != nil {
		_ = lib.Close()
		return err
	}
	for i := range r.views {
		r.views[i].taa.release(r)
		r.views[i].edges.release(r)
	}
	r.fidelity = p
	return nil
}

func (p *fidelityProvider) close() error {
	var err error
	for _, v := range p.views {
		err = errors.Join(err, v.release(p))
	}
	if p.midpoint != nil {
		err = errors.Join(err, p.midpoint.Close())
	}
	return errors.Join(err, p.lib.Close())
}

func (v *fidelityView) release(p *fidelityProvider) error {
	var err error
	if v.f.State != 0 {
		v.f.Command = 0
		if p.reconstruction != nil {
			err = p.reconstruction.Reconstruct(&v.f, [3]uint64{}, v.view, v.projection)
		} else {
			err = p.lib.Call(&v.f)
		}
	}
	if p.midpoint != nil {
		err = errors.Join(err, p.midpoint.release(v))
	}
	p.r.Defer(v.guides.Resource())
	p.r.Defer(v.surface.Resource())
	p.r.Defer(v.front.Resource())
	p.r.Defer(v.frontDepth.Resource())
	for _, g := range v.output {
		p.r.Defer(g.Resource())
	}
	for _, id := range v.images {
		p.r.Defer(id.Resource())
	}
	return err
}

// The SDK caches native image handles and extents. A resize within a render target
// bucket also needs a fresh context and a cut.
func (p *fidelityProvider) prepare(ctx *gfx.PassContext, t *viewTargets) (*fidelityView, error) {
	r := p.r
	proj := ctx.View.Proj
	if proj[11] != -1 || proj[10] != 0 || proj[14] <= 0 || proj[5] <= 0 || t.w > t.nativeW || t.h > t.nativeH {
		return nil, fmt.Errorf("render: %s cannot use this projection, output or scale: %w", r.adapter.Name, gfx.ErrUnsupported)
	}
	if err := r.ensureVelocity(t); err != nil {
		return nil, err
	}
	v := p.views[ctx.ViewIndex]
	if v != nil && (v.failed || v.depth != t.depth || v.motion != t.taa.velocity || v.f.Width != t.w || v.f.Height != t.h || v.f.OutWidth != t.nativeW || v.f.OutHeight != t.nativeH) {
		if r.last != 0 {
			if err := r.dev.Wait(r.last); err != nil {
				return nil, err
			}
		}
		for i := range t.taa.frames {
			s := &t.taa.frames[i]
			r.Defer(s.input.Resource())
			s.input = 0
		}
		delete(p.views, ctx.ViewIndex)
		if err := v.release(p); err != nil {
			return nil, err
		}
		v = nil
	}
	if v == nil {
		v = &fidelityView{depth: t.depth, motion: t.taa.velocity}
		v.f = fsr3.Frame{Width: t.w, Height: t.h, OutWidth: t.nativeW, OutHeight: t.nativeH}
		if err := v.allocate(p, t); err != nil {
			_ = v.release(p)
			return nil, err
		}
		p.views[ctx.ViewIndex] = v
		t.taa.next.age = 0
	}
	if p.reconstruction != nil {
		// The acceleration structure can be empty or still building.
		// The raster guides are available even on those frames.
		if !r.wantsFrameRays(ctx.Packet) {
			return nil, fmt.Errorf("render: DLSS Ray Reconstruction requires ray tracing: %w", gfx.ErrUnsupported)
		}
		if !r.surfaceReady() {
			r.incomplete = true
		}
		if err := r.drawSurfaceBuffer(ctx, t, v.surface); err != nil {
			return nil, err
		}
		v.drawFrontGuides(r, ctx, t)
	}
	if p.reconstruction != nil || p.midpoint != nil {
		v.hdr = t.outFormat == hdrFormat || t.outFormat == gfx.FormatRGB10A2Unorm
		v.view = ctx.View.View
		v.projection = proj
		// Convert the infinite reverse-Z projection to match fidelity.wgsl.
		v.projection[10] = -1.000001
		v.projection[14] = -proj[14] * 1.000001
	}
	f := &v.f
	// Record the previous draw's queue fence outside the native callback.
	// Intervening submissions can only delay retirement.
	if f.Index > 0 {
		v.pending[(f.Index-1)%3] = r.last
		done := r.dev.Completed()
		for f.Completed < f.Index {
			fence := v.pending[f.Completed%3]
			if fence > done {
				if f.Index-f.Completed < 3 {
					break
				}
				if err := r.dev.Wait(fence); err != nil {
					return nil, err
				}
				done = fence
			}
			f.Completed++
		}
	}
	inv := ctx.View.View.Inv()
	f.Eye = inv.Col(3).Vec3()
	f.Right = inv.Col(0).Vec3()
	f.Up = inv.Col(1).Vec3()
	f.Forward = inv.Col(2).Vec3().Mul(-1)
	f.NearZ = proj[14]
	f.FarZ = f.NearZ * 1e6
	f.FOV = float32(2 * math.Atan(1/float64(proj[5])))
	f.Elapsed = ctx.Packet.Elapsed * 1000
	if f.Elapsed <= 0 {
		f.Elapsed = 1000.0 / 60
	}
	return v, nil
}

func (v *fidelityView) allocate(p *fidelityProvider, t *viewTargets) error {
	r := p.r
	for i, suffix := range []string{".scene", ".depth", ".velocity", ".upscaled", ".midpoint"} {
		label := r.adapter.Name + suffix
		if i == 4 && !p.interpolate {
			break
		}
		w, h, format := v.f.Width, v.f.Height, hdrFormat
		if i == 1 {
			format = gfx.FormatR32Float
		}
		if i == 2 {
			format = p.motionFormat()
		}
		if i >= 3 {
			w, h = v.f.OutWidth, v.f.OutHeight
		}
		id, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: label, Width: w, Height: h, Format: format, Usage: gfx.TextureCopySrc | gfx.TextureStorage | gfx.TextureRenderTarget | gfx.TextureSampled, Tag: gfx.MemRenderTarget})
		if err != nil {
			return err
		}
		v.images = append(v.images, id)
		if i >= 3 {
			velocity := v.motion
			if velocity == 0 {
				velocity = r.shared.white
			}
			b := temporalPassBindings{TaaScene: id, TaaDepth: v.depth, TaaMotion: velocity, TaaPrevious: r.shared.white}
			v.output[i-3], err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: label, Layout: r.lay.temporalPass, Entries: b.entries()})
			if err != nil {
				return err
			}
		}
	}
	if p.reconstruction != nil {
		var err error
		for _, suffix := range []string{"diffuse", "specular", "normal-roughness", "surface"} {
			desc := gfx.TextureDesc{Label: "dlssd." + suffix, Width: v.f.Width, Height: v.f.Height, Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureSampled | gfx.TextureCopySrc, Tag: gfx.MemRenderTarget}
			if suffix != "surface" {
				desc.Usage |= gfx.TextureStorage
			} else {
				// The depth attachment uses the view's allocation bucket.
				desc.Width, desc.Height = t.bw, t.bh
			}
			id, err := r.dev.CreateTexture(&desc)
			if err != nil {
				return err
			}
			if suffix == "surface" {
				v.surface = id
			} else {
				v.images = append(v.images, id)
			}
		}
		v.front, err = r.dev.CreateTexture(&gfx.TextureDesc{Label: "dlssd.transparent", Width: t.bw, Height: t.bh, Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureSampled | gfx.TextureCopySrc, Tag: gfx.MemRenderTarget})
		if err != nil {
			return err
		}
		v.frontDepth, err = r.dev.CreateTexture(&gfx.TextureDesc{Label: "dlssd.transparent.depth", Width: t.bw, Height: t.bh, Format: gfx.DepthFormatDefault, Usage: gfx.TextureRenderTarget, Tag: gfx.MemRenderTarget})
		if err != nil {
			return err
		}
		b := temporalPassBindings{TaaScene: v.surface, TaaDepth: v.depth, TaaMotion: v.front, TaaPrevious: r.shared.white}
		v.guides, err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "dlssd.guides", Layout: r.lay.temporalPass, Entries: b.entries()})
		if err != nil {
			return err
		}
	}
	if p.interpolate && p.midpoint == nil {
		v.f.Generate = 1
	}
	return nil
}

func (p *fidelityProvider) draw(c *gfx.CommandList, d TemporalDispatch, flag uint32, target gfx.TextureID, group gfx.BindGroupID) error {
	w, h, format := d.Width, d.Height, d.OutputFormat
	if flag == 1 || flag == 2 || flag >= 8 {
		w, h = d.InputWidth, d.InputHeight
	}
	if flag >= 8 {
		format = hdrFormat
	}
	if flag == 2 {
		format = p.motionFormat()
	}
	if flag == 1 {
		format = gfx.FormatR32Float
	}
	pipe, err := p.r.cache.Get(fullscreenKey(fidelityShader, flag, format))
	if err != nil {
		return err
	}
	c.BeginPass(gfx.RenderPassDesc{Label: "temporal.convert", Color: gfx.ColorAttachment{Target: target, Load: gfx.LoadClear}, Width: w, Height: h})
	c.SetPipeline(pipe)
	c.SetBindGroup(0, d.FrameGroup)
	c.SetBindGroup(groupTemporalPass, group)
	c.Draw(3, 1, 0, 0)
	c.EndPass()
	return nil
}

func (p *fidelityProvider) upscale(c *gfx.CommandList, d TemporalDispatch) error {
	v := p.views[d.View]
	for i := 1; i <= 2; i++ {
		if err := p.draw(c, d, uint32(i), v.images[i], d.InputGroup); err != nil {
			return err
		}
	}
	if p.reconstruction != nil {
		for i, flag := range []uint32{8, 16, 32} {
			if err := p.draw(c, d, flag, v.images[4+i], v.guides); err != nil {
				return err
			}
		}
	}
	f := &v.f
	f.Reset = 0
	if d.Reset || f.Index == 0 {
		f.Reset = 1
	}
	f.JitterX = -d.Jitter[0] * float32(d.InputWidth) * .5
	f.JitterY = d.Jitter[1] * float32(d.InputHeight) * .5
	storage := v.images
	if p.midpoint != nil {
		storage = storage[:4]
	}
	c.Native(gfx.NativeCompute{Backend: p.backend, Storage: storage, Record: func(physical, device, command uintptr, images []uintptr) error {
		f.GPU, f.Device, f.Command = uint64(physical), uint64(device), uint64(command)
		for i, id := range images[:min(len(images), len(f.Images))] {
			f.Images[i] = uint64(id)
		}
		f.Index++
		var err error
		if p.reconstruction != nil {
			err = p.reconstruction.Reconstruct(f, [3]uint64{uint64(images[4]), uint64(images[5]), uint64(images[6])}, v.view, v.projection)
		} else {
			err = p.lib.Call(f)
		}
		f.Command = 0
		v.failed = err != nil
		return err
	}})
	if p.midpoint != nil {
		p.midpoint.record(v, c)
	}
	return p.draw(c, d, 0, d.Output, v.output[0])
}

func (p *fidelityProvider) generate(c *gfx.CommandList, d TemporalDispatch) error {
	v := p.views[d.View]
	if v == nil || v.failed || v.f.Reset != 0 || v.f.Index < 2 {
		return fmt.Errorf("render: missing %s history", p.r.adapter.Name)
	}
	return p.draw(c, d, 4, d.Output, v.output[1])
}

// Record the nearest visible blended material independently of opaque
// guides. Replaying depth into a private attachment keeps the depth and
// velocity supplied to the SDK intact, even for intersecting panes.
func (v *fidelityView) drawFrontGuides(r *Renderer, ctx *gfx.PassContext, t *viewTargets) {
	c := ctx.Cmds
	hasFront := false
	for _, b := range r.batches {
		if m, ok := r.material(b.material); ok && m.blend && !b.shadowOnly && m.builtinPBR() {
			hasFront = true
			break
		}
	}
	pass := gfx.RenderPassDesc{Label: "dlssd.transparent", Color: gfx.ColorAttachment{Target: v.front}, Width: t.w, Height: t.h}
	if !hasFront {
		c.BeginPass(pass)
		c.EndPass()
		return
	}
	c.BeginPass(gfx.RenderPassDesc{Label: "dlssd.occluders", HasDepth: true, Width: t.w, Height: t.h, Depth: gfx.DepthAttachment{Target: v.frontDepth, Clear: gfx.DepthClearReverseZ}})
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, t.litGroup)
	r.drawDepth(drawCulled)
	c.EndPass()
	pass.HasDepth = true
	pass.Depth = gfx.DepthAttachment{Target: v.frontDepth, Load: gfx.LoadKeep}
	c.BeginPass(pass)
	defer c.EndPass()
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, t.litGroup)
	for _, b := range r.batches {
		m, msh, ok := r.batchObjects(b)
		if !ok || b.shadowOnly || !m.blend || !m.builtinPBR() || !r.batchInView(b, t) {
			continue
		}
		k := r.materialShape(msh, m.lit, b)
		k.Blend, k.Depth = gfx.BlendOpaque, gfx.ReverseZDepth(true)
		k.Features = k.Features&^LitUnlit | litSurfaceBuffer
		pipe, ok, failed := r.readyFor(k, b.mirrored)
		if !ok || failed {
			r.incomplete = true
			continue
		}
		c.SetPipeline(pipe)
		c.SetBindGroup(2, m.group)
		r.drawBatch(b, msh, drawCulled)
	}
}
