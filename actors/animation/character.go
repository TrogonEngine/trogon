package anim

import (
	"errors"
	"fmt"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
)

// Layer plays a graph over the pose below it. With a Reference the layer adds
// its difference from that pose. Without one it replaces. A graph that has
// not advanced yet contributes nothing. With an Inertia the graph's
// inertialized transitions settle, in the joints and morphs that the layer
// samples, before the layer blends.
type Layer struct {
	Graph     *Graph
	State     *GraphState
	Weight    float32
	Mask      Mask
	Reference Pose
	Inertia   *Inertia
}

func (l *Layer) Validate(r *Rig) error {
	if l.Graph == nil || l.State == nil {
		return errors.New("layer has no graph or state")
	}
	if l.Graph.rig != r {
		return errors.New("layer graph was compiled for another rig")
	}
	if !finite(l.Weight) {
		return fmt.Errorf("layer has weight %v", l.Weight)
	}
	if err := l.Mask.Validate(r); err != nil {
		return err
	}
	if l.Reference != nil && len(l.Reference) != len(r.Joints) {
		return fmt.Errorf("layer reference has %d of %d joints", len(l.Reference), len(r.Joints))
	}
	for i, j := range l.Reference {
		if !j.finite() {
			return fmt.Errorf("layer reference joint %d is invalid", i)
		}
	}
	if l.Inertia != nil {
		if err := l.Inertia.Validate(r); err != nil {
			return err
		}
	}
	return l.Graph.Check(l.State)
}

// Apply samples only the joints its mask lets through. Without weight the
// Inertia forgets its joints, so a layer that comes back does not go on from
// the pose it had before.
func (l *Layer) Apply(dst Pose) {
	if !(l.Weight > 0) || l.State.Playing == 0 {
		if l.Inertia != nil {
			clear(l.Inertia.Joints)
		}
		return
	}
	var v voices
	l.Graph.voices(l.State, &v)
	done, fade := l.Graph.Settling(l.State)
	if l.Inertia != nil {
		l.Inertia.fit(len(dst))
	}
	for i := range dst {
		w := l.Mask.at(i, l.Weight)
		if !(w > 0) {
			if l.Inertia != nil {
				l.Inertia.Joints[i] = Trail{}
			}
			continue
		}
		s := l.Graph.local(&v, i)
		if l.Inertia != nil {
			s = l.Inertia.Joints[i].settle(s, done, fade)
		}
		if l.Reference != nil {
			dst[i] = add(dst[i], difference(s, l.Reference[i]), w)
		} else {
			dst[i] = blend(dst[i], s, w)
		}
	}
}

// Character is everything one pose needs. Layers start from the bind pose and
// apply in order, then the solvers do. With an [Inertia] on a layer, evaluate
// the character once a tick, every tick, hidden or not. Skin is optional, and so is Morphs (see
// [Rig.NewMorphs]), which the layers write and then Overrides in order.
type Character struct {
	Rig         *Rig
	Layers      []Layer
	Solvers     []Solver
	Pose        Pose
	Model, Skin []mgl32.Mat4
	Morphs      []float32
	Overrides   []MorphOverride
	Visible     bool
}

// Validate checks the assembly. Run it when the parts change, not per tick.
func (c *Character) Validate() error {
	if c.Rig == nil {
		return errors.New("character has no rig")
	}
	n := len(c.Rig.Joints)
	if len(c.Pose) != n || len(c.Model) != n || c.Skin != nil && len(c.Skin) != n {
		return fmt.Errorf("character buffers do not hold %d joints", n)
	}
	for i := range c.Layers {
		if err := c.Layers[i].Validate(c.Rig); err != nil {
			return fmt.Errorf("layer %d: %w", i, err)
		}
	}
	for i, s := range c.Solvers {
		if s == nil {
			return fmt.Errorf("solver %d is missing", i)
		}
		if err := s.Validate(c.Rig); err != nil {
			return fmt.Errorf("solver %d: %w", i, err)
		}
	}
	return c.validateMorphs()
}

func (c *Character) Evaluate() {
	c.Rig.BindPose(c.Pose)
	for i := range c.Layers {
		c.Layers[i].Apply(c.Pose)
	}
	for _, s := range c.Solvers {
		s.Apply(c.Rig, c.Pose)
	}
	c.Rig.Matrices(c.Pose, c.Model, c.Skin)
	c.evaluateMorphs()
}

// CharacterBatch evaluates characters in parallel. Like [Batch] it reuses its
// closure, and the result does not depend on the pool. Characters may share
// graphs, states and solvers but not buffers.
type CharacterBatch struct {
	items []Character
	run   func(int, int, int)
}

// Evaluate returns the number of visible characters.
func (b *CharacterBatch) Evaluate(pool *core.Pool, items []Character) int {
	if b.run == nil {
		b.run = func(_, lo, hi int) {
			for i := lo; i < hi; i++ {
				if c := &b.items[i]; c.Visible {
					c.Evaluate()
				}
			}
		}
	}
	b.items = items
	pool.For(len(items), 4, b.run)
	b.items = nil
	count := 0
	for i := range items {
		if items[i].Visible {
			count++
		}
	}
	return count
}
