package anim

import (
	"fmt"
	"slices"
)

// Morph is a morph target of a mesh on one of the rig's joints. Clips drive
// its weight beside the pose.
type Morph struct {
	Joint  int // the node of the mesh; a [Mask] scales the weight with it
	Name   string
	Weight float32 // at rest, as a joint's Bind is
}

func (r *Rig) validateMorphs() error {
	type key struct {
		joint int
		name  string
	}
	seen := make(map[key]bool, len(r.Morphs))
	for i, m := range r.Morphs {
		if k := (key{m.Joint, m.Name}); m.Joint < 0 || m.Joint >= len(r.Joints) || m.Name == "" || !finite(m.Weight) || seen[k] {
			return fmt.Errorf("morph %d %q of joint %d with weight %v is invalid or repeated", i, m.Name, m.Joint, m.Weight)
		} else {
			seen[k] = true
		}
	}
	if len(r.MorphTracks) > len(r.Clips) {
		return fmt.Errorf("morph tracks for %d of %d clips", len(r.MorphTracks), len(r.Clips))
	}
	for i, tracks := range r.MorphTracks {
		c := &r.Clips[i]
		if len(tracks) != 0 && len(tracks) != len(r.Morphs) {
			return fmt.Errorf("clip %s has tracks for %d of %d morphs", c.Name, len(tracks), len(r.Morphs))
		}
		for k, keys := range tracks {
			if !validKeys(keys, float32(c.Duration)) || slices.ContainsFunc(keys, func(k Key[float32]) bool { return !finite(k.Value) }) {
				return fmt.Errorf("invalid keys in %s morph %q", c.Name, r.Morphs[k].Name)
			}
		}
	}
	return nil
}

// Morph returns the index of a joint's named morph, or -1.
func (r *Rig) Morph(joint int, name string) int {
	return slices.IndexFunc(r.Morphs, func(m Morph) bool { return m.Joint == joint && m.Name == name })
}

// NewMorphs returns a buffer with the weights at rest, or nil for a rig
// without morphs.
func (r *Rig) NewMorphs() []float32 {
	if len(r.Morphs) == 0 {
		return nil
	}
	w := make([]float32, len(r.Morphs))
	r.restMorphs(w)
	return w
}

func (r *Rig) restMorphs(dst []float32) {
	for i := range dst {
		dst[i] = r.Morphs[i].Weight
	}
}

func mix(a, b, t float32) float32 { return a + float32(float32(b-a)*t) }

// morph samples one weight of a clip, at rest without a track.
func (r *Rig) morph(clip uint16, i int, tick uint64) float32 {
	return r.morphAt(clip, i, float64(tick)/float64(One))
}

func (r *Rig) morphAt(clip uint16, i int, t float64) float32 {
	rest := r.Morphs[i].Weight
	if int(clip) >= len(r.MorphTracks) || len(r.MorphTracks[clip]) == 0 {
		return rest
	}
	return sample(r.MorphTracks[clip][i], t, rest, mix)
}

// SampleMorphs writes the weights that go with [Rig.Pose], one for each of
// Rig.Morphs.
func (r *Rig) SampleMorphs(dst []float32, c Clock) {
	if !c.Started {
		r.restMorphs(dst)
		return
	}
	fade := r.Clips[c.Current].Fade
	for i := range dst {
		w := r.morph(c.Current, i, c.Time)
		if c.Blended < fade {
			w = mix(r.morph(c.Previous, i, c.From), w, float32(c.Blended)/float32(fade))
		}
		dst[i] = w
	}
}

// morph blends one weight as local does a joint.
func (g *Graph) morph(v *voices, i int) float32 {
	if v.count == 0 {
		return g.rig.Morphs[i].Weight
	}
	var out float32
	for k := range v.count {
		e := &v.list[k]
		var w float32
		if e.count == 1 {
			w = g.rig.morph(e.clips[0].id, i, e.clips[0].tick)
		} else {
			for _, c := range e.clips[:e.count] {
				w += float32(g.rig.morph(c.id, i, c.tick) * c.weight)
			}
		}
		if k == 0 {
			out = w
		} else {
			out = mix(out, w, e.fade)
		}
	}
	return out
}

// Morphs writes the weights that go with [Graph.Pose], one for each of
// Rig.Morphs.
func (g *Graph) Morphs(s *GraphState, dst []float32) {
	var v voices
	g.voices(s, &v)
	for i := range dst {
		dst[i] = g.morph(&v, i)
	}
}

// applyMorphs blends as [Layer.Apply] does. With a Reference it adds the
// difference from the weights at rest.
func (l *Layer) applyMorphs(dst []float32) {
	if len(dst) == 0 || !(l.Weight > 0) || l.State.Playing == 0 {
		if l.Inertia != nil {
			l.Inertia.forgetMorphs()
		}
		return
	}
	var v voices
	l.Graph.voices(l.State, &v)
	done, fade := l.Graph.Settling(l.State)
	if l.Inertia != nil {
		l.Inertia.fitMorphs(len(dst))
	}
	for i := range dst {
		m := &l.Graph.rig.Morphs[i]
		w := l.Mask.at(m.Joint, l.Weight)
		if !(w > 0) {
			if l.Inertia != nil {
				l.Inertia.Morphs[i] = noMorph
			}
			continue
		}
		s := l.Graph.morph(&v, i)
		if l.Inertia != nil {
			s = l.Inertia.Morphs[i].settle(s, done, fade)
		}
		switch {
		case l.Reference != nil:
			dst[i] += float32(float32(s-m.Weight) * w)
		case w >= 1:
			dst[i] = s
		default:
			dst[i] = mix(dst[i], s, w)
		}
	}
}

// MorphOverride replaces an animated weight with one from the game, such as a
// blink or speech.
type MorphOverride struct {
	Morph  int     // of Rig.Morphs, see [Rig.Morph]
	Weight float32 // the weight wanted
	Blend  float32 // how much of the animation it replaces, from 0 to 1
}

func (c *Character) validateMorphs() error {
	if c.Morphs != nil && len(c.Morphs) != len(c.Rig.Morphs) {
		return fmt.Errorf("character buffer holds %d of %d morphs", len(c.Morphs), len(c.Rig.Morphs))
	}
	for i, o := range c.Overrides {
		if o.Morph < 0 || o.Morph >= len(c.Morphs) || !finite(o.Weight) || !(o.Blend >= 0 && o.Blend <= 1) {
			return fmt.Errorf("morph override %d: %+v is invalid for %d morphs", i, o, len(c.Morphs))
		}
	}
	return nil
}

func (c *Character) evaluateMorphs() {
	if len(c.Morphs) == 0 {
		return
	}
	c.Rig.restMorphs(c.Morphs)
	for i := range c.Layers {
		c.Layers[i].applyMorphs(c.Morphs)
	}
	for _, o := range c.Overrides {
		if w := &c.Morphs[o.Morph]; o.Blend >= 1 {
			*w = o.Weight
		} else if o.Blend > 0 {
			*w = mix(*w, o.Weight, o.Blend)
		}
	}
}

// MorphNames returns the names of the morphs on a joint, in the order of
// Morphs: the targets that a gfx.MorphWeights for the mesh there needs.
func (r *Rig) MorphNames(joint int) []string {
	var names []string
	for _, m := range r.Morphs {
		if m.Joint == joint {
			names = append(names, m.Name)
		}
	}
	return names
}

// MorphTargets is what takes the weights to a mesh: a *gfx.MorphWeights. It
// is an interface because the simulation may not read what is drawn; weights
// only go out.
type MorphTargets interface {
	Index(name string) int // -1 without a target of that name
	SetAt(i int, weight float32)
}

// MorphLink holds the target that each morph of a rig drives, or -1.
type MorphLink []int

// LinkMorphs matches the morphs of a joint with targets, by name. Link again
// after the names change.
func (r *Rig) LinkMorphs(joint int, to MorphTargets) MorphLink {
	l := make(MorphLink, len(r.Morphs))
	for k, m := range r.Morphs {
		if l[k] = -1; m.Joint == joint {
			l[k] = to.Index(m.Name)
		}
	}
	return l
}

// Write sets the targets it was linked with to weights, one for each of the
// rig's Morphs. Targets that the rig does not have keep theirs, so another
// source may set them.
func (l MorphLink) Write(to MorphTargets, weights []float32) {
	for k, i := range l {
		if i >= 0 {
			to.SetAt(i, weights[k])
		}
	}
}
