package render

import "encoding/binary"
import "github.com/trogonengine/trogon/core/contracts/gfx"

// A ray hit can sample any scene material, independent of the current
// draw's bindings. Each distinct uploaded texture gets one filtered tile
// in the existing ray storage buffer, after the immutable UV and alpha data.
const rayTileBytes = 128 * 128 * 4

type raySource struct {
	texture  gfx.TextureID
	root     gfx.BufferID // virtual base only, supplies immutable root dimensions
	words    uint32       // packed Gaussian PLY, copied losslessly
	revision uint64       // a streaming pool can reuse the same texture
}
type rayTile struct {
	source raySource
	offset uint64
}

type rayTiles struct {
	films      []filmTileJob
	filmLayout gfx.BindGroupLayoutID
	layout     gfx.BindGroupLayoutID
	pipe       gfx.PipelineID
	words      gfx.PipelineID
	jobs       []rayTile
	end        uint64
}

func (t *rayTiles) prepare(start, align, limit uint64, keys []coverageKey, headers map[coverageKey]uint32, data []byte) {
	t.jobs = t.jobs[:0]
	clear(t.films)
	t.films = t.films[:0]
	t.end = start
	seen := make(map[raySource]uint32)
	align = max(align, 4)
	films := make(map[*rayFilm]uint32)
	for _, k := range keys {
		if k.cloud.words != 0 {
			next := (t.end + align - 1) / align * align
			size := 4 * uint64(k.cloud.words)
			if next+size <= limit {
				t.jobs = append(t.jobs, rayTile{k.cloud, next})
				t.end = next + size
				putU32(data[4*(headers[k]+7):], uint32(next/4))
			}
			continue
		}
		if k.filmTile != nil {
			at := headers[k] + 12 + 3
			if k.glass != nil {
				at += uint32(len(k.glass.words))
			}
			if k.spectrum != nil {
				at += 16 * uint32(len(k.spectrum.curves))
			}
			offset := films[k.filmTile]
			if offset == 0 {
				next := (t.end + align - 1) / align * align
				if next+rayTileBytes <= limit {
					t.films = append(t.films, filmTileJob{k.filmTile, next})
					t.end = next + rayTileBytes
					offset = uint32(next / 4)
					films[k.filmTile] = offset
				}
			}
			putU32(data[4*at:], offset)
		}
		for channel, id := range k.maps {
			if id == 0 || binary.LittleEndian.Uint32(data[4*(int(headers[k])+7+channel):]) != 0 {
				continue
			}
			source := raySource{texture: id}
			if channel == 0 {
				source.root = k.root
			}
			offset, ok := seen[source]
			if !ok {
				next := (t.end + align - 1) / align * align
				if next+rayTileBytes > limit {
					continue
				}
				t.jobs = append(t.jobs, rayTile{source, next})
				t.end = next + rayTileBytes
				offset = uint32(next / 4)
				seen[source] = offset
			}
			putU32(data[4*(int(headers[k])+7+channel):], offset)
		}
	}
}

// Leave jobs pending until submission succeeds. A discarded frame can then
// reconstruct all the tiles even when the material table itself was reused.
func (t *rayTiles) encode(r *Renderer, buffer gfx.BufferID) error {
	if err := t.encodeFilms(r, buffer); err != nil {
		return err
	}
	return t.encodeJobs(r, buffer, t.jobs)
}

func (t *rayTiles) encodeJobs(r *Renderer, buffer gfx.BufferID, jobs []rayTile) error {
	if len(jobs) == 0 {
		return nil
	}
	if t.layout == 0 {
		desc := layoutRayTextureCompute()
		layout, err := r.dev.CreateBindGroupLayout(&desc)
		if err != nil {
			return err
		}
		t.layout = layout
	}
	if t.pipe == 0 {
		if err := r.computePipelines("ray_texture_compute.wgsl", "rt.texture", []gfx.BindGroupLayoutID{t.layout}, map[string]*gfx.PipelineID{"cs_tile": &t.pipe}); err != nil {
			return err
		}
	}
	for _, job := range jobs {
		if job.source.words != 0 && t.words == 0 {
			if err := r.computePipelines("ray_texture_compute.wgsl", "rt.texture", []gfx.BindGroupLayoutID{t.layout}, map[string]*gfx.PipelineID{"cs_words": &t.words}); err != nil {
				return err
			}
		}
	}
	r.cmds.BeginCompute()
	for _, job := range jobs {
		params := job.source.root
		if params == 0 {
			params = r.defMat.uniform
		}
		b := rayTextureComputeBindings{SourceMap: job.source.texture, TileMaterial: params, SourceSampler: r.shared.matSampler, Tile: buffer}
		entries := b.entries()
		entries[2].Offset, entries[2].Size = job.offset, rayTileBytes
		pipe, x, y := t.pipe, uint32(16), uint32(16)
		if n := job.source.words; n > 0 {
			entries[2].Size = uint64(n) * 4
			groups := (n + 63) / 64
			pipe, x = t.words, min(groups, 1024)
			y = (groups + x - 1) / x
		}
		group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "rt.texture", Layout: t.layout, Entries: entries})
		if err != nil {
			return err
		}
		r.Defer(group.Resource())
		r.cmds.SetPipeline(pipe)
		r.cmds.SetBindGroup(0, group)
		r.cmds.Dispatch(x, y, 1)
	}
	r.cmds.EndPass()
	return nil
}
