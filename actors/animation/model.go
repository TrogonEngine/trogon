package anim

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func quaternion(q [4]float32) mgl32.Quat { return mgl32.Quat{V: mgl32.Vec3{q[0], q[1], q[2]}, W: q[3]} }

// NoSkin is the binding of a model without a skin, whose nodes and morph
// targets clips may still move.
const NoSkin = -1

// FromModel keeps intermediate (non-joint) nodes in the hierarchy. Palette
// indices need not follow tree order. GatherPalette restores their order.
func FromModel(m *assets.Model, binding int) (*Rig, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	if binding < NoSkin || binding >= len(m.Bindings) {
		return nil, fmt.Errorf("missing skin binding %d", binding)
	}
	if len(m.Animations) == 0 || len(m.Nodes) > 0 && len(m.Animations) > (1<<20)/len(m.Nodes) {
		return nil, fmt.Errorf("missing or excessive animation tracks")
	}
	r := new(Rig)
	first := make([]int, len(m.Nodes)) // of each node's morphs
	for i, n := range m.Nodes {
		first[i] = len(r.Morphs)
		for _, t := range n.Morphs {
			r.Morphs = append(r.Morphs, Morph{Joint: i, Name: t.Name, Weight: t.Weight})
		}
		r.Joints = append(r.Joints, Joint{Parent: int(n.Parent), Bind: Local{Position: n.Translation, Scale: n.Scale, Rotation: quaternion(n.Rotation)}, InverseBind: mgl32.Ident4()})
	}
	if binding != NoSkin {
		b := m.Bindings[binding]
		for j, node := range b.Joints {
			r.Joints[node].InverseBind = b.InverseBind[j]
		}
	}
	for _, clip := range m.Animations {
		r.Clips = append(r.Clips, Clip{Name: clip.Name, Duration: clip.Duration})
		tracks := make([]Track, len(r.Joints))
		for _, channel := range clip.Channels {
			tr := &tracks[channel.Node]
			for _, key := range channel.Keys {
				v := key.Value
				k := Key[mgl32.Vec3]{Tick: key.Tick, Step: channel.Step, Value: mgl32.Vec3{v[0], v[1], v[2]}}
				switch channel.Path {
				case assets.Translation:
					tr.Position = append(tr.Position, k)
				case assets.Scale:
					tr.Scale = append(tr.Scale, k)
				case assets.Rotation:
					tr.Rotation = append(tr.Rotation, Key[mgl32.Quat]{Tick: key.Tick, Step: channel.Step, Value: quaternion(v)})
				}
			}
		}
		r.Tracks = append(r.Tracks, tracks)
		var morphs [][]Key[float32]
		if len(clip.Morphs) > 0 {
			morphs = make([][]Key[float32], len(r.Morphs))
		}
		for _, t := range clip.Morphs {
			keys := make([]Key[float32], len(t.Keys))
			for i, k := range t.Keys {
				keys[i] = Key[float32]{Tick: k.Tick, Step: t.Step, Value: k.Weight}
			}
			morphs[first[t.Node]+int(t.Target)] = keys
		}
		r.MorphTracks = append(r.MorphTracks, morphs)
	}
	return r, r.Validate()
}

// GatherPalette reorders the skin matrices from [Rig.Pose] into mesh
// influence order. Use a separate dst with one entry per binding joint.
func GatherPalette(binding *assets.Binding, skin, dst []mgl32.Mat4) {
	for j, node := range binding.Joints {
		dst[j] = skin[node]
	}
}
