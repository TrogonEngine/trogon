// Package person makes people out of nothing but Go: a rig, skins, faces that
// speak, clothes in a few colours, and the pose of a walk or a gesture. There
// are no files behind it.
//
// What it makes is for the eye. Nothing here is state of the simulation, so
// it may use package math and mgl32.
package person

import (
	"github.com/go-gl/mathgl/mgl32"

	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// RigID names the rig in the catalog.
const RigID = "person"

const bindPose = "a-pose"

// The joints, each after its parent. People face +Z and have +X to the left.
const (
	hips = iota
	spine
	chest
	neck
	head
	eyeL
	eyeR
	armL
	foreL
	handL
	armR
	foreR
	handR
	thighL
	shinL
	footL
	toeL
	thighR
	shinR
	footR
	toeR
	numJoints
)

// Where things are at rest, in metres.
const (
	hipsUp    = 0.97
	hipHeight = 0.93 // of the thigh joints
	hipSide   = 0.095
	ankle     = 0.085 // height over the sole
	ballAhead = 0.12  // of the ankle
	ballUp    = 0.022
	heelBack  = 0.06 // behind the ankle
	headUp    = 1.545
)

type joint struct {
	name   string
	parent int
	at     mgl32.Vec3 // in the model
}

// skeleton is the rest pose, in which no joint is turned.
func skeleton() [numJoints]joint {
	s := [numJoints]joint{
		hips:  {"hips", -1, mgl32.Vec3{0, hipsUp, 0}},
		spine: {"spine", hips, mgl32.Vec3{0, 1.09, 0}},
		chest: {"chest", spine, mgl32.Vec3{0, 1.26, -0.005}},
		neck:  {"neck", chest, mgl32.Vec3{0, 1.46, -0.02}},
		head:  {"head", neck, mgl32.Vec3{0, headUp, 0}},
		eyeL:  {"eye.l", head, eyeAt(1)},
		eyeR:  {"eye.r", head, eyeAt(-1)},
	}
	for side, j := range map[float32]struct{ arm, thigh int }{1: {armL, thighL}, -1: {armR, thighR}} {
		tail := map[float32]string{1: ".l", -1: ".r"}[side]
		at := func(x, y, z float32) mgl32.Vec3 { return mgl32.Vec3{side * x, y, z} }
		s[j.arm] = joint{"arm" + tail, chest, at(0.172, 1.42, -0.01)}
		s[j.arm+1] = joint{"forearm" + tail, j.arm, at(0.352, 1.205, -0.01)}
		s[j.arm+2] = joint{"hand" + tail, j.arm + 1, at(0.512, 1.014, -0.01)}
		s[j.thigh] = joint{"thigh" + tail, hips, at(hipSide, hipHeight, 0)}
		s[j.thigh+1] = joint{"shin" + tail, j.thigh, at(hipSide, 0.502, 0.012)}
		s[j.thigh+2] = joint{"foot" + tail, j.thigh + 1, at(hipSide, ankle, 0)}
		s[j.thigh+3] = joint{"toe" + tail, j.thigh + 2, at(hipSide, ballUp, ballAhead)}
	}
	return s
}

// eyeAt is the centre of an eyeball in the model.
func eyeAt(side float32) mgl32.Vec3 { return mgl32.Vec3{side * eyeSide, headUp + eyeUp, eyeAhead} }

// joints are the skeleton as presence takes it.
func joints() []presence.Joint {
	s := skeleton()
	out := make([]presence.Joint, len(s))
	for i, j := range s {
		rest := world.IdentityTransform()
		if rest.Position = j.at; j.parent >= 0 {
			rest.Position = j.at.Sub(s[j.parent].at)
		}
		out[i] = presence.Joint{Name: j.name, Parent: j.parent, Rest: rest, InverseBind: mgl32.Translate3D(-j.at[0], -j.at[1], -j.at[2])}
	}
	return out
}

// newRig is the same skeleton for animation, without clips.
func newRig() *anim.Rig {
	s := skeleton()
	r := &anim.Rig{Joints: make([]anim.Joint, len(s))}
	for i, j := range s {
		bind := anim.Identity()
		if bind.Position = j.at; j.parent >= 0 {
			bind.Position = j.at.Sub(s[j.parent].at)
		}
		r.Joints[i] = anim.Joint{Parent: j.parent, Bind: bind, InverseBind: mgl32.Translate3D(-j.at[0], -j.at[1], -j.at[2])}
	}
	return r
}

// slots are what a person is put together from.
func slots() characters.Rig {
	return characters.Rig{ID: RigID, BindPose: bindPose, Slots: []characters.Slot{{ID: "body"}, {ID: "head"}, {ID: "eyes"}, {ID: "hair", Optional: true}}}
}
