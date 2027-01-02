package scene3d

import (
	"errors"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	anim "github.com/trogonengine/trogon/actors/animation"
)

func (d *glbReader) mixer() (*Mixer, error) {
	if len(d.Animations) == 0 {
		return nil, nil
	}
	m := &Mixer{Loop: true, Speed: 1}
	indices := map[int]int{}
	r := &m.rig
	for _, clip := range d.Animations {
		if clip == nil || len(clip.Channels) == 0 {
			return nil, errors.New("empty clip")
		}
		for _, ch := range clip.Channels {
			if ch == nil || ch.Target.Node == nil {
				return nil, errors.New("missing channel target")
			}
			id := *ch.Target.Node
			if _, err := lookup(d.Nodes, id); err != nil {
				return nil, err
			}
			o := d.nodes[id]
			if _, ok := indices[id]; ok || o == nil {
				continue
			}
			j := len(m.targets)
			indices[id] = j
			m.targets = append(m.targets, binding{node: o, first: len(r.Morphs), count: len(o.Weights)})
			r.Joints = append(r.Joints, anim.Joint{Parent: -1, Bind: anim.Local{Position: o.Position, Rotation: o.Rotation, Scale: o.Scale}})
			for i, w := range o.Weights {
				r.Morphs = append(r.Morphs, anim.Morph{Joint: j, Name: fmt.Sprint(i), Weight: w})
			}
		}
	}
	if len(m.targets) == 0 {
		return nil, nil
	}
	if len(d.Animations) > 65535 || len(d.Animations) > 500000/(len(m.targets)+len(r.Morphs)) {
		return nil, errors.New("excessive clip data")
	}
	scratch := 0
	for i, clip := range d.Animations {
		info := Clip{Name: clip.Name}
		if info.Name == "" {
			info.Name = fmt.Sprintf("Clip %d", i+1)
		}
		tracks := make([]anim.Track, len(m.targets))
		morphs := make([][]anim.Key[float32], len(r.Morphs))
		var curves []spline
		type key struct {
			j    int
			path gltf.TRSProperty
		}
		seen := map[key]bool{}
		for _, ch := range clip.Channels {
			j, ok := indices[*ch.Target.Node]
			if !ok {
				continue
			}
			path := ch.Target.Path
			k := key{j, path}
			if seen[k] {
				return nil, errors.New("duplicate animation channel")
			}
			seen[k] = true
			sampler, err := lookup(clip.Samplers, ch.Sampler)
			if err != nil {
				return nil, err
			}
			b := &m.targets[j]
			components := 3
			var set func(*playback, []float32)
			switch path {
			case gltf.TRSTranslation:
				b.position = true
				set = func(p *playback, v []float32) { p.pose[j].Position = Vec3(v) }
			case gltf.TRSScale:
				b.scale = true
				set = func(p *playback, v []float32) { p.pose[j].Scale = Vec3(v) }
			case gltf.TRSRotation:
				components = 4
				b.rotation = true
				set = func(p *playback, v []float32) { p.pose[j].Rotation = quaternion(v) }
			case gltf.TRSWeights:
				for _, leaf := range b.node.children {
					if leaf.Geometry != nil && leaf.Geometry.program != nil && !leaf.Geometry.program.direct {
						return nil, errors.New("a clip and vertex graph cannot both drive the same weights")
					}
				}
				if b.count == 0 {
					return nil, errors.New("weight track on mesh without morphs")
				}
				components = b.count
				b.weights = true
				set = func(p *playback, v []float32) { copy(p.weights[b.first:], v) }
			default:
				return nil, fmt.Errorf("unsupported channel %q", path)
			}
			times, values, err := d.keyframes(sampler, components, path == gltf.TRSWeights)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", info.Name, path, err)
			}
			info.Duration = max(info.Duration, times[len(times)-1])
			cubic := sampler.Interpolation == gltf.InterpolationCubicSpline
			step := sampler.Interpolation == gltf.InterpolationStep
			if !cubic && path == gltf.TRSWeights {
				for w := range components {
					morphs[b.first+w] = make([]anim.Key[float32], 0, len(times))
				}
			}
			for k, t := range times {
				off := k * components
				if cubic {
					off = (3*k + 1) * components
				}
				v := values[off : off+components]
				if path == gltf.TRSRotation && !(mgl32.Vec4(v).LenSqr() > 1e-10 && finite(mgl32.Vec4(v).LenSqr())) {
					return nil, errors.New("invalid rotation")
				}
				if cubic {
					continue
				}
				tr := &tracks[j]
				switch path {
				case gltf.TRSTranslation:
					tr.Position = append(tr.Position, anim.Key[Vec3]{Tick: t, Step: step, Value: Vec3(v)})
				case gltf.TRSScale:
					tr.Scale = append(tr.Scale, anim.Key[Vec3]{Tick: t, Step: step, Value: Vec3(v)})
				case gltf.TRSRotation:
					tr.Rotation = append(tr.Rotation, anim.Key[mgl32.Quat]{Tick: t, Step: step, Value: quaternion(v)})
				case gltf.TRSWeights:
					for w, x := range v {
						idx := b.first + w
						morphs[idx] = append(morphs[idx], anim.Key[float32]{Tick: t, Step: step, Value: x})
					}
				}
			}
			if cubic {
				scratch = max(scratch, components)
				curves = append(curves, spline{j, path, times, values, components, set})
			}
		}
		if len(seen) == 0 {
			continue
		}
		m.clips = append(m.clips, info)
		m.curves = append(m.curves, curves)
		r.Clips = append(r.Clips, anim.Clip{Name: info.Name, Duration: uint16(max(1, math.Ceil(float64(info.Duration))))})
		r.Tracks = append(r.Tracks, tracks)
		r.MorphTracks = append(r.MorphTracks, morphs)
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	for _, p := range []*playback{&m.active, &m.previous} {
		p.pose = r.NewPose()
		p.weights = r.NewMorphs()
		p.scratch = make([]float32, scratch)
	}
	return m, nil
}

func (d *glbReader) keyframes(s *gltf.AnimationSampler, n int, weights bool) ([]float32, []float32, error) {
	in, e1 := lookup(d.Accessors, s.Input)
	out, e2 := lookup(d.Accessors, s.Output)
	if e1 != nil || e2 != nil || in.ComponentType != gltf.ComponentFloat || in.Type != gltf.AccessorScalar || out.ComponentType != gltf.ComponentFloat {
		return nil, nil, errors.New("expected float accessors")
	}
	count, kind := in.Count, gltf.AccessorVec3
	if weights {
		kind = gltf.AccessorScalar
		count *= n
	} else if n == 4 {
		kind = gltf.AccessorVec4
	}
	if s.Interpolation == gltf.InterpolationCubicSpline {
		count *= 3
	}
	if count != out.Count || out.Type != kind {
		return nil, nil, errors.New("invalid output shape")
	}
	size := count
	if !weights {
		size *= n
	}
	if size > 4_000_000-d.samples {
		return nil, nil, errors.New("excessive keyframes")
	}
	d.samples += size
	input, err := modeler.ReadAccessor(&d.Document, in, nil)
	if err != nil {
		return nil, nil, err
	}
	times := input.([]float32)
	for i, t := range times {
		if !finite(t) || t < 0 || t > 65535 || i > 0 && t <= times[i-1] {
			return nil, nil, errors.New("invalid key times")
		}
	}
	output, err := modeler.ReadAccessor(&d.Document, out, nil)
	if err != nil {
		return nil, nil, err
	}
	var values []float32
	switch a := output.(type) {
	case []float32:
		values = a
	case [][3]float32:
		values = make([]float32, 0, size)
		for _, v := range a {
			values = append(values, v[:]...)
		}
	case [][4]float32:
		values = make([]float32, 0, size)
		for _, v := range a {
			values = append(values, v[:]...)
		}
	default:
		return nil, nil, errors.New("invalid animation data")
	}
	for _, v := range values {
		if !finite(v) {
			return nil, nil, errors.New("non-finite animation data")
		}
	}
	return times, values, nil
}
