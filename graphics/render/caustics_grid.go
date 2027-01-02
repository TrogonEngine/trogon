package render

import (
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type causticGridPipelines struct {
	layout              gfx.BindGroupLayoutID
	clear, bin, resolve gfx.PipelineID
}

func (p *causticGridPipelines) free(r *Renderer) {
	for _, pipe := range []gfx.PipelineID{p.clear, p.bin, p.resolve} {
		r.Defer(pipe.Resource())
	}
	r.Defer(p.layout.Resource())
	*p = causticGridPipelines{}
}

func (g *causticTargets) freeGrids(r *Renderer) {
	for _, id := range g.grids {
		r.Defer(id.Resource())
	}
	g.grids = nil
	g.gridPath = 0
}

func (g *causticTargets) prepareGrid(r *Renderer, t *viewTargets, radius float32) error {
	g.bins = 0
	if len(g.grids) > 0 && (len(t.path.tiles) == 0 || g.gridPath != t.path.tiles[0].buf) {
		g.freeGrids(r)
	}
	if t.path.mode != gfx.TracedFull || radius < 0 || !finite(radius) {
		return nil
	}
	if radius == 0 {
		radius = .075
	}
	// Nine words per reservoir in the traced view's four-word scratch.
	// Each group holds all eight parities and eight subsamples per cell.
	g.bins = min(g.budget, 4*t.bw*t.path.tiles[0].rows/9) / 64 * 64
	if g.bins == 0 {
		return nil
	}
	g.radius = max(radius, .0001)
	if len(g.grids) > 0 {
		return nil
	}
	p := &r.caustics.grid
	var err error
	if p.layout == 0 {
		desc := layoutCausticGridCompute()
		if p.layout, err = r.dev.CreateBindGroupLayout(&desc); err != nil {
			return err
		}
		if err = r.computePipelines("caustic_grid_compute.wgsl", "caustics.grid", []gfx.BindGroupLayoutID{p.layout}, map[string]*gfx.PipelineID{
			"cs_beam_clear": &p.clear, "cs_beam_bin": &p.bin, "cs_beam_resolve": &p.resolve,
		}); err != nil {
			p.free(r)
			return err
		}
	}
	g.gridPath = t.path.tiles[0].buf
	for i := range t.path.tiles {
		b := causticGridComputeBindings{BeamLandings: g.buf, BeamBins: t.path.tiles[i].buf}
		id, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "caustics.grid", Layout: p.layout, Entries: b.entries()})
		if err != nil {
			g.freeGrids(r)
			return err
		}
		g.grids = append(g.grids, id)
	}
	return nil
}

// Both consumers use one launch in the current frame. Each dispatch ends
// its pass before the next stage reads the newly written storage.
func (g *causticTargets) launch(r *Renderer, t *viewTargets, ctx *gfx.PassContext) error {
	group, err := r.traceGroup(t, &g.trace, g.surface, g.buf)
	if err != nil {
		return fmt.Errorf("render: caustics: %w", err)
	}
	c := ctx.Cmds
	pipe := r.caustics.trace[0]
	if r.rt.native.active {
		pipe = r.caustics.trace[1]
	}
	c.BeginCompute()
	c.SetPipeline(pipe)
	c.SetBindGroup(0, ctx.FrameGroup)
	c.SetBindGroup(1, group)
	if r.rt.native.active {
		c.SetBindGroup(2, r.rt.native.group)
	}
	c.Dispatch(g.photons/causticGroup, 1, 1)
	c.EndPass()
	if g.bins != 0 {
		for i, grid := range g.grids {
			if t.path.tiles[i].first >= t.h {
				break
			}
			run := func(pipe gfx.PipelineID, n uint32) {
				c.BeginCompute()
				c.SetPipeline(pipe)
				c.SetBindGroup(0, grid)
				c.Dispatch(n/64, 1, 1)
				c.EndPass()
			}
			p := &r.caustics.grid
			run(p.clear, g.bins)
			run(p.bin, g.photons)
			run(p.resolve, g.bins)
		}
	}
	return nil
}
