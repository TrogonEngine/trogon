package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

// RayPipelinePending reports whether the last frame requested ray tracing
// but had to wait for the driver to compile its pipeline.
func (r *Renderer) RayPipelinePending() bool { return r.rt.waiting }

// The render thread owns the shader and layouts until the driver's call
// returns. Only the result crosses threads. Each variant has at most one
// build in flight, even when Play switches scenes or tracing is toggled.
type tracePipeline struct {
	id      gfx.PipelineID
	shader  gfx.ShaderID
	pending <-chan traceResult
	simple  bool
}

// Preview packets often contain only mesh geometry and directional light.
// Check the same sources as prepareLights, prepareRayParticles and raySplats.
// Generated lightning and emissive volumes can contribute without a lamp.
func (r *Renderer) simpleTrace(p *gfx.FramePacket) bool {
	return r.cfg.BackgroundRayPipelines && len(p.Lights) == 0 && !r.plumes.radiant &&
		len(p.Billboards) == 0 && len(p.GPUEmitters) == 0 && r.strikes.count == 0
}

// Keep the general pipeline once requested. A moving lamp must not keep
// triggering compilation as it enters and leaves the view.
func (p *tracePipeline) ready(simple bool) bool {
	return p.id != 0 && (!p.simple || simple)
}

type traceResult struct {
	id  gfx.PipelineID
	err error
}

func (p *tracePipeline) finish(r *Renderer, result traceResult) error {
	r.Defer(p.shader.Resource())
	p.shader, p.pending = 0, nil
	p.id = result.id
	return result.err
}

func (p *tracePipeline) request(r *Renderer, layout gfx.BindGroupLayoutID) error {
	if p.pending != nil {
		select {
		case result := <-p.pending:
			if err := p.finish(r, result); err != nil {
				return err
			}
		default:
			return nil
		}
	}
	if p.ready(r.rt.simple) {
		return nil
	}
	if p.id != 0 {
		r.Defer(p.id.Resource())
		p.id = 0
	}
	if err := r.checkWorkgroup(rtShader, 8, 8); err != nil {
		return err
	}
	p.simple = r.rt.simple
	sh, err := r.compileRayProgram("rt.wgsl", layout != 0, false, p.simple)
	if err != nil {
		return err
	}
	p.shader = sh
	desc := gfx.ComputePipelineDesc{
		Label: rtShader, Shader: sh, Entry: "cs_trace",
		BindGroupLayouts: []gfx.BindGroupLayoutID{r.lay.frame, r.lay.rtCompute},
	}
	if layout != 0 {
		desc.Label = "trogon.native_rays"
		desc.BindGroupLayouts = append(desc.BindGroupLayouts, layout)
	}
	dev := r.dev
	build := func() traceResult {
		id, err := dev.CreateComputePipeline(&desc)
		return traceResult{id, err}
	}
	if !r.cfg.BackgroundRayPipelines {
		return p.finish(r, build())
	}
	done := make(chan traceResult, 1)
	p.pending = done
	go func() { done <- build() }()
	return nil
}

func (p *tracePipeline) free(r *Renderer) {
	if p.pending != nil {
		_ = p.finish(r, <-p.pending)
	}
	r.Defer(p.id.Resource())
	p.id = 0
}
