package gfx

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestPoseMat4(t *testing.T) {
	p := Pose{Position: mgl32.Vec3{1, 2, 3}, Rotation: mgl32.QuatRotate(math.Pi/2, mgl32.Vec3{0, 1, 0}), Scale: 2}
	want := mgl32.Translate3D(1, 2, 3).Mul4(mgl32.HomogRotate3DY(math.Pi / 2)).Mul4(mgl32.Scale3D(2, 2, 2))
	got := p.Mat4()
	for i := range got {
		if math.Abs(float64(got[i]-want[i])) > 1e-6 {
			t.Fatalf("Mat4 = %v, want %v", got, want)
		}
	}
}

func TestInterpolatedBlend(t *testing.T) {
	s := NewInterpolated(IdentityPose())
	next := IdentityPose()
	next.Position = mgl32.Vec3{4, 0, 0}
	next.Rotation = mgl32.QuatRotate(math.Pi/2, mgl32.Vec3{0, 0, 1})
	next.Scale = 3
	s.Step(next)
	if got := s.Pose(0); got != s.Prev {
		t.Fatalf("alpha 0 = %+v, want Prev", got)
	}
	if got := s.Pose(1); got != s.Curr {
		t.Fatalf("alpha 1 = %+v, want Curr", got)
	}
	mid := s.Pose(0.25)
	if mid.Position[0] != 1 || mid.Scale != 1.5 {
		t.Fatalf("alpha 0.25 = %+v", mid)
	}
	if a := mid.Rotation.Len(); math.Abs(float64(a)-1) > 1e-6 {
		t.Fatalf("blended rotation is not unit: %v", a)
	}
	// A teleport is drawn at its new place at every alpha until the next
	// step.
	s.Warp(Pose{Position: mgl32.Vec3{100, 0, 0}, Rotation: mgl32.QuatIdent(), Scale: 1})
	if got := s.Pose(0.5).Position[0]; got != 100 {
		t.Fatalf("teleported object drawn at x = %v", got)
	}
	s.Step(s.Curr)
	if s.Teleport {
		t.Fatal("Step did not clear Teleport")
	}
}

func TestLerpPoseShorterArc(t *testing.T) {
	a := IdentityPose()
	b := IdentityPose()
	b.Rotation = mgl32.QuatIdent().Scale(-1) // the same rotation, other sign
	if got := LerpPose(a, b, 0.5).Rotation; math.Abs(float64(got.W-1)) > 1e-6 || got.V.Len() > 1e-6 {
		t.Fatalf("blend of q and -q = %v, want identity", got)
	}
}

func TestPacketsSwap(t *testing.T) {
	var p Packets
	if _, ok := p.Front(); ok {
		t.Fatal("front before any publish")
	}
	p.Back().Instances = append(p.Back().Instances, Instance{Mesh: 1})
	p.Back().Frame = 7
	p.Publish()
	front, ok := p.Front()
	if !ok || front.Frame != 7 || len(front.Instances) != 1 {
		t.Fatalf("front %+v", front)
	}
	if back := p.Back(); back == front || back.Frame != 0 || len(back.Instances) != 0 {
		t.Fatalf("back %+v is not an empty, separate packet", back)
	}
	p.Back().Instances = append(p.Back().Instances, Instance{Mesh: 2}, Instance{Mesh: 3})
	if len(front.Instances) != 1 {
		t.Fatal("filling the back changed the front")
	}
	p.Publish()
	if f, _ := p.Front(); len(f.Instances) != 2 || p.Published() != 2 {
		t.Fatalf("second publish: %+v", f)
	}
	if testing.AllocsPerRun(100, func() {
		p.Back().Instances = append(p.Back().Instances, Instance{}, Instance{})
		p.Publish()
	}) != 0 {
		t.Fatal("publishing allocates once the buffers have grown")
	}
}

// TestPacketsExtract: a frame extracts when nothing was published, when it
// ran a tick, after Invalidate, or when a change source reports a change;
// otherwise Publish keeps the front packet. The first call of a frame
// decides for the whole frame.
func TestPacketsExtract(t *testing.T) {
	var p Packets
	changed, asked := false, 0
	p.AddChangeSource(func(core.FrameTime) bool { asked++; return changed })
	frame := uint64(0)
	run := func(ticks int, fill bool) bool {
		frame++
		ft := core.FrameTime{Frame: frame, Ticks: ticks}
		ok := p.Extract(ft)
		if p.Extract(ft) != ok {
			t.Fatal("a second Extract in one frame answered differently")
		}
		if ok && fill {
			p.Back().Instances = append(p.Back().Instances, Instance{Mesh: MeshID(frame)})
		}
		p.Publish()
		return ok
	}
	if !run(0, true) {
		t.Fatal("the first frame did not extract")
	}
	if !run(1, true) || asked != 0 {
		t.Fatalf("a frame with a tick did not extract, or asked the sources (%d)", asked)
	}
	front, _ := p.Front()
	if run(0, true) || asked != 1 {
		t.Fatal("a zero-tick frame with no change extracted")
	}
	if f, _ := p.Front(); f != front || f.Instances[0].Mesh != 2 || p.Reused() != 1 || p.Published() != 2 {
		t.Fatalf("the skipped frame did not keep the front packet: %+v", f)
	}
	changed = true
	if !run(0, true) {
		t.Fatal("a zero-tick frame with a change did not extract")
	}
	changed = false
	p.Invalidate()
	if !run(0, true) {
		t.Fatal("a zero-tick frame after Invalidate did not extract")
	}
	if run(0, true) {
		t.Fatal("Invalidate lasted beyond one publish")
	}
	// A frame where nobody asks publishes what was written, as before.
	frame++
	p.Back().Instances = append(p.Back().Instances[:0], Instance{Mesh: 99})
	p.Publish()
	if f, _ := p.Front(); f.Instances[0].Mesh != 99 {
		t.Fatal("a frame without Extract was not published")
	}
	if n := testing.AllocsPerRun(100, func() { run(0, false) }); n != 0 {
		t.Fatalf("a skipped frame allocates %v times", n)
	}
}
