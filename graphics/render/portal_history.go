package render

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// View slots are sorted by coverage and can swap from one frame to
// the next. Identify a reflected camera by its whole chain of openings.
type portalCamera struct {
	chain [gfx.MaxPortalDepth + 1]int32
	view  mgl32.Mat4
	plane mgl32.Vec4
	shape gfx.Portal
}

func (s *portalState) matchCameras(p *gfx.FramePacket) {
	for i := range s.extra {
		e := &s.extra[i]
		q := p.Portals[e.portal]
		parent := &s.views[e.view]
		pose := rigidPose(q.Transform)
		normal := pose.Col(2).Vec3()
		plane := normal.Vec4(-normal.Dot(pose.Col(3).Vec3()))
		// Predict the opening's previous reverse depth at the reprojected
		// pixel, not the depth of the subject seen behind that plane.
		clip := clippedProj(parent).Mul4(parent.View).Inv().Transpose().Mul4x1(plane)
		current := &e.camera
		current.view = s.views[s.own+i].View
		current.plane = clip
		current.chain[0] = e.root
		if q.Mirror() {
			current.chain[e.depth] = e.portal + 1
		} else {
			current.chain[e.depth] = -e.portal - 1
		}
		q.Transform, q.Exit = mgl32.Mat4{}, mgl32.Mat4{}
		current.shape = q
		if e.view != e.root {
			outer := &s.extra[int(e.view)-s.own]
			copy(current.chain[:e.depth], outer.camera.chain[:e.depth])
			if !outer.matched {
				continue
			}
		}
		if p.Views[e.root].Lens.Cut {
			continue
		}
		for j := range s.previous {
			prev := &s.previous[j]
			if prev.chain == current.chain && prev.shape == current.shape {
				e.previous = prev
				e.matched = true
				break
			}
		}
	}
}

// Save only views that made it to submission. The camera matrices
// already include the previous poses of every parent in the chain.
func (s *portalState) finishCameras(complete bool) {
	s.previous = s.previous[:0]
	if !complete {
		return
	}
	for i := range s.extra {
		if !s.waits(int(s.extra[i].root)) {
			s.previous = append(s.previous, s.extra[i].camera)
		}
	}
}
