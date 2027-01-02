package render

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/lighting/dynamicgi/photometry"
)

// Per-pixel indirect diffuse light (Config.PixelGI). While rays are traced,
// a compute pass follows one diffuse path per cell of a half-resolution
// grid. Filter passes accumulate the light over frames and smooth it, and a
// fullscreen pass stores it for the surface shaders in two bands below the
// view's reflections. It replaces the ambient term, which otherwise comes
// from the sky or an irradiance volume.

const (
	// The buffer's layout is in shaders/pixel_gi_data.wgsl.
	pixelGIHeader    = 64 * 4
	pixelGICellBytes = 20 * 4
	pixelGIBands     = 3 // reflections, light and its gradient
	pixelGIMaxBlend  = 4
	// pixelGIFrames is how long the light accumulates (PG_FRAMES), and how
	// many frames an unchanged view keeps drawing.
	pixelGIFrames = 32
	// pixelGISpare is how many frames unneeded layers stay, so that a glass
	// effect that comes and goes does not make new targets each time.
	pixelGISpare = 120
	// pixelGICarryWords is what a workgroup of pixel_gi_carry_compute.wgsl copies.
	pixelGICarryWords = 64 * 64
)

// pixelGIPipelines are shared by every view. A native trace pipeline goes
// with the device's ray scene layout.
type pixelGIPipelines struct {
	trace  [2]gfx.PipelineID // portable, native
	filter [5]gfx.PipelineID // cs_accumulate, then the smoothing passes
	// carry takes the light into a buffer for another number of layers.
	carry       gfx.PipelineID
	carryLayout gfx.BindGroupLayoutID
	failed      bool
	warned      bool
}

// pixelGITargets is a view's working memory and history.
type pixelGITargets struct {
	buf             gfx.BufferID
	trace           [2]rayTraceGroup
	filter, resolve gfx.BindGroupID
	on              bool
	layers, spare   uint32
	carry           gfx.BufferID // the buffer before, whose light this frame copies
	flip            uint32
	last, next      pixelGICamera
	pose            temporalCamera
	moving          bool
	lamps           []gfx.Light
	header          [pixelGIHeader]byte
}

// pixelGICamera is the raster camera of a frame, with its jitter.
type pixelGICamera struct {
	frame          uint64
	viewProj, view mgl32.Mat4
	origin         [3]float64
	w, h           uint32
}

// PixelGI reports whether per-pixel indirect light is requested.
func (r *Renderer) PixelGI() bool { return r.cfg.PixelGI }

// SetPixelGI turns per-pixel indirect light on or off between frames.
func (r *Renderer) SetPixelGI(on bool) error {
	if err := r.optionAllowed("per-pixel indirect light"); err != nil {
		return err
	}
	if on != r.cfg.PixelGI {
		r.cfg.PixelGI = on
		r.invalidate()
	}
	return nil
}

// PixelGIActive reports whether the last frame traced per-pixel indirect
// light in view i. It is false without ray tracing, or on a device whose
// limits are too low for the view's size.
func (r *Renderer) PixelGIActive(i int) bool {
	return i >= 0 && i < len(r.views) && r.views[i].rtOn && r.views[i].indirect.on
}

func pixelGIBytes(w, h uint32) uint64 {
	return pixelGIHeader + ((uint64(w)+1)/2)*((uint64(h)+1)/2)*pixelGICellBytes
}

func pixelGIBlendBytes(w, h, layers uint32) uint64 {
	// Two reprojection banks of four words per layer at half resolution.
	return pixelGIBytes(w, h) + ((uint64(w)+1)/2)*((uint64(h)+1)/2)*32*uint64(layers)
}

// Each covered layer needs a Z dispatch, two banks of surface history
// and one full-resolution band. Reduce the layer count before giving
// up opaque GI on devices with smaller storage or texture limits.
func (r *Renderer) pixelGILayers(t *viewTargets) uint32 {
	var count uint32
	limit := uint32(pixelGIMaxBlend)
	if r.cfg.DeepTransparency {
		limit = 8
	}
	for _, b := range r.blended {
		count += min(b.count, limit)
		if count >= limit {
			count = limit
			break
		}
	}
	for count > 0 && !r.pixelGIFits(t, count) {
		count--
	}
	return count
}

func (r *Renderer) pixelGIFits(t *viewTargets, layers uint32) bool {
	l := &r.limits
	return pixelGIBlendBytes(t.bw, t.bh, layers) <= min(l.MaxBufferSize, l.MaxStorageBufferBindingSize) &&
		uint64(t.bh)*uint64(pixelGIBands+layers) <= l.MaxTextureDimension2D &&
		uint64(1+layers) <= l.MaxComputeWorkgroupsPerDimension
}

func (r *Renderer) checkPixelGI(t *viewTargets) error {
	l := &r.limits
	if n := pixelGIBytes(t.bw, t.bh); n > min(l.MaxBufferSize, l.MaxStorageBufferBindingSize) {
		return fmt.Errorf("%w: %dx%d needs %d bytes, storage capacity %d", gfx.ErrUnsupported, t.bw, t.bh, n, min(l.MaxBufferSize, l.MaxStorageBufferBindingSize))
	}
	if h := uint64(t.bh) * pixelGIBands; h > l.MaxTextureDimension2D {
		return fmt.Errorf("%w: %d rows exceed MaxTextureDimension2D %d", gfx.ErrUnsupported, h, l.MaxTextureDimension2D)
	}
	return nil
}

// rayProgram compiles a compute program, with the light extras or without.
func (r *Renderer) rayProgram(file string, native, extras bool) (gfx.ShaderID, error) {
	return r.compileRayProgram(file, native, extras, false)
}

func (r *Renderer) compileRayProgram(file string, native, extras, simple bool) (gfx.ShaderID, error) {
	text, _ := builtinFile(file)
	src, err := expand(file, text, nil)
	if err != nil {
		return 0, err
	}
	code, err := preprocess(src.text, func(name string) bool {
		return native && name == "NATIVE_RAYS" || extras && name == lightSwitch || simple && name == "TROGON_SIMPLE_TRACE"
	})
	if err != nil {
		return 0, err
	}
	desc := gfx.ShaderDesc{Label: file, WGSL: code}
	var sh gfx.ShaderID
	if native {
		desc.WGSL = nativeRayPrefix + code
		sh, err = r.dev.CreateShader(&desc)
	} else {
		sh, err = createBuiltinShader(r.dev, &desc)
	}
	if err != nil {
		return 0, src.locate(err)
	}
	return sh, nil
}

func (r *Renderer) buildPixelGI() error {
	p := &r.pixelGI
	native := r.rt.native.active
	idx := 0
	groups := []gfx.BindGroupLayoutID{r.lay.frame, r.lay.rtCompute}
	if native {
		idx = 1
		groups = append(groups, r.rt.native.layout)
	}
	if p.trace[idx] == 0 {
		if err := r.checkWorkgroup("per-pixel indirect light", 8, 8); err != nil {
			return err
		}
		sh, err := r.rayProgram("pixel_gi.wgsl", native, false)
		if err != nil {
			return err
		}
		defer r.Defer(sh.Resource())
		if p.trace[idx], err = r.dev.CreateComputePipeline(&gfx.ComputePipelineDesc{Label: "pixel_gi.trace", Shader: sh,
			Entry: "cs_indirect", BindGroupLayouts: groups}); err != nil {
			return err
		}
	}
	if p.filter[len(p.filter)-1] != 0 {
		return nil
	}
	sh, err := r.rayProgram("pixel_gi_filter.wgsl", false, false)
	if err != nil {
		return err
	}
	defer r.Defer(sh.Resource())
	for i, entry := range [...]string{"cs_accumulate", "cs_smooth1", "cs_smooth2", "cs_smooth4", "cs_smooth8"} {
		if p.filter[i] != 0 {
			continue
		}
		if p.filter[i], err = r.dev.CreateComputePipeline(&gfx.ComputePipelineDesc{Label: "pixel_gi." + entry, Shader: sh,
			Entry: entry, BindGroupLayouts: []gfx.BindGroupLayoutID{r.lay.frame, r.lay.pixelGI}}); err != nil {
			return err
		}
	}
	return nil
}

func (p *pixelGIPipelines) free(r *Renderer) {
	for _, id := range append(append(p.trace[:], p.filter[:]...), p.carry) {
		r.Defer(id.Resource())
	}
	r.Defer(p.carryLayout.Resource())
	*p = pixelGIPipelines{}
}

// preparePixelGI makes or drops the view's working memory before its frame
// uniform is filled. A failure leaves the usual ambient light.
func (r *Renderer) preparePixelGI(t *viewTargets, i int) error {
	g := &t.indirect
	g.on, t.priorRefl = false, 0
	if g.carry != 0 {
		g.carry, g.last = 0, pixelGICamera{} // the last frame never copied it
	}
	if !r.cfg.PixelGI || !r.rt.on || t.path.mode == gfx.TracedFull || r.pixelGI.failed {
		if g.buf == 0 {
			return nil
		}
		g.free(r)
		return r.reflectionTarget(t, fmt.Sprintf("view%d", i), 1)
	}
	if err := r.checkPixelGI(t); err != nil {
		if !r.pixelGI.warned {
			r.pixelGI.warned = true
			r.log.Warn("render: per-pixel indirect light is off for this view", "err", err)
		}
		return nil // a new size starts without a buffer
	}
	if err := r.buildPixelGI(); err != nil {
		r.pixelGI.failed = true
		r.log.Error("render: per-pixel indirect light is off", "err", err)
		return nil
	}
	want := r.pixelGILayers(t)
	if want < g.layers && g.spare < pixelGISpare && r.pixelGIFits(t, g.layers) {
		g.spare++
	} else {
		g.spare = 0
		if want != g.layers {
			g.relayer(r, want)
		}
	}
	if g.buf == 0 {
		if err := r.pixelGITargets(t, fmt.Sprintf("view%d", i)); err != nil {
			g.free(r)
			return err
		}
	}
	g.on = true
	return nil
}

func (r *Renderer) pixelGITargets(t *viewTargets, label string) error {
	g := &t.indirect
	size := pixelGIBlendBytes(t.bw, t.bh, g.layers)
	if err := r.reflectionTarget(t, label, pixelGIBands+g.layers); err != nil {
		return err
	}
	var err error
	if g.buf, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: label + ".pixel_gi", Size: size,
		Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemRenderTarget}); err != nil {
		return err
	}
	fb := pixelGiComputeBindings{PgData: g.buf, PgDepth: t.depth}
	if g.filter, err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: label + ".pixel_gi_filter", Layout: r.lay.pixelGI,
		Entries: fb.entries()}); err != nil {
		return err
	}
	rb := rtResolvePassBindings{RtResult: g.buf, RtResolveDepth: t.depth}
	g.resolve, err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: label + ".pixel_gi_resolve", Layout: r.lay.rtResolvePass,
		Entries: rb.entries()})
	return err
}

// reflectionTarget replaces the view's reflection texture by one of the
// given number of bands, and the groups that bind it.
func (r *Renderer) reflectionTarget(t *viewTargets, label string, bands uint32) error {
	tex, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: label + ".rt_reflections", Width: t.bw, Height: t.bh * bands,
		Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureSampled, Tag: gfx.MemRenderTarget})
	if err != nil {
		return err
	}
	group, err := r.litGroup(label, t.ao, &t.lb, tex)
	if err != nil {
		_ = r.dev.Release(tex.Resource())
		return err
	}
	for _, res := range []gfx.Resource{t.rtRefl.Resource(), t.litGroup.Resource(), t.rtTrace[0].id.Resource(), t.rtTrace[1].id.Resource()} {
		r.Defer(res)
	}
	t.priorRefl = t.rtRefl
	t.rtRefl, t.litGroup, t.transparentGroup = tex, group, 0
	t.rtTrace = [2]rayTraceGroup{}
	return nil
}

// relayer drops the targets and keeps the history: the opaque light, and the
// layers' that stay, do not depend on how many layers there are.
func (g *pixelGITargets) relayer(r *Renderer, layers uint32) {
	g.freeTargets(r)
	g.carry, g.layers = g.buf, layers
	g.trace, g.filter, g.resolve, g.buf = [2]rayTraceGroup{}, 0, 0, 0
}

// freeTargets lets go of them once the frame that is made now is done.
func (g *pixelGITargets) freeTargets(r *Renderer) {
	for _, id := range []gfx.BindGroupID{g.trace[0].id, g.trace[1].id, g.filter, g.resolve} {
		r.Defer(id.Resource())
	}
	r.Defer(g.buf.Resource())
}

func (g *pixelGITargets) free(r *Renderer) {
	g.freeTargets(r)
	*g = pixelGITargets{}
}

// encodeCarry copies the light from the buffer before.
func (g *pixelGITargets) encodeCarry(c *gfx.CommandList, r *Renderer, t *viewTargets) error {
	p, layout := &r.pixelGI, layoutPixelGiCarryCompute()
	var err error
	if p.carryLayout == 0 {
		if p.carryLayout, err = r.dev.CreateBindGroupLayout(&layout); err != nil {
			return err
		}
	}
	if p.carry == 0 {
		sh, err := r.rayProgram("pixel_gi_carry_compute.wgsl", false, false)
		if err != nil {
			return err
		}
		defer r.Defer(sh.Resource())
		if p.carry, err = r.dev.CreateComputePipeline(&gfx.ComputePipelineDesc{Label: "pixel_gi.carry", Shader: sh,
			Entry: "main", BindGroupLayouts: []gfx.BindGroupLayoutID{p.carryLayout}}); err != nil {
			return err
		}
	}
	b := pixelGiCarryComputeBindings{PgBefore: g.carry, PgAfter: g.buf}
	group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "pixel_gi.carry", Layout: p.carryLayout, Entries: b.entries()})
	if err != nil {
		return err
	}
	r.Defer(group.Resource())
	words := (pixelGIBlendBytes(t.bw, t.bh, g.layers) - pixelGIHeader) / 4
	c.BeginCompute()
	c.SetPipeline(p.carry)
	c.SetBindGroup(0, group)
	c.Dispatch(uint32((words+pixelGICarryWords-1)/pixelGICarryWords), 1, 1)
	c.EndPass()
	g.carry = 0
	return nil
}

// upload writes the header for this frame, whose uniform is filled.
func (g *pixelGITargets) upload(r *Renderer, t *viewTargets, p *gfx.FramePacket, v *gfx.View) error {
	if !g.on {
		return nil
	}
	frame := r.stats.Frames + 1
	g.next = pixelGICamera{frame: frame, viewProj: r.frame.ViewProj, view: r.frame.View, origin: v.Lens.Origin, w: t.w, h: t.h}
	g.flip = 1 - g.flip
	last := &g.last
	b := &g.header
	clear(b[:])
	g.moving = len(r.motion.batches) > 0
	if g.moving {
		putU32(b[11*4:], 1)
		proj := g.pose.proj
		putFloats(b[12*4:], []float32{proj[10], proj[11], proj[14], proj[15]})
	}
	f := &r.frame
	g.pose = temporalCamera{wind: f.Wind, phase: f.WindPhase, paths: f.WindPaths, flows: f.WindFlows, boxes: f.WindBoxes,
		lensHistory: lensHistory{view: v.View, proj: v.Proj}}
	for i, x := range []uint32{(t.w + 1) / 2, (t.h + 1) / 2, (last.w + 1) / 2, (last.h + 1) / 2, uint32(frame), 0, g.flip,
		((t.bw + 1) / 2) * ((t.bh + 1) / 2)} {
		putU32(b[i*4:], x)
	}
	if last.frame != 0 && last.frame+1 == frame && !v.Lens.Cut {
		putU32(b[5*4:], 1)
		putFloats(b[8*4:], []float32{float32(last.w), float32(last.h)})
		o := v.Lens.Origin
		shift := mgl32.Translate3D(float32(o[0]-last.origin[0]), float32(o[1]-last.origin[1]), float32(o[2]-last.origin[2]))
		clip, view := last.viewProj.Mul4(shift), last.view.Mul4(shift)
		for i := range 4 {
			row := clip.Row(i)
			putFloats(b[(16+4*i)*4:], row[:])
		}
		row := view.Row(2)
		putFloats(b[32*4:], row[:])
		g.lampChanges(p.Lights, mgl32.Vec3{shift[12], shift[13], shift[14]})
	}
	g.lamps = append(g.lamps[:0], p.Lights...)
	return r.dev.WriteBuffer(g.buf, 0, b[:])
}

// Record the affected regions in unused header words. A camera cut or
// incomplete frame already discards all history. Small continuous changes
// keep the shader's variance-based adaptation.
func (g *pixelGITargets) lampChanges(now []gfx.Light, originDelta mgl32.Vec3) {
	b := g.header[:]
	count := 0
	add := func(l gfx.Light) {
		if l.Intensity <= 0 || l.Color.LenSqr() == 0 {
			return
		}
		if count < 7 {
			region := l.Position.Vec4(effectiveRange(&l)*1.5 + max(l.Width, l.Height))
			putFloats(b[(36+count*4)*4:], region[:])
		}
		count++
	}
	for i := range max(len(now), len(g.lamps)) {
		var old, next gfx.Light
		if i < len(g.lamps) {
			old = g.lamps[i]
			old.Position = old.Position.Sub(originDelta)
		}
		if i < len(now) {
			next = now[i]
		}
		if old == next {
			continue
		}
		a, c := old.Color.Mul(old.Intensity), next.Color.Mul(next.Intensity)
		distance := old.Position.Sub(next.Position).LenSqr()
		reach, nextReach := effectiveRange(&old), effectiveRange(&next)
		r := max(reach, nextReach)
		if old.Type == next.Type && old.Channels == next.Channels && old.Shadows == next.Shadows &&
			old.Projector == next.Projector && old.Image == next.Image && old.Pattern == next.Pattern &&
			old.Direction.Sub(next.Direction).LenSqr() < .04 && distance < .01*r*r &&
			mgl32.Abs(reach-nextReach) < .2*r && sameBeam(&old, &next) && a.Sub(c).LenSqr() <= .04*max(a.LenSqr(), c.LenSqr()) {
			continue
		}
		add(old)
		if distance != 0 || nextReach > reach || old.Intensity <= 0 || a.LenSqr() == 0 ||
			max(next.Width, next.Height) > max(old.Width, old.Height) {
			add(next)
		}
		if count > 7 {
			putU32(b[5*4:], 0)
			return
		}
	}
	putU32(b[10*4:], uint32(count))
}

// sameBeam reports whether a light still shines much the same way: its cone,
// profile and size may change a little.
func sameBeam(a, b *gfx.Light) bool {
	near := func(x, y float32) bool { return abs32(x-y) <= .2*max(x, y) }
	if a.Type == gfx.LightSpot {
		// The share of all directions that the cone lights.
		share := func(l *gfx.Light) float32 {
			inner, outer := photometry.SpotCone(l)
			return 1 - float32(math.Cos(float64(inner))+math.Cos(float64(outer)))/2
		}
		if !near(share(a), share(b)) {
			return false
		}
	}
	if isArea(a) && (a.TwoSided != b.TwoSided || !near(a.Width, b.Width) || !near(a.Height, b.Height) || a.Up.Sub(b.Up).LenSqr() >= .04) {
		return false
	}
	for i := range a.Profile {
		if abs32(a.Profile[i]-b.Profile[i]) > .2 {
			return false
		}
	}
	return true
}

// finish keeps this frame as history if it reached the device complete.
func (g *pixelGITargets) finish(frame uint64, complete bool) {
	if g.on && complete && g.next.frame == frame {
		g.last = g.next
	} else {
		g.last = pixelGICamera{}
	}
}

// encode records the compute stages, before the reflections are resolved.
func (g *pixelGITargets) encode(ctx *gfx.PassContext, r *Renderer, t *viewTargets) error {
	group, err := r.rayGroup(t, &g.trace, g.buf, r.shared.envSpec)
	if err != nil {
		return err
	}
	c := ctx.Cmds
	if g.carry != 0 {
		if err := g.encodeCarry(c, r, t); err != nil {
			return err
		}
	}
	x, y := ((t.w+1)/2+7)/8, ((t.h+1)/2+7)/8
	c.BeginCompute()
	pipe := r.pixelGI.trace[0]
	if r.rt.native.active {
		pipe = r.pixelGI.trace[1]
	}
	c.SetPipeline(r.rayPipeline(pipe, "pixel_gi.wgsl", "cs_indirect", r.rt.native.active))
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, group)
	if r.rt.native.active {
		c.SetBindGroup(2, r.rt.native.group)
	}
	c.Dispatch(x, y, 1+g.layers)
	c.EndPass()
	for _, pipe := range r.pixelGI.filter {
		c.BeginCompute()
		c.SetPipeline(pipe)
		c.SetBindGroup(0, ctx.FrameGroup)
		c.SetBindGroup(1, g.filter)
		c.Dispatch(x, y, 1)
		c.EndPass()
	}
	return nil
}

// encodeResolve draws the bands after the reflections pass, which clears
// them: until the pipeline is built, surfaces find no traced light there.
func (g *pixelGITargets) encodeResolve(ctx *gfx.PassContext, r *Renderer, t *viewTargets) error {
	pipe, ok, failed := r.ready(fullscreenKey(pixelGIResolve, 0, hdrFormat))
	if failed {
		return errBuiltinFailed
	}
	if !ok {
		return nil
	}
	c := ctx.Cmds
	height := (2+g.layers)*t.bh + t.h
	c.BeginPass(gfx.RenderPassDesc{Label: "pixel_gi.resolve", Color: gfx.ColorAttachment{Target: t.rtRefl, Load: gfx.LoadKeep},
		Width: t.w, Height: height})
	c.SetPipeline(pipe)
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, g.resolve)
	c.Draw(6, 1, 0, g.layers)
	c.EndPass()
	return nil
}
