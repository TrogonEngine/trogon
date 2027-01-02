// Package film samples multitrack shots and publishes linear EXR sequences.
package film

import (
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

// Time is measured in output frames. Tracks use keys in strictly increasing
// order. Interpolation ends at a cut instead of blending across it.
type Key struct {
	Frame int
	Value mgl32.Vec4
	Cut   bool
}
type Kind string

const (
	Camera        Kind = "camera position"
	Aim           Kind = "camera target"
	Focal         Kind = "focal length"
	Focus         Kind = "focus distance"
	Aperture      Kind = "aperture"
	Actor         Kind = "character translation"
	Joint         Kind = "joint translation"
	ActorRotation Kind = "character orientation"
	JointRotation Kind = "joint orientation"
	Retime        Kind = "source frame"
	Morph         Kind = "facial weight"
	Lamp          Kind = "light position and intensity"
	Tint          Kind = "material tint"
	Sound         Kind = "sound gain"
	FX            Kind = "emitter position and opacity"
)

// camera reports whether a cut in a track of this kind is one of the picture.
func (k Kind) camera() bool {
	return k == Camera || k == Aim || k == Focal || k == Focus || k == Aperture
}

type Track struct {
	Kind          Kind
	Target        int    // packet index, or sound channel
	Name          string // clip or sound asset
	Keys          []Key
	Interpolation Interpolation
	// Tangents are optional incoming and outgoing slopes per key on a
	// smooth track. A nil entry selects automatic slopes.
	Tangents []*Tangent
	// Rotation tracks store XYZW quaternions. Turns adds signed full
	// turns per interval. SpinAxis supplies the local axis when the
	// endpoints have identical orientation, defaulting to positive Y.
	Turns    []int
	SpinAxis mgl32.Vec3
}
type Sequence struct {
	FPS    float64
	Lens   render.FilmCamera
	Tracks []Track
}
type Cue struct {
	Channel int
	Name    string
	Seconds float64
	Gain    float32
}

func (t Track) sample(at float64) (mgl32.Vec4, bool) {
	if len(t.Keys) == 0 || at < float64(t.Keys[0].Frame) {
		return mgl32.Vec4{}, false
	}
	i, _ := slices.BinarySearchFunc(t.Keys, at, func(k Key, x float64) int {
		if float64(k.Frame) <= x {
			return -1
		}
		return 1
	})
	a := t.Keys[i-1]
	if i == len(t.Keys) || t.Keys[i].Cut {
		return a.Value, true
	}
	b := t.Keys[i]
	u := float32((at - float64(a.Frame)) / float64(b.Frame-a.Frame))
	if t.Interpolation == Ease {
		u = u * u * (3 - 2*u)
	}
	if t.rotation() {
		return t.orientation(i-1, u), true
	}
	if t.Interpolation == Smooth {
		return t.hermite(i-1, u), true
	}
	return a.Value.Add(b.Value.Sub(a.Value).Mul(u)), true
}
func (s Sequence) validate(p *gfx.FramePacket) error {
	if p == nil || len(p.Views) != 1 || !(s.FPS > 0 && s.FPS <= 1000) {
		return fmt.Errorf("film: invalid scene or frame rate")
	}
	if err := s.Lens.Validate(); err != nil {
		return err
	}
	hasTime := false
	for j, t := range s.Tracks {
		bound := 1
		switch t.Kind {
		case Camera, Aim, Focal, Focus, Aperture:
		case Retime:
			if hasTime {
				return fmt.Errorf("film: multiple source time tracks")
			}
			hasTime = true
		case Actor, ActorRotation, Tint:
			bound = len(p.Instances)
		case Joint, JointRotation:
			bound = len(p.Joints)
		case Morph:
			bound = len(p.Morphs)
		case Lamp:
			bound = len(p.Lights)
		case FX:
			bound = len(p.GPUEmitters)
		case Sound:
			bound = 256
		default:
			return fmt.Errorf("film: unknown track %q", t.Kind)
		}
		if len(t.Keys) == 0 || t.Target < 0 || t.Target >= bound || t.Kind == Sound && t.Name == "" {
			return fmt.Errorf("film: invalid track %d", j)
		}
		if err := t.validateCurve(); err != nil {
			return fmt.Errorf("film: track %d: %w", j, err)
		}
		for i, k := range t.Keys {
			if (t.Kind == Focus || t.Kind == Aperture || t.Kind == Focal) && k.Value[0] <= 0 || t.Kind == Focal && k.Value[0] > 2000 {
				return fmt.Errorf("film: invalid %s key in track %d", t.Kind, j)
			}
			if k.Frame < 0 || i > 0 && t.Keys[i-1].Frame >= k.Frame {
				return fmt.Errorf("film: unordered keys in track %d", j)
			}
			for _, v := range k.Value {
				if !(math.Abs(float64(v)) < 1e10) {
					return fmt.Errorf("film: invalid key")
				}
			}
		}
	}
	return nil
}

// setOpacity gives an emitter an opacity. A premultiplied colour holds that of
// the scene, and one that covers nothing is all light, which it scales.
func setOpacity(p, scene *gfx.FramePacket, emitter int, opacity float32) {
	e, c := &p.GPUEmitters[emitter], scene.GPUEmitters[emitter].Color
	if look := int(e.Look); e.Mesh != 0 || look == 0 || look > len(p.Looks) || p.Looks[look-1].Blend != gfx.ParticlePremultiplied {
		e.Color[3] = opacity
	} else if c[3] > 0 {
		e.Color = c.Vec3().Mul(opacity / c[3]).Vec4(opacity)
	} else {
		e.Color = c.Mul(opacity)
	}
}

// Sample starts from the unmodified scene on each seek. Sound cues give
// absolute playback offsets so the mixer can seek without replaying events.
func (s Sequence) Sample(base *gfx.FramePacket, at float64) (gfx.FramePacket, []Cue, error) {
	if err := s.validate(base); err != nil {
		return gfx.FramePacket{}, nil, err
	}
	if !(at >= 0 && at < 1<<31) {
		return gfx.FramePacket{}, nil, fmt.Errorf("film: invalid playhead")
	}
	output := at
	previous := max(0, at-1)
	timeCut := false
	for _, t := range s.Tracks {
		if t.Kind == Retime {
			now, _ := t.sample(at)
			prev, _ := t.sample(previous)
			at, previous = float64(now[0]), float64(prev[0])
			timeCut = t.crossedCut(max(0, output-1), output)
			break
		}
	}
	p := *base
	p.Views = slices.Clone(base.Views)
	p.Lights = slices.Clone(base.Lights)
	p.LightSpectra = slices.Clone(base.LightSpectra)
	p.Instances = slices.Clone(base.Instances)
	p.GPUEmitters = slices.Clone(base.GPUEmitters)
	p.Morphs = slices.Clone(base.Morphs)
	p.Joints = slices.Clone(base.Joints)
	v := &p.Views[0]
	v.Target = gfx.TargetOffscreen
	v.Lens.Cut = timeCut
	inv := v.View.Inv()
	eye := inv.Col(3).Vec3()
	forward := inv.Col(2).Vec3().Mul(-1)
	aim := eye.Add(forward)
	ticks := at * 60 / s.FPS
	p.Frame = uint64(output)
	p.Tick = uint64(ticks)
	p.Alpha = float32(ticks - float64(p.Tick))
	p.Elapsed = float32(1 / s.FPS)
	lens := s.Lens
	var cues []Cue
	moved, tracked, manualFocus := false, false, false
	for _, t := range s.Tracks {
		if t.Kind == Retime {
			continue
		}
		if t.Kind.camera() {
			v.Lens.Cut = v.Lens.Cut || t.crossedCut(previous, at)
		}
		value, ok := t.sample(at)
		if !ok {
			if t.Kind == FX {
				setOpacity(&p, base, t.Target, 0)
			}
			continue
		}
		j := t.Target
		switch t.Kind {
		case Camera:
			eye = value.Vec3()
			moved = true
		case Aim:
			aim = value.Vec3()
			tracked = true
		case Focal:
			lens.Focal = value[0]
		case Focus:
			lens.Focus, manualFocus = value[0], true
		case Aperture:
			lens.Aperture = value[0]
		case Actor:
			a := &p.Instances[j]
			a.Transform[12], a.Transform[13], a.Transform[14] = value[0], value[1], value[2]
		case Joint:
			copy(p.Joints[j][12:15], value[:3])
		case ActorRotation:
			setOrientation(&p.Instances[j].Transform, value)
		case JointRotation:
			setOrientation(&p.Joints[j], value)
		case Morph:
			p.Morphs[j].Weight = value[0]
		case Lamp:
			p.Lights[j].Position = value.Vec3()
			p.Lights[j].Intensity = max(0, value[3])
		case Tint:
			p.Instances[j].Color = value
		case FX:
			e := &p.GPUEmitters[j]
			e.Origin = value.Vec3()
			setOpacity(&p, base, j, value[3])
			e.StartTick = uint64(float64(t.Keys[0].Frame) * 60 / s.FPS)
		case Sound:
			cues = append(cues, Cue{j, t.Name, (at - float64(t.Keys[0].Frame)) / s.FPS, max(0, value[0])})
		}
	}
	var focus *mgl32.Vec3
	if moved || tracked {
		if !tracked {
			aim = eye.Add(forward)
		} else if !manualFocus {
			focus = &aim
		}
		up := inv.Col(1).Vec3()
		if !(aim.Sub(eye).Cross(up).LenSqr() > 1e-10) {
			return gfx.FramePacket{}, nil, fmt.Errorf("film: degenerate camera")
		}
		v.View = mgl32.LookAtV(eye, aim, up)
	}
	if err := lens.Apply(v, float32(s.FPS), focus); err != nil {
		return gfx.FramePacket{}, nil, err
	}
	return p, cues, nil
}
