package render

import (
	"math/bits"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Fit independent projectors in the same five texture bindings as one
// material. All channels share a grid but choose their own tile resolution.
type decalMaps [5]gfx.TextureID

// minDecalTile is the side of a tile that is made even over the budget.
const minDecalTile = 128

type decalSets struct {
	maps [MaxSurfaceDecals]decalMaps
	n    int
}

// add returns the place of a material's maps, or -1 when there is none left.
func (d *decalSets) add(m materialBindings) int {
	set := decalMaps{m.BaseColorTex, m.MetalRoughTex, m.NormalTex, m.OcclusionTex, m.EmissiveTex}
	for i := range d.n {
		if d.maps[i] == set {
			return i
		}
	}
	if d.n == len(d.maps) {
		return -1
	}
	d.maps[d.n] = set
	d.n++
	return d.n - 1
}
func (d *decalSets) grid() (int, int) {
	cols := 1 << ((bits.Len(uint(d.n-1)) + 1) / 2)
	return cols, (d.n + cols - 1) / cols
}
func (d *decalSets) region(i int, rect mgl32.Vec4) mgl32.Vec4 {
	cols, rows := d.grid()
	x, y := float32(cols), float32(rows)
	return mgl32.Vec4{(float32(i%cols) + rect[0]) / x, (float32(i/cols) + rect[1]) / y, rect[2] / x, rect[3] / y}
}

type decalSheet struct {
	sets          decalSets
	maps          decalMaps
	channels      [5]gpuMips
	copies        [5][MaxSurfaceDecals]reduceStep
	pending, live bool
}

func (s *decalSheet) free(r *Renderer) {
	for k := range s.channels {
		s.channels[k].free(r)
		for _, step := range s.copies[k] {
			r.Defer(step.group.Resource())
			r.Defer(step.uniform.Resource())
		}
	}
	*s = decalSheet{}
}

func (s *decalSheet) assign(r *Renderer, sets decalSets) (decalMaps, error) {
	if s.sets == sets {
		return s.maps, nil
	}
	next := decalSheet{sets: sets, maps: sets.maps[0]}
	if sets.n > 1 {
		if err := next.create(r); err != nil {
			next.free(r)
			return decalMaps{}, err
		}
	}
	s.free(r)
	*s = next
	return s.maps, nil
}

func (s *decalSheet) create(r *Renderer) error {
	cols, rows := s.sets.grid()
	const label = "decals.tiles"
	limit := uint32(4096)
	if n := r.limits.MaxTextureDimension2D; n > 0 {
		limit = uint32(min(n, uint64(limit)))
	}
	size := func(need, grid uint32) uint32 {
		v := uint32(1)
		for v < need && 2*v*grid <= limit {
			v *= 2
		}
		return v
	}
	var tiles [len(s.channels)][2]uint32
	var formats [len(s.channels)]gfx.TextureFormat
	for k := range s.channels {
		w, h := uint32(1), uint32(1)
		// Keep colors in sRGB, and normal, roughness and occlusion samples
		// linear.
		formats[k] = gfx.FormatRGBA8Unorm
		if k == 0 || k == 4 {
			formats[k] = gfx.FormatRGBA8UnormSRGB
		}
		for _, set := range s.sets.maps[:s.sets.n] {
			extent := r.displaced.sizes[set[k]]
			if live := r.live.list[set[k]]; live != nil {
				extent[0], extent[1] = live.chain.w, live.chain.h
				s.live = true
			}
			w, h = max(w, extent[0]), max(h, extent[1])
			if (k == 0 || k == 4) && r.textures[set[k]] == gfx.FormatRGBA16Float {
				formats[k] = gfx.FormatRGBA16Float // values outside 0 to 1
			}
		}
		tiles[k] = [2]uint32{size(w, uint32(cols)), size(h, uint32(rows))}
	}
	// Stop before a mip can average two tiles.
	levels := func(tile [2]uint32) uint32 { return uint32(bits.Len32(min(tile[0], tile[1]))) }
	// Like uploads, halve what does not fit the budget. Small tiles may
	// exceed it, or the frame could not be drawn.
	for room := r.StreamingHeadroom(); ; {
		var need uint64
		most := uint32(0)
		for k, tile := range tiles {
			_, _, n := mipTextures(label, tile[0]*uint32(cols), tile[1]*uint32(rows), levels(tile), formats[k], gfx.MemTexture)
			need += n
			most = max(most, tile[0], tile[1])
		}
		if need <= room {
			break
		}
		if most <= minDecalTile {
			r.stats.Memory.OverBudget++
			break
		}
		for k := range tiles {
			for i, side := range tiles[k] {
				if side == most {
					tiles[k][i] /= 2
				}
			}
		}
	}
	for k := range s.channels {
		m := &s.channels[k]
		w, h := tiles[k][0], tiles[k][1]
		if err := m.createLevels(r, label, w*uint32(cols), h*uint32(rows), levels(tiles[k]), formats[k], gfx.MemTexture); err != nil {
			return err
		}
		s.maps[k] = m.color
		for i, set := range s.sets.maps[:s.sets.n] {
			step := &s.copies[k][i]
			if err := r.reduceStep(label, set[k], step); err != nil {
				return err
			}
			rect := s.sets.region(i, mgl32.Vec4{0, 0, 1, 1})
			scale := mgl32.Vec4{1 / float32(w), 1 / float32(h), float32(i % cols), float32(i / cols)}
			if err := r.writeReduction(step, gpuReduceStep{Bounds: rect, Scale: scale}); err != nil {
				return err
			}
		}
	}
	s.pending = true
	return nil
}

func (state *surfaceState) encodeSheet(r *Renderer) error {
	s := &state.sheet
	if state.count == 0 || !s.pending && !s.live {
		return nil
	}
	for k := range s.channels {
		m := &s.channels[k]
		key := reduceKey(m.format)
		key.Features = 1
		pipe, ok, failed := r.optional(key)
		if failed {
			return errBuiltinFailed
		}
		if !ok {
			state.count, state.unready = 0, true
			return nil
		}
		c := &r.cmds
		c.BeginPass(gfx.RenderPassDesc{Label: "decals.tiles", Color: gfx.ColorAttachment{Target: m.color}, Width: m.w, Height: m.h})
		c.SetPipeline(pipe)
		for i := range s.sets.n {
			c.SetBindGroup(groupReducePass, s.copies[k][i].group)
			c.Draw(6, 1, 0, 0)
		}
		c.EndPass()
		ready, err := m.draw(r, 0, 0, 0, 0, 0)
		if err != nil {
			return err
		}
		if !ready {
			state.count, state.unready = 0, true
			return nil
		}
	}
	return nil
}
