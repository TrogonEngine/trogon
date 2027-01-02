// Package getup hands a character that gets up from a ragdoll back to its
// animation. The get-up clip starts from the pose that the bodies lay in, and
// the difference eases out as package anim inertializes a transition: in the
// tick of the hand-over the joints are where they lay, at rest, and at the end
// of the fade they are the clip's, bit for bit.
//
// The character's joints are the entities that the ragdoll's Config.Joints
// gives, in the order of its anim.Rig (for presence, [presence.Cast.Joints]).
// Its animation is an anim.Layer with an Inertia, and a graph with:
//
//   - a bool, [Params.Down], set while the bodies have the pose, and a
//     transition from any state into one that it lies in while it is set;
//   - two triggers, [Params.Back] and [Params.Face], that fire in the tick it
//     gets up by how it lies, and inertialized transitions
//     (Blend: anim.Inertialize) from the lying state into the get-up states;
//   - after those, a transition from the lying state to one that it stands in
//     while Down is unset, for one that is up without getting up: Dolls.Put
//     stood it elsewhere, or its fall ended because a body or a joint is gone.
//
// Each tick, in a FixedUpdate system that writes the joints before
// ragdoll.SystemPose (name it in the ragdoll's Config.After), call
// [Watch.Step] for each character, then Graph.Advance, Layer.Apply and
// [Watch.Write]. Get it up with ragdoll's Dolls.Rise in no time, 0: the
// ragdoll then hands the pose over without a blend of its own. With a time
// the ragdoll blends, and Step only fires the trigger.
//
// What a character remembers, its GraphState and the Inertia of its layer, is
// the game's, to hash and to keep with checkpoints. A tick of Step allocates
// nothing.
//
// [presence.Cast.Joints]: https://pkg.go.dev/github.com/trogonengine/trogon/actors/characters/presence#Cast.Joints
package getup

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/simulation/physics/ragdoll"
)

// Params are the parameters of a graph that a ragdoll moves.
type Params struct {
	// Down is set while the bodies have the pose: from the tick after they
	// are made until it gets up. In the tick that makes them the animation
	// goes on, for they start where it puts the joints.
	Down anim.Bool
	// Back or Face fires in the tick it gets up, by how it lay.
	Back, Face anim.Trigger
}

// Find looks the parameters up in a graph by name.
func Find(g *anim.Graph, down, back, face string) (Params, error) {
	var p Params
	var err error
	if p.Down, err = g.Bool(down); err != nil {
		return Params{}, fmt.Errorf("getup: %w", err)
	}
	if p.Back, err = g.Trigger(back); err != nil {
		return Params{}, fmt.Errorf("getup: %w", err)
	}
	if p.Face, err = g.Trigger(face); err != nil {
		return Params{}, fmt.Errorf("getup: %w", err)
	}
	return p, nil
}

// Watch reads the ragdolls of a store and writes the joints, for one tick.
// The zero Watch is ready for [Watch.Begin].
type Watch struct {
	dolls  world.View[ragdoll.Ragdoll, *ragdoll.Ragdoll]
	links  world.View[ragdoll.Link, *ragdoll.Link]
	locals world.View[world.Transform, *world.Transform]
}

// Begin borrows the views of a store until [Watch.End]. A system that calls
// it reads physics.ragdoll and physics.ragdoll_joint and writes
// world.transform. Outside systems ctx is nil.
func (w *Watch) Begin(ctx *core.SystemCtx, s world.Store) {
	w.dolls, w.links = world.Read[ragdoll.Ragdoll](ctx, s), world.Read[ragdoll.Link](ctx, s)
	w.locals = world.Write[world.Transform](ctx, s)
}

// End gives the views back.
func (w *Watch) End() { *w = Watch{} }

// Step is a character's part of the tick, before Graph.Advance. It sets Down
// as the ragdoll at root is, and in the tick that the ragdoll hands its pose
// over (see Dolls.Rise) it holds the pose it lay in on the layer's Inertia and
// fires Back or Face, so that the transition that fires in this Advance starts
// from there. Without an Inertia the transition cuts. lying is scratch, a
// Local for each joint. Step reports whether it got up in this tick. A root
// without a ragdoll is up.
func (w *Watch) Step(root world.Entity, joints []world.Entity, p Params, l *anim.Layer, lying anim.Pose) bool {
	rd := w.dolls.Get(root)
	if rd == nil {
		l.State.SetBool(p.Down, false)
		return false
	}
	// One that falls again as it gets up goes on with what it plays.
	if rd.State != ragdoll.Falling || rd.Length == 0 {
		l.State.SetBool(p.Down, rd.State == ragdoll.Down || rd.State == ragdoll.Called)
	}
	if rd.State != ragdoll.Rising || rd.Ticks != 0 {
		return false
	}
	if rd.Length <= 1 && l.Inertia != nil && w.Lying(joints, lying) { // handed over
		l.Inertia.Hold(lying, nil)
	}
	if rd.Lie == ragdoll.OnFace {
		l.State.Fire(p.Face)
	} else {
		l.State.Fire(p.Back)
	}
	return true
}

// Lying writes the joint-local pose that a character lay in when it was
// asked to get up to dst, a Local for each joint, and reports whether its
// ragdoll remembers one for every joint. Scale is what the joint has.
func (w *Watch) Lying(joints []world.Entity, dst anim.Pose) bool {
	if len(dst) != len(joints) {
		return false
	}
	for i, e := range joints {
		link, tr := w.links.Get(e), w.locals.Get(e)
		if link == nil || tr == nil || link.FromTurn == (mgl32.Quat{}) {
			return false
		}
		dst[i] = anim.Local{Position: link.FromAt, Rotation: link.FromTurn, Scale: tr.Scale}
	}
	return true
}

// Write puts a joint-local pose into the transforms of the joints. A joint
// that is not there is left out.
func (w *Watch) Write(joints []world.Entity, p anim.Pose) {
	for i, e := range joints[:min(len(joints), len(p))] {
		if tr := w.locals.Get(e); tr != nil {
			tr.Position, tr.Rotation, tr.Scale = p[i].Position, p[i].Rotation, p[i].Scale
		}
	}
}

// Ease weighs the root motion of a get-up by how far its settle has come,
// with done and fade from Graph.Settling: none in the tick the transition
// fires, as the character lay still, then more along a curve that starts and
// ends without a jolt, and all of it once the settle is over. The pose
// settles the same way; without Ease the root moves at the clip's speed at
// once. Use it while the graph is in a get-up state.
func Ease(m anim.Motion, done, fade uint16) anim.Motion {
	if done == 0 || done >= fade {
		return m
	}
	// smootherstep, rounded at each step so that no processor fuses it
	s := float64(done-1) / float64(fade-1)
	k := float64(float64(float64(s*s)*s) * float64(10+float64(s*float64(float64(6*s)-15))))
	m.Translation = mgl32.Vec3{scale(m.Translation[0], k), scale(m.Translation[1], k), scale(m.Translation[2], k)}
	// From no turn towards the clip's, the short way.
	r := m.Rotation
	if r.W < 0 {
		r = mgl32.Quat{W: -r.W, V: mgl32.Vec3{-r.V[0], -r.V[1], -r.V[2]}}
	}
	q := [4]float64{1 + float64(float64(float64(r.W)-1)*k), float64(float64(r.V[0]) * k), float64(float64(r.V[1]) * k), float64(float64(r.V[2]) * k)}
	n := math.Sqrt(float64(q[0]*q[0]) + float64(q[1]*q[1]) + float64(q[2]*q[2]) + float64(q[3]*q[3]))
	m.Rotation = mgl32.Quat{W: float32(q[0] / n), V: mgl32.Vec3{float32(q[1] / n), float32(q[2] / n), float32(q[3] / n)}}
	return m
}

func scale(x float32, k float64) float32 { return float32(float64(x) * k) }
