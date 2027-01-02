package scene3d

import (
	"errors"
	"math"
	"slices"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// glTF has no dual quaternion skinning or subdivided skeletons. Preserve each affected
// leaf as an ordinary morph animation, still in mesh-local space. Other
// skins and the original skeleton continue to use their own channels.
type bakedTrack struct {
	node  int
	times []float32
}

type deformationExport struct {
	tracks                map[*Mixer][]bakedTrack
	deltas, samples, work int
}

func (e *deformationExport) bake(o *Object, node int, mixers []*Mixer, samples *frameSequence) (*Geometry, error) {
	leaf, copies := detachSkin(o)
	var source *Mixer
	var times []float32
	for _, m := range mixers {
		for j, b := range m.targets {
			if copies[b.node] == nil {
				continue
			}
			if source != nil && source != m || len(m.clips) != 1 {
				return nil, errors.New("scene3d: deformation export needs a single USD timeline")
			}
			source = m
			tr := m.rig.Tracks[0][j]
			for _, k := range tr.Position {
				times = append(times, k.Tick)
			}
			for _, k := range tr.Rotation {
				times = append(times, k.Tick)
			}
			for _, k := range tr.Scale {
				times = append(times, k.Tick)
			}
			if b.weights {
				for _, k := range m.rig.MorphTracks[0][b.first] {
					times = append(times, k.Tick)
				}
			}
		}
	}
	if source == nil {
		return o.posed(), nil
	}

	duration := source.clips[0].Duration
	times = append(times, 0, duration)
	slices.Sort(times)
	times = slices.Compact(times)
	// Retain the original keys and fill gaps up to 48 samples/second.
	// Bound both the vertex bank and the quadratic glTF weight sampler.
	n := len(o.Geometry.vertices) / stride
	limit := min(maxStoredMorphs, (2_000_000-e.deltas)/max(n, 1))
	if len(times)-1 > limit {
		return nil, errors.New("scene3d: deformation export exceeds the morph sample budget")
	}
	steps := min(int(math.Ceil(float64(duration)*48)), limit-len(times)+2)
	for k := 1; k < steps; k++ {
		times = append(times, duration*float32(k)/float32(steps))
	}
	slices.Sort(times)
	times = slices.Compact(times)
	count := len(times) - 1
	e.deltas += count * n
	e.samples += count * len(times)
	e.work += len(times) * (len(source.targets) + len(source.rig.Morphs))
	if e.samples > 2_000_000 || e.work > 16_000_000 {
		return nil, errors.New("scene3d: excessive deformation export work")
	}

	m := *source
	m.layers = nil
	m.targets = slices.Clone(source.targets)
	var unused Object
	for j, b := range m.targets {
		dst := copies[b.node]
		if dst == nil {
			dst = &unused
		}
		m.targets[j].node = dst
	}
	m.active = playback{pose: m.rig.NewPose(), weights: m.rig.NewMorphs(), scratch: make([]float32, len(source.active.scratch))}
	m.Seek(0)
	base := leaf.posed()
	if count == 0 {
		return base, nil
	}
	if e.tracks == nil {
		e.tracks = make(map[*Mixer][]bakedTrack)
	}
	e.tracks[source] = append(e.tracks[source], bakedTrack{node, times})
	samples.prepare(base, leaf, times[1:], func(time float32) { m.Seek(time) })
	return base, nil
}

// Copy only the paths needed for skinning. Sampling the exported
// clip must not seek live playback or overwrite shared shape weights.
func detachSkin(o *Object) (*Object, map[*Object]*Object) {
	copies := map[*Object]*Object{}
	var branch func(*Object) *Object
	branch = func(src *Object) *Object {
		if src == nil || copies[src] != nil {
			return copies[src]
		}
		dst := *src
		copies[src] = &dst
		dst.parent = branch(src.parent)
		dst.Weights = slices.Clone(src.Weights)
		return &dst
	}
	leaf := branch(o)
	if o.skin == nil {
		if leaf.parent != nil {
			leaf.Weights = leaf.parent.Weights
		}
		return leaf, copies
	}
	sk := *o.skin
	leaf.skin = &sk
	if sk.dual != nil {
		dual := *sk.dual
		sk.dual = &dual
		dual.root = branch(dual.root)
	}
	sk.mesh = branch(sk.mesh)
	leaf.Weights = sk.mesh.Weights
	sk.joints = make([]*Object, len(o.skin.joints))
	for j, joint := range o.skin.joints {
		sk.joints[j] = branch(joint)
	}
	return leaf, copies
}

// Keep one sampled pose and one set of deltas in memory. The first
// pose is exported as the base mesh before the sequence is evaluated.
type frameSequence struct {
	leaf  *Object
	times []float32
	seek  func(float32)
}

func (s *frameSequence) prepare(base *Geometry, leaf *Object, times []float32, seek func(float32)) {
	if leaf.Geometry.morphBasis != nil {
		base.authoredTangents = true
	}
	*s = frameSequence{leaf, times, seek}
}

func (s *frameSequence) write(doc *gltf.Document, prim *gltf.Primitive, base *Geometry) {
	n := base.VertexCount()
	var layout attributeMorph
	for _, a := range s.leaf.Geometry.attributes {
		for set, v := range a.uv {
			if v != nil {
				layout.uv[set] = v
			}
		}
		if a.color != nil {
			layout.color = a.color
		}
	}
	mt := gfx.MorphTarget{Position: make([][3]float32, n), Normal: make([][3]float32, n)}
	components := 6
	if base.authoredTangents {
		mt.Tangent = make([][3]float32, n)
		components += 3
	}
	var attr attributeMorph
	for set, v := range layout.uv {
		if v != nil {
			attr.uv[set] = make([][2]float32, n)
			components += 2
		}
	}
	if layout.color != nil {
		attr.color = make([][4]float32, n)
		components += 4
	}
	// Reserve all planes plus the sampler keys and weights. Leave room
	// for small static parts that follow the animation in the same GLB.
	count := len(s.times)
	buf := doc.Buffers[len(doc.Buffers)-1]
	size := 4 * (components*n*count + (count+1)*(count+1))
	buf.Data = slices.Grow(buf.Data, size+min(size/16, 64<<10))
	var vertices []float32
	for _, time := range s.times {
		s.seek(time)
		frame := s.leaf.poseInto(vertices)
		vertices = frame.vertices
		for i := range n {
			a, b := base.vertices[i*stride:], frame.vertices[i*stride:]
			mt.Position[i] = Vec3(b[:3]).Sub(Vec3(a[:3]))
			mt.Normal[i] = Vec3(b[3:6]).Sub(Vec3(a[3:6]))
			if mt.Tangent != nil {
				mt.Tangent[i] = Vec3(b[8:11]).Sub(Vec3(a[8:11]))
			}
			if attr.uv[0] != nil {
				attr.uv[0][i] = Vec2(b[6:8]).Sub(Vec2(a[6:8]))
			}
			if attr.uv[1] != nil {
				attr.uv[1][i] = frame.uv1[i].Sub(base.uv1[i])
			}
			if attr.color != nil {
				attr.color[i] = Vec4(frame.colors[i]).Sub(Vec4(base.colors[i]))
			}
		}
		writeMorph(doc, prim, mt, &attr)
	}
}
