package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A simulation can run several steps before a view, or show the previous
// snapshot on an asynchronous queue. Pair motion and time with that copy.
type liquidTiming struct {
	time  float64
	reset uint64
}

func (l *Liquid) shownMotion(place gfx.BufferID) (gfx.BufferID, uint64, liquidTiming) {
	if l.async.dev == nil {
		return l.buffers[1], 0, l.timing
	}
	i := 0
	if place == l.async.copies[1] {
		i = 1
	}
	return place, uint64(l.cfg.Particles+l.cfg.Bubbles) * 16, l.async.timing[i]
}

type liquidSnapshot struct {
	lensHistory
	liquidTiming
	id          gfx.LiquidID
	targetImage gfx.TextureID
	projection  mgl32.Mat4
	eye         mgl32.Vec4
	ids         [gfx.MaxVolumes]gfx.VolumeID
	boxes       [gfx.MaxVolumes]mgl32.Mat4
}

type liquidHistory struct {
	images         [2]gfx.TextureID
	groups         [2]gfx.BindGroupID
	params, pool   gfx.BufferID
	last           int
	previous, next liquidSnapshot
	data           [gpuLiquidPreviousSize]byte
}

func (h *liquidHistory) free(r *Renderer) {
	if h == nil {
		return
	}
	for i := range h.groups {
		r.Defer(h.groups[i].Resource())
		r.Defer(h.images[i].Resource())
	}
	r.Defer(h.params.Resource())
}

func (h *liquidHistory) finish(frame uint64, valid bool) {
	if h == nil || h.next.id == 0 {
		return
	}
	if valid && frame == h.next.frame {
		h.last = 1 - h.last
		h.previous = h.next
	} else {
		h.previous = liquidSnapshot{}
	}
	h.next = liquidSnapshot{}
}

func (g *liquidTargets) prepareHistory(r *Renderer, t *viewTargets, l *Liquid, v *gfx.View) (err error) {
	s := &r.plumes
	h := g.history
	if h == nil || h.pool != s.pool {
		h = &liquidHistory{pool: s.pool}
		defer func() {
			if err != nil && h != g.history {
				h.free(r)
			}
		}()
		h.params, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "liquid.previous", Size: gpuLiquidPreviousSize, Usage: gfx.BufferUniform | gfx.BufferCopyDst, Tag: gfx.MemUniform})
		if err != nil {
			return err
		}
		view := liquidPassBindings{LiquidCoverage: g.coverage, LiquidShadow: g.shadow, LiquidDepth: g.near, LiquidThick: g.thick, LiquidScene: t.refraction}
		for i := range h.images {
			h.images[i], err = r.dev.CreateTexture(&gfx.TextureDesc{Label: "liquid.history", Width: t.bw, Height: t.bh, Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureSampled, Tag: gfx.MemRenderTarget})
			if err != nil {
				return err
			}
			media := liquidVolumePassBindings{Plumes: s.uniform, PlumePool: s.pool, PlumeLight: s.light, LiquidPrevious: h.params, LiquidHistory: h.images[i]}
			h.groups[i], err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "liquid.history", Layout: r.lay.liquidVolumes, Entries: append(view.entries(), media.entries()...)})
			if err != nil {
				return err
			}
		}
		g.history.free(r)
		g.history = h
	}
	place, _ := l.shown()
	_, _, timing := l.shownMotion(place)
	f := &r.frame
	next := liquidSnapshot{
		lensHistory:  lensHistory{frame: r.stats.Frames + 1, view: v.View, proj: v.Proj, origin: v.Lens.Origin, size: f.Viewport, target: v.Target},
		liquidTiming: timing, id: l.id, targetImage: v.Texture, projection: f.ViewProj, eye: f.CameraPos,
	}
	prev := &h.previous
	var u gpuLiquidPrevious
	dt := timing.time - prev.time
	if prev.id == l.id && prev.reset == timing.reset && prev.frame == r.stats.Frames && !v.Lens.Cut &&
		prev.target == v.Target && prev.targetImage == v.Texture && prev.size == f.Viewport && prev.proj == v.Proj &&
		prev.origin == v.Lens.Origin && dt >= 0 && dt <= .1 {
		u.Projection = prev.projection
		u.Eye = prev.eye.Vec3().Vec4(r.cfg.LiquidReflectionHistory)
		u.Flow[0] = float32(dt)
	}
	for i, item := range s.drawn {
		box := &s.uniforms.Items[i]
		if box.Emission == (mgl32.Vec4{}) {
			continue
		}
		next.ids[i] = item.id
		// The transform is stored in rows. Normalize the local extent so a
		// resampled volume can still map a hit into the previous box.
		pose := mgl32.Ident4()
		for row := range 3 {
			for col := range 4 {
				value := box.ToPacket[row][col]
				if col < 3 {
					value *= box.Lattice[col]
				}
				pose[col*4+row] = value
			}
		}
		next.boxes[i] = pose
		match := -1
		for j, id := range prev.ids {
			if id == item.id {
				if match >= 0 {
					match = -1
					break
				}
				match = j
			}
		}
		if match >= 0 && u.Eye[3] > 0 {
			u.Emitters[i] = prev.boxes[match]
		}
	}
	u.Encode(h.data[:])
	if err = r.dev.WriteBuffer(h.params, 0, h.data[:]); err != nil {
		return err
	}
	h.next = next
	return nil
}
