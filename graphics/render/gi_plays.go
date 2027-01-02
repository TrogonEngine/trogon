package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// bakedTargets makes a morph target of every step of a baked motion. To the
// probes a play is then a few morph weights, on the GPU and on the CPU.
func bakedTargets(m *gfx.MeshData) []gfx.MorphTarget {
	b, stride := m.Baked, m.Format.Floats()
	all := make([]uint32, b.Vertices) // every target moves every vertex
	for v := range all {
		all[v] = uint32(v)
	}
	targets := make([]gfx.MorphTarget, len(b.Data)/b.Vertices/gfx.BakedWords)
	for i := range b.Clips {
		c := &b.Clips[i]
		for step := c.First; step < c.First+c.Steps; step++ {
			offsets := make([][3]float32, b.Vertices)
			for v := range offsets {
				at, _ := b.At(i, int(step), v)
				offsets[v] = at.Sub(mgl32.Vec3(m.Vertices[v*stride:][:3]))
			}
			targets[step] = gfx.MorphTarget{Vertices: all, Position: offsets}
		}
	}
	return targets
}

// giPlays gives the instances whose mesh has a baked motion the weights of
// the steps they are between. The caller puts the packet's own instances and
// weights back. A play the raster pass refuses or leaves out has none.
func (r *Renderer) giPlays(p *gfx.FramePacket) {
	g := &r.autoGI
	given := p.Instances
	epoch, now := playEpoch(p.PlaySeconds)
	copied := false
	for i := range given {
		in := &given[i]
		if in.Play == 0 && in.Morphs.Count == 0 {
			continue
		}
		m, ok := r.meshes.Get(meshHandle(in.Mesh))
		if !ok || m.morphs == nil || m.morphs.baked == nil {
			continue
		}
		if !copied {
			g.played = append(g.played[:0], given...)
			g.weights = append(g.weights[:0], p.Morphs...)
			copied = true
		}
		first := len(g.weights)
		if mat, ok := r.material(in.Material); in.Play != 0 && uint64(in.Play) <= uint64(len(p.Plays)) &&
			(!ok || mat.lit.Shader == LitShader || r.morphs.custom[mat.lit.Shader] != 0) {
			g.weights = playWeights(g.weights, &p.Plays[in.Play-1], m.morphs.baked.clips, epoch, now)
		}
		out := &g.played[i]
		out.Play = 0 // its number may change while the motion does not
		out.Morphs = gfx.MorphRange{First: uint32(first), Count: uint32(len(g.weights) - first)}
	}
	if copied {
		p.Instances, p.Morphs = g.played, g.weights
	}
}

// playWeights adds the shares of the steps that make up a play. See
// rtVertex.baked.
func playWeights(out []gfx.MorphWeight, play *gfx.ClipPlay, clips []gfx.BakedClip, epoch float64, now float32) []gfx.MorphWeight {
	if uint64(max(play.Clip, play.Next)) >= uint64(len(clips)) || !finite(play.Blend, play.Start, play.NextStart, play.Speed, play.NextSpeed) {
		return out
	}
	blend := min(max(play.Blend, 0), 1)
	add := func(clip uint32, start, speed, share float32) {
		if share == 0 {
			return
		}
		c := &clips[clip]
		a, b, t := bakedSteps((playStart(c, start, speed, epoch)+speed*now)*c.Rate, c.Steps, c.Loop)
		out = append(out, gfx.MorphWeight{Target: c.First + a, Weight: share * (1 - t)})
		if t > 0 {
			out = append(out, gfx.MorphWeight{Target: c.First + b, Weight: share * t})
		}
	}
	add(play.Clip, play.Start, play.Speed, 1-blend)
	add(play.Next, play.NextStart, play.NextSpeed, blend)
	return out
}
