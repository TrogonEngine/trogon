package render

import (
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Only volumetric scenes pay for the two additional storage bindings.
type volumeRays struct {
	layout gfx.BindGroupLayoutID
	group  gfx.BindGroupID
	pool   gfx.BufferID
	pipes  [4]gfx.PipelineID // reflections, reference, each with software or native traversal
}

func (v *volumeRays) free(r *Renderer) {
	for _, p := range v.pipes {
		r.Defer(p.Resource())
	}
	r.Defer(v.group.Resource())
	r.Defer(v.layout.Resource())
	*v = volumeRays{}
}

func (r *Renderer) volumePipeline(reference bool) (gfx.PipelineID, error) {
	s := &r.plumes
	v := &s.rays
	if r.limits.MaxStorageBuffersPerShaderStage < 10 {
		return 0, fmt.Errorf("render: volume rays require ten storage bindings: %w", gfx.ErrUnsupported)
	}
	if v.layout == 0 {
		desc := layoutRayVolumeCompute()
		var err error
		if v.layout, err = r.dev.CreateBindGroupLayout(&desc); err != nil {
			return 0, err
		}
	}
	if v.pool != s.pool || v.group == 0 {
		bind := rayVolumeComputeBindings{Plumes: s.uniform, PlumePool: s.pool, PlumeLight: s.light}
		group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "rays.volumes", Layout: v.layout, Entries: bind.entries()})
		if err != nil {
			return 0, err
		}
		r.Defer(v.group.Resource())
		v.group, v.pool = group, s.pool
	}
	file, entry, index := "rt.wgsl", "cs_trace", 0
	if reference {
		file, entry, index = "reference.wgsl", "cs_reference", 2
	}
	native := r.rt.native.active
	layouts := []gfx.BindGroupLayoutID{r.lay.frame, r.lay.rtCompute, v.layout}
	if native {
		index++
		layouts = append(layouts, r.rt.native.layout)
	}
	if v.pipes[index] != 0 {
		return v.pipes[index], nil
	}
	text, _ := builtinFile(file)
	src, err := expand(file, text, nil)
	if err != nil {
		return 0, err
	}
	code, err := volumeRaySource(src.text, reference, native)
	if err != nil {
		return 0, err
	}
	desc := gfx.ShaderDesc{Label: file + ".volumes", WGSL: code}
	sh, err := r.dev.CreateShader(&desc)
	if err != nil {
		return 0, src.locate(err)
	}
	defer r.Defer(sh.Resource())
	id, err := r.dev.CreateComputePipeline(&gfx.ComputePipelineDesc{Label: desc.Label, Shader: sh, Entry: entry, BindGroupLayouts: layouts})
	if err == nil {
		v.pipes[index] = id
	}
	return id, err
}

func volumeRaySource(src string, reference, native bool) (string, error) {
	code, err := preprocess(src, func(name string) bool {
		return reference && name == "REFERENCE_DEEP" || name == "RAY_VOLUMES" || name == lightSwitch || native && name == "NATIVE_RAYS"
	})
	if err != nil {
		return "", err
	}
	if native {
		// Volumes occupy group 2, moving the acceleration structure to group 3.
		code = "enable wgpu_ray_query;\n@group(3) @binding(0) var ray_scene: acceleration_structure;\n" + code
	}
	return code, nil
}

func (r *Renderer) rayExtraGroups(c *gfx.CommandList, volumes bool) {
	next := uint32(2)
	if volumes {
		c.SetBindGroup(next, r.plumes.rays.group)
		next++
	}
	if r.rt.native.active {
		c.SetBindGroup(next, r.rt.native.group)
	}
}
