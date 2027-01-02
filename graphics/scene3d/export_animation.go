package scene3d

import (
	"errors"
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func (g *Geometry) writeDeformation(doc *gltf.Document, prim *gltf.Primitive) {
	if len(g.influences) > 0 {
		joints := make([][4]uint16, len(g.influences))
		weights := make([][4]float32, len(g.influences))
		for i, v := range g.influences {
			joints[i], weights[i] = v.Joints, v.Weights
		}
		prim.Attributes["JOINTS_0"] = modeler.WriteJoints(doc, joints)
		prim.Attributes["WEIGHTS_0"] = modeler.WriteWeights(doc, weights)
	}
	for k, mt := range g.morphs {
		var extra *attributeMorph
		if g.attributes != nil {
			extra = &g.attributes[k]
		}
		writeMorph(doc, prim, mt, extra)
	}
}

// The modeler copies each plane into the document before returning.
func writeMorph(doc *gltf.Document, prim *gltf.Primitive, mt gfx.MorphTarget, extra *attributeMorph) {
	attrs := gltf.PrimitiveAttributes{}
	if len(mt.Position) > 0 {
		attrs["POSITION"] = modeler.WritePosition(doc, mt.Position)
	}
	if len(mt.Normal) > 0 {
		attrs["NORMAL"] = modeler.WriteAccessor(doc, gltf.TargetArrayBuffer, mt.Normal)
	}
	if len(mt.Tangent) > 0 {
		attrs["TANGENT"] = modeler.WriteAccessor(doc, gltf.TargetArrayBuffer, mt.Tangent)
	}
	if extra != nil {
		extra.write(doc, attrs)
	}
	prim.Targets = append(prim.Targets, attrs)
}

func (s *skin) writeGLB(doc *gltf.Document, nodes map[*Object]int) error {
	sk := &gltf.Skin{}
	matrices := make([][4][4]float32, len(s.joints))
	for i, joint := range s.joints {
		id, ok := nodes[joint]
		if !ok {
			return fmt.Errorf("scene3d: joint %q is outside the visible export", joint.Name)
		}
		sk.Joints = append(sk.Joints, id)
		for row := range 4 {
			matrices[i][row] = s.inverse[i].Row(row)
		}
	}
	// Inverse bind matrices are skin data. WriteInverseBindMatrices
	// tags its buffer view as a vertex attribute (ARRAY_BUFFER).
	sk.InverseBindMatrices = gltf.Index(modeler.WriteAccessor(doc, gltf.TargetNone, matrices))
	doc.Skins = append(doc.Skins, sk)
	return nil
}

// Each imported primitive becomes a mesh node. A single weights track can
// therefore have several destinations sharing the same exported sampler.
func (m *Mixer) writeGLB(doc *gltf.Document, nodes map[*Object]int, morphNodes map[*float32][]int, baked []bakedTrack) error {
	weights := make([][]int, len(m.targets))
	for j, b := range m.targets {
		index, ok := nodes[b.node]
		if !ok {
			continue
		}
		if b.weights && len(b.node.Weights) == b.count {
			weights[j] = morphNodes[&b.node.Weights[0]]
			for _, id := range weights[j] {
				for k := range b.count {
					doc.Nodes[id].Weights[k] = float64(m.rig.Morphs[b.first+k].Weight)
				}
			}
		}
		if !b.position && !b.rotation && !b.scale {
			continue
		}
		if b.node.matrix != mgl32.Ident4() {
			return errors.New("scene3d: animation requires a TRS node")
		}
		// A channel absent from one clip must use the original rest
		// transform, even if a different clip was playing at save time.
		n, bind := doc.Nodes[index], m.rig.Joints[j].Bind
		p, q, s := b.node.Position, b.node.Rotation, b.node.Scale
		if b.position {
			p = bind.Position
		}
		if b.rotation {
			q = bind.Rotation
		}
		if b.scale {
			s = bind.Scale
		}
		writeTRS(n, p, q, s)
	}
	for i, clip := range m.clips {
		a := &gltf.Animation{Name: clip.Name}
		channel := func(j int, path gltf.TRSProperty, mode gltf.Interpolation, times []float32, data any) {
			id, ok := nodes[m.targets[j].node]
			if !ok {
				return
			}
			dest := []int{id}
			if path == gltf.TRSWeights {
				dest = weights[j]
			}
			emitAnimation(doc, a, dest, path, mode, times, data)
		}
		for _, track := range baked {
			width := len(track.times) - 1
			values := make([]float32, len(track.times)*width)
			for k := range width {
				values[(k+1)*width+k] = 1
			}
			emitAnimation(doc, a, []int{track.node}, gltf.TRSWeights, gltf.InterpolationLinear, track.times, values)
		}
		for j, track := range m.rig.Tracks[i] {
			vector := func(path gltf.TRSProperty, keys []anim.Key[Vec3]) {
				if len(keys) == 0 {
					return
				}
				times, mode := keyTimes(keys)
				v := make([][3]float32, len(keys))
				for k, key := range keys {
					v[k] = key.Value
				}
				channel(j, path, mode, times, v)
			}
			vector(gltf.TRSTranslation, track.Position)
			vector(gltf.TRSScale, track.Scale)
			if keys := track.Rotation; len(keys) > 0 {
				times, mode := keyTimes(keys)
				v := make([][4]float32, len(keys))
				for k, key := range keys {
					v[k] = key.Value.V.Vec4(key.Value.W)
				}
				channel(j, gltf.TRSRotation, mode, times, v)
			}
			b := m.targets[j]
			if b.count > 0 && len(m.rig.MorphTracks[i][b.first]) > 0 {
				tracks := m.rig.MorphTracks[i][b.first : b.first+b.count]
				times, mode := keyTimes(tracks[0])
				v := make([]float32, len(times)*b.count)
				for w, keys := range tracks {
					for k, key := range keys {
						v[k*b.count+w] = key.Value
					}
				}
				channel(j, gltf.TRSWeights, mode, times, v)
			}
		}
		for _, c := range m.curves[i] {
			// Keep the original incoming and outgoing tangents.
			var data any = c.data
			switch c.path {
			case gltf.TRSTranslation, gltf.TRSScale:
				v := make([][3]float32, len(c.data)/3)
				for k := range v {
					v[k] = [3]float32(c.data[k*3:])
				}
				data = v
			case gltf.TRSRotation:
				v := make([][4]float32, len(c.data)/4)
				for k := range v {
					v[k] = [4]float32(c.data[k*4:])
				}
				data = v
			}
			channel(c.target, c.path, gltf.InterpolationCubicSpline, c.times, data)
		}
		if len(a.Channels) > 0 {
			doc.Animations = append(doc.Animations, a)
		}
	}
	return nil
}

func writeTRS(n *gltf.Node, p Vec3, q mgl32.Quat, s Vec3) {
	n.Matrix = [16]float64{}
	for i := range 3 {
		n.Translation[i], n.Rotation[i], n.Scale[i] = float64(p[i]), float64(q.V[i]), float64(s[i])
	}
	n.Rotation[3] = float64(q.W)
}

func keyTimes[T any](keys []anim.Key[T]) ([]float32, gltf.Interpolation) {
	mode := gltf.InterpolationLinear
	if keys[0].Step {
		mode = gltf.InterpolationStep
	}
	t := make([]float32, len(keys))
	for i, key := range keys {
		t[i] = key.Tick
	}
	return t, mode
}

func emitAnimation(doc *gltf.Document, a *gltf.Animation, dest []int, path gltf.TRSProperty, mode gltf.Interpolation, times []float32, data any) {
	if len(dest) == 0 {
		return
	}
	input := modeler.WriteAccessor(doc, gltf.TargetNone, times)
	doc.Accessors[input].Min = []float64{float64(times[0])}
	doc.Accessors[input].Max = []float64{float64(times[len(times)-1])}
	output := modeler.WriteAccessor(doc, gltf.TargetNone, data)
	for _, target := range dest {
		a.Channels = append(a.Channels, &gltf.AnimationChannel{
			Sampler: len(a.Samplers), Target: gltf.AnimationChannelTarget{Node: gltf.Index(target), Path: path},
		})
	}
	a.Samplers = append(a.Samplers, &gltf.AnimationSampler{Input: input, Output: output, Interpolation: mode})
}
