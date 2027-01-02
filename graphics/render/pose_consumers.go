package render

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/lighting/dynamicgi"
)

// Motion uses two complete, fixed-offset joint ranges, including on
// the first frame, and a previous model matrix for each tracked part.
func (r *Renderer) motionPoseFits(joints, instances int) bool {
	return !r.objectMotion() || uint64(2*joints+instances)*jointStride <= r.cullLimit()
}

func (a *posePlayback) bindHistory(r *Renderer, dst gfx.BufferID) error {
	if a.history != 0 && a.historyOutput == dst {
		return nil
	}
	bindings := poseComputeBindings{PoseInput: a.input, PoseSamples: r.shared.joints, PoseOutput: dst}
	group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "pose.history", Layout: a.layout, Entries: bindings.entries()})
	if err != nil {
		return err
	}
	r.Defer(a.history.Resource())
	a.history, a.historyOutput = group, dst
	return nil
}

// The CPU tree builder needs deformed triangles. Mirror only palettes its
// mesh sources use, once per distinct set of playback controls. Other
// joints retain their last values so they cannot spuriously dirty probes.
func (a *posePlayback) giJoints(p *gfx.FramePacket, g *automaticGI) []mgl32.Mat4 {
	if len(a.giPose) != len(p.Palettes) {
		a.giPose = make([]rayClipPose, len(p.Palettes))
		a.giScratch = slices.Grow(a.giScratch[:0], len(p.Joints))[:len(p.Joints)]
	}
	for i := range p.Instances {
		in := &p.Instances[i]
		if !g.usesPose(in, len(p.Palettes)) {
			continue
		}
		pose := a.rayPose(in.Palette)
		index := in.Palette - 1
		if pose != a.giPose[index] {
			a.samplePalette(p, int(index), a.giScratch[p.Palettes[index].First:])
			a.giPose[index] = pose
			a.stats.GIJoints += p.Palettes[index].Count
		}
	}
	return a.giScratch
}

func (g *automaticGI) usesPose(in *gfx.Instance, palettes int) bool {
	m := g.src.Meshes[in.Mesh]
	return in.Palette > 0 && uint64(in.Palette) <= uint64(palettes) && m != nil && len(m.Skin) > 0 &&
		(in.Material == 0 || g.src.Materials[in.Material] != nil)
}

// Only a referenced track can invalidate the probes. Use a scene counter
// so replacing the entire playback state cannot accidentally reuse a pose.
func (a *posePlayback) giSkin(r *Renderer, p *gfx.FramePacket, g *automaticGI) (*dynamicgi.Skinning, error) {
	found, changed := false, false
	for i := range p.Instances {
		in := &p.Instances[i]
		if !g.usesPose(in, len(p.Palettes)) {
			continue
		}
		found = true
		if len(a.giGPUPose) != len(p.Palettes) {
			a.giGPUPose = make([]rayClipPose, len(p.Palettes))
		}
		pose := a.rayPose(in.Palette)
		if pose != a.giGPUPose[in.Palette-1] {
			a.giGPUPose[in.Palette-1] = pose
			changed = true
		}
	}
	if !found {
		return nil, nil
	}
	if changed {
		g.poseRevision++
	}
	skin := &dynamicgi.Skinning{Joints: a.output, Revision: g.poseRevision}
	if !r.objectMotion() {
		// GI runs first. Reuse its dispatch for raster and native rays.
		skin.Encode = func(cmd *gfx.CommandList, triangles uint32) {
			a.stats.GITriangles = triangles
			a.dispatchInto(r, cmd)
		}
		return skin, nil
	}
	// The motion pass has not saved the previous raster palette yet.
	// Evaluate a separate GPU palette so GI cannot overwrite history.
	if a.giGroup == 0 {
		buf, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "pose.gi", Size: uint64(a.stats.Joints) * jointStride, Usage: gfx.BufferStorage, Tag: gfx.MemInstance})
		if err != nil {
			return nil, err
		}
		bindings := poseComputeBindings{PoseInput: a.input, PoseSamples: a.samples, PoseOutput: buf}
		group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "pose.gi", Layout: a.layout, Entries: bindings.entries()})
		if err != nil {
			r.Defer(buf.Resource())
			return nil, err
		}
		a.giGroup, a.giOutput = group, buf
	}
	skin.Joints = a.giOutput
	skin.Encode = func(cmd *gfx.CommandList, triangles uint32) {
		a.stats.GITriangles = triangles
		a.stats.GIPoseDispatches++
		cmd.BeginCompute()
		cmd.SetPipeline(a.pipe)
		cmd.SetBindGroup(0, a.giGroup)
		cmd.Dispatch(a.poseGroups(), 1, 1)
		cmd.EndPass()
	}
	return skin, nil
}
