package render

import (
	"encoding/binary"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A ray hit can sample any scene material, independent of the current
// draw's bindings. Each distinct uploaded texture gets one filtered tile
// in the existing ray storage buffer, after the immutable UV and alpha data.
const rayTileBytes = 128 * 128 * 4

type raySource struct {
	texture  gfx.TextureID
	root     gfx.BufferID // of a paged map, supplies immutable root dimensions
	words    uint32       // packed Gaussian PLY, copied losslessly
	revision uint64       // a streaming pool can reuse the same texture
}
type rayTile struct {
	source raySource
	offset uint64
	group  gfx.BindGroupID // zero: made for one use
}

// rayLiveTile is the tile of a texture whose picture changes in place.
type rayLiveTile struct {
	rayTile
	revision uint64
}

type rayTiles struct {
	films      []filmTileJob
	graphs     []liveGraph
	filmLayout gfx.BindGroupLayoutID
	layout     gfx.BindGroupLayoutID
	pipe       gfx.PipelineID
	words      gfx.PipelineID
	jobs       []rayTile
	live       []rayLiveTile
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
				t.jobs = append(t.jobs, rayTile{source: k.cloud, offset: next})
				t.end = next + size
				putU32(data[4*(headers[k]+7):], uint32(next/4))
			}
			continue
		}
		if tile := k.opacityTile; tile != nil {
			offset := films[tile]
			if offset == 0 {
				next := (t.end + align - 1) / align * align
				if next+rayTileBytes/4 <= limit {
					t.films = append(t.films, filmTileJob{tile, next})
					t.end = next + rayTileBytes/4
					offset = uint32(next / 4)
					films[tile] = offset
				}
			}
			if offset != 0 {
				at := 4 * (headers[k] + 2)
				putU32(data[at:], offset)
				putU32(data[at+4:], 128)
				putU32(data[at+8:], 128)
			}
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
			if channel == 0 || k.detail && (channel == 2 || channel == 3) {
				source.root = k.root
			}
			offset, ok := seen[source]
			if !ok {
				next := (t.end + align - 1) / align * align
				if next+rayTileBytes > limit {
					continue
				}
				t.jobs = append(t.jobs, rayTile{source: source, offset: next})
				t.end = next + rayTileBytes
				offset = uint32(next / 4)
				seen[source] = offset
			}
			putU32(data[4*(int(headers[k])+7+channel):], offset)
		}
	}
}

// follow lists the packed tiles that show live textures. Their groups last
// until the next packing, because a video needs them in each frame.
func (t *rayTiles) follow(r *Renderer, buffer gfx.BufferID) (err error) {
	t.unfollow(r)
	for _, job := range t.films {
		if rev, live := job.material.revisions(r); live {
			t.graphs = append(t.graphs, liveGraph{job: job, revisions: rev})
		}
	}
	for i := range t.jobs {
		job := &t.jobs[i]
		live := r.live.list[job.source.texture]
		if live == nil {
			continue
		}
		if job.group, err = t.group(r, buffer, *job); err != nil {
			return err
		}
		t.live = append(t.live, rayLiveTile{*job, live.revision})
	}
	return nil
}

func (t *rayTiles) unfollow(r *Renderer) {
	for _, tile := range t.live {
		r.Defer(tile.group.Resource())
	}
	t.live = t.live[:0]
	clear(t.graphs)
	t.graphs = t.graphs[:0]
}

// refresh queues the live tiles that show an older picture and returns them.
func (t *rayTiles) refresh(r *Renderer) []rayTile {
	n := 0
	for i := range t.live {
		tile := &t.live[i]
		live := r.live.list[tile.source.texture]
		if live == nil || live.revision == tile.revision {
			continue
		}
		tile.revision = live.revision
		// A discarded frame leaves its job behind.
		if k := slices.Index(t.jobs, tile.rayTile); k >= 0 {
			t.jobs = slices.Delete(t.jobs, k, k+1)
		}
		t.jobs = append(t.jobs, tile.rayTile)
		n++
	}
	return t.jobs[len(t.jobs)-n:]
}

// Leave jobs pending until submission succeeds. A discarded frame can then
// reconstruct all the tiles even when the material table itself was reused.
func (t *rayTiles) encode(r *Renderer, buffer gfx.BufferID) error {
	t.refreshFilms(r)
	if err := t.encodeFilms(r, buffer, t.films); err != nil {
		return err
	}
	t.refresh(r)
	return t.encodeJobs(r, buffer, t.jobs)
}

func (t *rayTiles) ensureLayout(r *Renderer) (err error) {
	if t.layout == 0 {
		desc := layoutRayTextureCompute()
		t.layout, err = r.dev.CreateBindGroupLayout(&desc)
	}
	return err
}

func (t *rayTiles) group(r *Renderer, buffer gfx.BufferID, job rayTile) (gfx.BindGroupID, error) {
	if err := t.ensureLayout(r); err != nil {
		return 0, err
	}
	params := job.source.root
	if params == 0 {
		params = r.defMat.uniform
	}
	b := rayTextureComputeBindings{SourceMap: job.source.texture, TileMaterial: params, SourceSampler: r.shared.matSampler, Tile: buffer}
	entries := b.entries()
	entries[2].Offset, entries[2].Size = job.offset, rayTileBytes
	if job.source.words > 0 {
		entries[2].Size = uint64(job.source.words) * 4
	}
	return r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "rt.texture", Layout: t.layout, Entries: entries})
}

func (t *rayTiles) encodeJobs(r *Renderer, buffer gfx.BufferID, jobs []rayTile) error {
	if len(jobs) == 0 {
		return nil
	}
	if err := t.ensureLayout(r); err != nil {
		return err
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
		pipe, x, y := t.pipe, uint32(16), uint32(16)
		if n := job.source.words; n > 0 {
			groups := (n + 63) / 64
			pipe, x = t.words, min(groups, 1024)
			y = (groups + x - 1) / x
		}
		group := job.group
		if group == 0 {
			var err error
			if group, err = t.group(r, buffer, job); err != nil {
				return err
			}
			r.Defer(group.Resource())
		}
		r.cmds.SetPipeline(pipe)
		r.cmds.SetBindGroup(0, group)
		r.cmds.Dispatch(x, y, 1)
	}
	r.cmds.EndPass()
	return nil
}
