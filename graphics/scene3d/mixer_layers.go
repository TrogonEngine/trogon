package scene3d

import (
	"slices"

	"github.com/qmuntal/gltf"
	anim "github.com/trogonengine/trogon/actors/animation"
)

// AnimationLayer samples one clip over the base transition. Layers share
// the mixer's play/pause, speed and loop settings, with their own clocks.
type AnimationLayer struct {
	Clip         int
	Time, Weight float32
	Additive     bool
}

type mixerLayer struct {
	AnimationLayer
	channels []channelMask
}

type channelMask uint8

const (
	moveChannel channelMask = 1 << iota
	rotateChannel
	scaleChannel
	morphChannel
)

// Layers returns a snapshot in evaluation order.
func (m *Mixer) Layers() []AnimationLayer {
	layers := make([]AnimationLayer, len(m.layers))
	for i := range layers {
		layers[i] = m.layers[i].AnimationLayer
	}
	return layers
}

// SetLayer adds or updates a clip. Only animated channels participate.
// Normal layers interpolate towards the sampled value. Additive layers
// apply the difference from the bind pose. Zero weight removes the layer.
func (m *Mixer) SetLayer(clip int, weight float32, additive bool) bool {
	if clip < 0 || clip >= len(m.clips) || !finite(weight) || weight < 0 || weight > 1 {
		return false
	}
	for i := range m.layers {
		if m.layers[i].Clip != clip {
			continue
		}
		if weight == 0 {
			m.layers = slices.Delete(m.layers, i, i+1)
		} else {
			m.layers[i].Weight, m.layers[i].Additive = weight, additive
		}
		m.apply()
		return true
	}
	if weight == 0 {
		return true
	}
	if m.overlay.pose == nil {
		m.overlay = playback{pose: m.rig.NewPose(), weights: m.rig.NewMorphs(), scratch: make([]float32, len(m.active.scratch))}
		m.reference = m.rig.NewPose()
	}
	layer := mixerLayer{AnimationLayer: AnimationLayer{Clip: clip, Weight: weight, Additive: additive, Time: min(m.Time(), m.clips[clip].Duration)}, channels: make([]channelMask, len(m.targets))}
	for j, tr := range m.rig.Tracks[clip] {
		if len(tr.Position) > 0 {
			layer.channels[j] |= moveChannel
		}
		if len(tr.Scale) > 0 {
			layer.channels[j] |= scaleChannel
		}
		if len(tr.Rotation) > 0 {
			layer.channels[j] |= rotateChannel
		}
		if b := m.targets[j]; b.count > 0 && len(m.rig.MorphTracks[clip][b.first]) > 0 {
			layer.channels[j] |= morphChannel
		}
	}
	for _, c := range m.curves[clip] {
		switch c.path {
		case gltf.TRSTranslation:
			layer.channels[c.target] |= moveChannel
		case gltf.TRSScale:
			layer.channels[c.target] |= scaleChannel
		case gltf.TRSRotation:
			layer.channels[c.target] |= rotateChannel
		case gltf.TRSWeights:
			layer.channels[c.target] |= morphChannel
		}
	}
	m.layers = append(m.layers, layer)
	m.apply()
	return true
}

// ClearLayers restores the base pose without restarting a transition.
func (m *Mixer) ClearLayers() {
	m.layers = nil
	m.apply()
}

func (m *Mixer) seekLayers(seconds float32) {
	for i, l := range m.layers {
		m.layers[i].Time = min(max(seconds, 0), m.clips[l.Clip].Duration)
	}
}

// Write overlays only to the target objects. The outgoing pose must
// remain a clean base when a second crossfade interrupts the first.
func (m *Mixer) applyLayers() {
	p := &m.overlay
	for _, l := range m.layers {
		p.index, p.time = l.Clip, l.Time
		m.sample(p)
		if l.Additive {
			p.pose.Difference(p.pose, m.reference)
		}
		for j, mask := range l.channels {
			if mask == 0 {
				continue
			}
			b := m.targets[j]
			o := b.node
			dst := [1]anim.Local{{Position: o.Position, Rotation: o.Rotation, Scale: o.Scale}}
			pose := anim.Pose(dst[:])
			if l.Additive {
				pose.Add(p.pose[j:j+1], l.Weight, nil)
			} else {
				pose.Blend(p.pose[j:j+1], l.Weight, nil)
			}
			if mask&moveChannel != 0 {
				o.Position = dst[0].Position
			}
			if mask&rotateChannel != 0 {
				o.Rotation = dst[0].Rotation
			}
			if mask&scaleChannel != 0 {
				o.Scale = dst[0].Scale
			}
			if mask&morphChannel != 0 {
				for k := range b.count {
					base := o.Weights[k]
					if l.Additive {
						base = m.rig.Morphs[b.first+k].Weight
					}
					o.Weights[k] += (p.weights[b.first+k] - base) * l.Weight
				}
			}
		}
	}
}
