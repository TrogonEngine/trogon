package render

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/virtualtexture"
)

type tileRequests struct {
	layout        gfx.BindGroupLayoutID
	pipe          gfx.PipelineID
	subscriptions map[gfx.MaterialID]*TileFeedback
}

func (s *tileRequests) free(r *Renderer) {
	for _, f := range s.subscriptions {
		_ = f.Close()
	}
	r.Defer(s.pipe.Resource())
	r.Defer(s.layout.Resource())
	*s = tileRequests{}
}

type tileGroup struct {
	target gfx.TextureID
	group  gfx.BindGroupID
}

// TileFeedback collects the virtual pages touched by one material across
// the frame's views. The GPU compacts the image into one bit per mip tile.
// It retains one outstanding copy at most and never waits during Poll.
type TileFeedback struct {
	r        *Renderer
	material gfx.MaterialID
	pages    int
	output   gfx.BufferID
	data     []byte
	groups   []tileGroup
	frame    uint64
	missed   bool
	poll     func([]byte) (bool, error)
	idx      gfx.SubmissionIndex
	cmd      gfx.CommandList
}

func (r *Renderer) NewTileFeedback(id gfx.MaterialID, pages int) (*TileFeedback, error) {
	if err := r.optionAllowed("tile feedback"); err != nil {
		return nil, err
	}
	s := &r.tiles
	if _, ok := r.dev.(feedbackDevice); !ok || !r.builtins || !r.dev.Caps().Backend.DesktopCompute() || r.checkWorkgroup("tile feedback", 8, 8) != nil || pages > 2048 {
		return nil, gfx.ErrUnsupported
	}
	m, ok := r.material(id)
	if !ok || !m.virtualBase || pages < 2 || pages&(pages-1) != 0 || s.subscriptions[id] != nil {
		return nil, fmt.Errorf("render: invalid virtual material or page grid")
	}
	// A lit material does not need the program that draws the requests.
	if !r.cache.has(virtualtexture.Shader) {
		if err := r.RegisterVirtualTextures(); err != nil {
			return nil, err
		}
	}
	if s.pipe == 0 {
		d := layoutTileFeedbackCompute()
		var err error
		if s.layout, err = r.dev.CreateBindGroupLayout(&d); err != nil {
			return nil, err
		}
		if err = r.computePipelines("tile_feedback_compute.wgsl", "tiles.visible", []gfx.BindGroupLayoutID{s.layout}, map[string]*gfx.PipelineID{"cs_tiles": &s.pipe}); err != nil {
			s.free(r)
			return nil, err
		}
		if err = r.RegisterPass(gfx.PassOpaque, tilePass{r}); err != nil {
			s.free(r)
			return nil, err
		}
		s.subscriptions = make(map[gfx.MaterialID]*TileFeedback)
	}
	// A full quadtree with n^2 leaves contains (4n^2-1)/3 nodes.
	size := ((4*pages*pages-1)/3 + 31) / 32 * 4
	out, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "tiles.visible", Size: uint64(size), Usage: gfx.BufferStorage | gfx.BufferCopyDst | gfx.BufferCopySrc, Tag: gfx.MemInstance})
	if err != nil {
		return nil, err
	}
	f := &TileFeedback{r: r, material: id, output: out, pages: pages, data: make([]byte, size)}
	s.subscriptions[id] = f
	return f, nil
}

type tilePass struct{ r *Renderer }

func (tilePass) Name() string     { return "virtual texture requests" }
func (tilePass) OwnTargets() bool { return true }
func (p tilePass) Encode(ctx *gfx.PassContext) error {
	r := p.r
	for _, f := range r.tiles.subscriptions {
		if f.poll != nil {
			continue
		}
		if f.frame != r.stats.Frames+1 {
			clear(f.data)
			if err := r.dev.WriteBuffer(f.output, 0, f.data); err != nil {
				return err
			}
			f.frame = r.stats.Frames + 1
			f.missed = false
		}
		if err := f.encode(ctx); err != nil {
			return err
		}
	}
	return nil
}

func (f *TileFeedback) encode(ctx *gfx.PassContext) error {
	r := f.r
	t, c := r.cur, ctx.Cmds
	active := false
	for _, b := range r.batches {
		if b.material != f.material || !r.batchInView(b, t) {
			continue
		}
		mat, m, ok := r.batchObjects(b)
		if !ok {
			continue
		}
		k := mat.lit
		k.Shader, k.Features = virtualtexture.Shader, virtualtexture.Feedback
		k = r.materialShape(m, k, b)
		pipe, ready, failed := r.readyFor(k, b.mirrored)
		if failed {
			return errBuiltinFailed
		}
		if !ready {
			f.missed = true
			continue
		}
		if !active {
			if t.tileIDs == 0 {
				target, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "tiles.ids", Width: t.bw, Height: t.bh, Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureSampled, Tag: gfx.MemRenderTarget})
				if err != nil {
					return err
				}
				t.tileIDs = target
			}
			c.BeginPass(gfx.RenderPassDesc{Label: "virtual texture requests", Width: t.w, Height: t.h, Color: gfx.ColorAttachment{Target: t.tileIDs, Load: gfx.LoadClear}, HasDepth: true, Depth: gfx.DepthAttachment{Target: t.depth, Load: gfx.LoadKeep}})
			c.SetBindGroup(0, ctx.FrameGroup)
			c.SetBindGroup(1, t.litGroup)
			active = true
		}
		c.SetPipeline(pipe)
		c.SetBindGroup(2, mat.group)
		r.drawBatch(b, m, drawCulled)
	}
	if !active {
		return nil
	}
	c.EndPass()
	i := ctx.ViewIndex
	for len(f.groups) <= i {
		f.groups = append(f.groups, tileGroup{})
	}
	g := &f.groups[i]
	if g.target != t.tileIDs {
		bindings := tileFeedbackComputeBindings{TileIds: t.tileIDs, TileBits: f.output}
		id, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "tiles.visible", Layout: r.tiles.layout, Entries: bindings.entries()})
		if err != nil {
			return err
		}
		r.Defer(g.group.Resource())
		*g = tileGroup{t.tileIDs, id}
	}
	c.BeginCompute()
	c.SetPipeline(r.tiles.pipe)
	c.SetBindGroup(0, g.group)
	c.Dispatch((t.w+7)/8, (t.h+7)/8, 1)
	c.EndPass()
	return nil
}

// Poll appends a completed sample to dst. A fresh empty sample indicates
// complete occlusion. Missing pipelines leave the last good sample intact.
func (f *TileFeedback) Poll(dst []virtualtexture.Page) ([]virtualtexture.Page, bool, error) {
	r := f.r
	if r == nil {
		return dst, false, gfx.ErrClosed
	}
	if r.inFrame {
		return dst, false, fmt.Errorf("render: polling tile feedback inside a frame")
	}
	if f.poll == nil {
		if f.frame == 0 || f.frame != r.stats.Frames || f.missed || r.lastIncomp {
			return dst, false, nil
		}
		f.cmd.Reset()
		idx, poll, err := r.dev.(feedbackDevice).SubmitFeedback(&f.cmd, f.output, uint64(len(f.data)))
		if idx != 0 {
			r.last = idx
		}
		if err != nil {
			return dst, false, err
		}
		f.idx, f.poll, f.frame = idx, poll, 0
	}
	done, err := f.poll(f.data)
	if !done && err == nil {
		return dst, false, nil
	}
	f.poll = nil
	if err != nil {
		return dst, false, err
	}
	for off := 0; off < len(f.data); off += 4 {
		for mask := binary.LittleEndian.Uint32(f.data[off:]); mask != 0; mask &= mask - 1 {
			index := off*8 + bits.TrailingZeros32(mask)
			for side, mip := f.pages, 0; side > 1; side, mip = side/2, mip+1 {
				if index < side*side {
					dst = append(dst, virtualtexture.Page{X: index % side, Y: index / side, Mip: mip})
					break
				}
				index -= side * side
			}
		}
	}
	return dst, true, nil
}

func (f *TileFeedback) Close() error {
	r := f.r
	if r == nil {
		return nil
	}
	var err error
	if f.poll != nil {
		err = r.dev.Wait(f.idx)
		_, e := f.poll(nil)
		err = errors.Join(err, e)
	}
	for _, g := range f.groups {
		r.Defer(g.group.Resource())
	}
	r.Defer(f.output.Resource())
	delete(r.tiles.subscriptions, f.material)
	*f = TileFeedback{}
	return err
}
