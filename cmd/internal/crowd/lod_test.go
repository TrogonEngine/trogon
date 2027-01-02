package crowd_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/crowd"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/testing/trogontest"
)

// Follow the same walker away and back. A small view reaches the pose
// sampling threshold without leaving the world.
func TestCrowdLOD(t *testing.T) {
	g := start(t, setup{seed: 42, free: true})
	packets := g.app.MustResource[*gfx.Packets]()
	var body gfx.Instance
	step := func(distance float32) []mgl32.Mat4 {
		t.Helper()
		at := g.place(0).Position
		g.look(at.Add(mgl32.Vec3{0, 0, distance}), at, .7)
		g.tick()
		p, ok := packets.Front()
		if !ok {
			return nil
		}
		seen := map[uuid.UUID]bool{}
		var current gfx.Instance
		for _, in := range p.Instances {
			if in.Palette == 0 {
				continue
			}
			e, ok := g.s.Lookup(in.Entity)
			if !ok {
				t.Fatal("missing skinned part")
			}
			piece := g.s.Get(e, presence.PieceComponentID).(*presence.Piece)
			if !strings.HasPrefix(piece.Name.String(), "body.") {
				continue
			}
			seen[piece.Character] = true
			if piece.Character == crowd.PersonID(0) {
				current = in
			}
		}
		if len(seen) != crowd.People || current.Palette == 0 {
			return nil
		}
		if current.MotionID == 0 || body.MotionID != 0 && current.MotionID != body.MotionID {
			t.Fatalf("walker motion ID changed from %d to %d", body.MotionID, current.MotionID)
		}
		body = current
		pal := p.Palettes[current.Palette-1]
		return slices.Clone(p.Joints[pal.First : pal.First+pal.Count])
	}
	const near, far = .35, 16
	// The crowd's meshes load on other goroutines: step until they are
	// drawn, not a fixed number of ticks.
	trogontest.Until(t, "crowd loaded", func() bool { return step(near) != nil && g.at.Tick >= 60 })

	distinct := func(pose []mgl32.Mat4) int {
		seen := map[mgl32.Mat4]bool{}
		for _, m := range pose {
			seen[m] = true
		}
		return len(seen)
	}
	previous := step(near)
	if len(previous) == 0 {
		t.Fatal("crowd did not finish loading")
	}
	detail := distinct(previous)
	changes := 0
	for range 18 {
		pose := step(far)
		if len(pose) == 0 {
			t.Fatal("lost a distant walker")
		}
		if !slices.Equal(previous, pose) {
			changes++
		}
		previous = pose
	}
	t.Logf("far pose changed %d times in 18 ticks, distinct joints near %d, far %d", changes, detail, distinct(previous))
	if changes < 2 || changes > 4 || distinct(previous) >= detail {
		t.Error("distant walker should update every six ticks with fewer independent joints")
	}
	farDetail := distinct(previous)
	for range 6 {
		pose := step(near)
		if distinct(pose) <= farDetail || slices.Equal(previous, pose) {
			t.Fatal("close-up retained a stale pose or lost a walker")
		}
		previous = pose
	}

	// Replay just the uploaded skinned body at 1080p. Count indices
	// submitted to the device, including after a return to full detail.
	p, _ := packets.Front()
	frame := gfx.FramePacket{
		Views: []gfx.View{{
			Width: 1920, Height: 1080,
			View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(.7, 16.0/9, .1),
		}},
		Instances: []gfx.Instance{body}, Palettes: p.Palettes, Joints: p.Joints,
	}
	r := g.app.MustResource[gfx.Renderer]()
	dev := r.Device().(*null.Device)
	draw := func(distance float32) uint32 {
		t.Helper()
		frame.Instances[0].Transform = mgl32.Translate3D(0, -.9, -distance)
		if err := r.Render(&frame); err != nil {
			t.Fatal(err)
		}
		var n uint32
		for _, c := range dev.LastSubmit().Cmds {
			if c.Op == gfx.OpDrawIndexed {
				n = max(n, c.Count)
			}
		}
		if n == 0 {
			t.Fatal("no body geometry")
		}
		return n
	}
	full := draw(1)
	last := full
	for _, distance := range []float32{6, 18, 55, 100} {
		n := draw(distance)
		t.Logf("%g m: %d indices, full %d", distance, n, full)
		if n > last {
			t.Errorf("detail increased at %g m", distance)
		}
		last = n
	}
	if last >= full || draw(1) != full {
		t.Error("skinned body did not reduce and restore geometry")
	}
}
