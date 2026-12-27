package render

import (
	"fmt"
	"strings"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// One film tile per material. The expressions come from the same validated
// graph as the raster shader. Only nodes reachable from the coating are
// needed. View-dependent inputs and mixed UV sets keep the uniform film.
type rayFilm struct {
	code   string
	maps   filmTileComputeBindings
	second bool
	pipe   gfx.PipelineID
}

func newRayFilm(s *gfx.SurfaceGraph, maps materialBindings, uv1 uint32, values [3]float32) *rayFilm {
	if s == nil || s.Triplanar || s.Parallax > 0 || s.Stochastic {
		return nil
	}
	strength, thickness := s.Outputs["film"], s.Outputs["film_thickness"]
	if strength == 0 && thickness == 0 {
		return nil
	}
	var used [129]bool
	used[strength], used[thickness] = true, true
	var sets uint32
	for i := len(s.Nodes); i > 0; i-- {
		if !used[i] {
			continue
		}
		node := s.Nodes[i-1]
		for _, input := range node.Inputs {
			used[input] = true
		}
		var channel uint32
		switch node.Op {
		case "u", "v":
			sets |= 1
		case "base_r", "base_g", "base_b":
			channel = 1
		case "height", "roughness_map", "metallic_map":
			channel = 2
		case "normal_x", "normal_y":
			channel = 4
		case "mask_g", "mask_b", "mask_a", "ao":
			channel = 8
		}
		if channel != 0 {
			if uv1&channel == 0 {
				sets |= 1
			} else {
				sets |= 2
			}
		}
	}
	if sets == 3 {
		return nil
	}
	leaves := map[string]string{"u": "st.x", "v": "st.y", "base_r": "base.r", "base_g": "base.g", "base_b": "base.b",
		"height": "mr.r", "roughness_map": "mr.g", "metallic_map": "mr.b", "normal_x": "normal.r", "normal_y": "normal.g",
		"ao": "occ.r", "mask_g": "occ.g", "mask_b": "occ.b", "mask_a": "occ.a"}
	expr, err := surfaceExpressions(s, leaves, &used)
	if err != nil {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "let st = uv * %s;\n", wgslFloat(orOne(s.UVScale)))
	for i, name := range []string{"color", "metal", "normal", "mask"} {
		local := []string{"base", "mr", "normal", "occ"}[i]
		if !strings.Contains(expr, local+".") {
			continue
		}
		fmt.Fprintf(&b, "let %s = textureSampleLevel(film_%s,film_sampler,st,max(0.0,log2(f32(max(textureDimensions(film_%s,0).x,textureDimensions(film_%s,0).y))*%s/128.0)));\n", local, name, name, name, wgslFloat(orOne(s.UVScale)))
	}
	b.WriteString(expr)
	output := func(id int, fallback float32) string {
		if id != 0 {
			return fmt.Sprintf("px%d", id)
		}
		return wgslFloat(fallback)
	}
	fmt.Fprintf(&b, "film=vec2<f32>(%s,%s);", output(strength, orOne(values[0])), output(thickness, values[2]))
	return &rayFilm{code: b.String(), second: sets == 2, maps: filmTileComputeBindings{FilmSampler: maps.MaterialSampler, FilmColor: maps.BaseColorTex, FilmMetal: maps.MetalRoughTex, FilmNormal: maps.NormalTex, FilmMask: maps.OcclusionTex}}
}

type filmTileJob struct {
	material *rayFilm
	offset   uint64
}

func (t *rayTiles) encodeFilms(r *Renderer, buffer gfx.BufferID) error {
	if len(t.films) == 0 {
		return nil
	}
	if t.filmLayout == 0 {
		d := layoutFilmTileCompute()
		layout, err := r.dev.CreateBindGroupLayout(&d)
		if err != nil {
			return err
		}
		t.filmLayout = layout
	}
	for _, job := range t.films {
		f := job.material
		if f.pipe == 0 {
			const name = "film_tile_compute.wgsl"
			text, _ := builtinFile(name)
			src, err := expand(name, text, nil)
			if err != nil {
				return err
			}
			sh, err := r.dev.CreateShader(&gfx.ShaderDesc{Label: "rt.film", WGSL: strings.Replace(src.text, "// @film_graph", f.code, 1)})
			if err != nil {
				return err
			}
			f.pipe, err = r.dev.CreateComputePipeline(&gfx.ComputePipelineDesc{Label: "rt.film", Shader: sh, Entry: "cs_film_tile", BindGroupLayouts: []gfx.BindGroupLayoutID{t.filmLayout}})
			r.Defer(sh.Resource())
			if err != nil {
				return err
			}
		}
		b := f.maps
		b.FilmTile = buffer
		entries := b.entries()
		entries[0].Offset, entries[0].Size = job.offset, rayTileBytes
		group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "rt.film", Layout: t.filmLayout, Entries: entries})
		if err != nil {
			return err
		}
		r.Defer(group.Resource())
		r.cmds.BeginCompute()
		r.cmds.SetPipeline(f.pipe)
		r.cmds.SetBindGroup(0, group)
		r.cmds.Dispatch(16, 16, 1)
		r.cmds.EndPass()
	}
	return nil
}
