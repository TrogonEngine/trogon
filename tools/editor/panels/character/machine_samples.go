package character

import anim "github.com/trogonengine/trogon/actors/animation"

// MotionFrame returns the integer sample in the current state and the size
// of its table, including the held end pose. A fade, a fractional playhead
// or an unstarted graph needs the exact live pose instead.
func (v *Playback) MotionFrame() (frame, count int, ok bool) {
	if v.State.Playing != 1 {
		return 0, 0, false
	}
	h := v.State.Heads[0]
	if h.Time%uint32(anim.One) != 0 || h.Length%uint32(anim.One) != 0 {
		return 0, 0, false
	}
	return int(h.Time / uint32(anim.One)), int(h.Length/uint32(anim.One)) + 1, true
}

// SampleMotion visits the current state's integer poses without changing
// the live playhead, firing markers or evaluating transitions. The supplied
// audition is scratch storage and must not escape the callback.
func (v *Playback) SampleMotion(visit func(int, *Audition)) {
	_, count, ok := v.MotionFrame()
	if !ok {
		return
	}
	state := v.State
	a, player := *v.Pose, *v.Pose.clip
	a.clip = &player
	player.pose = player.rig.NewPose()
	for i := range count {
		state.Heads[0].Time = uint32(i) * uint32(anim.One)
		v.Graph.Pose(&state, player.pose)
		visit(i, &a)
	}
}
