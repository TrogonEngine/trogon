package crowd_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/crowd"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// In the close-up the speaker stands still in front of the camera, with the
// face to it, speaks, gestures and blinks. Then it walks on.
func TestCloseUp(t *testing.T) {
	t.Parallel()
	for _, seed := range []uint64{42, 1, 7} {
		g := start(t, setup{seed: seed})
		cast, _ := presence.Of(g.w)
		people, _ := everyone()
		head, hand := g.joint(t, "head"), g.joint(t, "hand.r")
		joint := func(i int) world.GlobalTransform {
			return *g.s.Get(cast.Joints(crowd.PersonID(0), nil)[i], world.GlobalTransformComponentID).(*world.GlobalTransform)
		}
		for g.at.Scene.Act != crowd.ActSay {
			g.tick()
		}
		g.tick()
		from := g.place(0).Position
		var face characters.Frame
		var open, shut float64
		var high, low = float32(math.Inf(-1)), float32(math.Inf(1))
		ticks, seen := 0, 0
		for ; g.at.Scene.Act == crowd.ActSay; ticks++ {
			cam, _ := g.s.Lookup(crowd.CameraID())
			eye := g.s.Get(cam, world.TransformComponentID).(*world.Transform).Position
			fov := g.s.Get(cam, gfx.CameraComponentID).(*gfx.Camera).FovY
			g.checkForeground(t, seed, eye.Sub(from), fov)
			at := joint(head)
			to := eye.Sub(at.Position)
			if d := to.Len(); d < .8 || d > 2 {
				t.Fatalf("seed %d: the camera is %.2f m from the head", seed, d)
			}
			if ahead := at.Rotation.Rotate(mgl32.Vec3{0, 0, 1}); ahead.Dot(to.Normalize()) > math.Sqrt2/2 {
				seen++
			}
			if d := g.place(0).Position.Sub(from).Len(); d > .05 {
				t.Fatalf("seed %d: the speaker walks %.2f m", seed, d)
			}
			if cast.Frame(crowd.PersonID(0), &face) {
				open = max(open, people.Opening(face.Weights))
				for _, w := range face.Weights {
					if w.Morph == "blink" {
						shut = max(shut, w.Value)
					}
				}
			}
			y := joint(hand).Position[1] - from[1]
			high, low = max(high, y), min(low, y)
			g.tick()
		}
		t.Logf("seed %d: %d ticks, face to the camera in %d; lips to %.0f mm, hand from %.2f to %.2f m", seed, ticks, seen, open*1000, low, high)
		if part := float64(seen) / float64(ticks); part < .95 {
			t.Errorf("seed %d: the face is to the camera only %.0f %% of the time", seed, part*100)
		}
		if open < .012 || shut < .9 || high-low < .3 {
			t.Errorf("seed %d: lips %.3f m, lids %.2f, hand moves %.2f m", seed, open, shut, high-low)
		}
		for range 300 {
			g.tick()
		}
		if d := g.place(0).Position.Sub(from).Len(); d < 1 || g.at.Agents[0].State == nav.Idle {
			t.Errorf("seed %d: five seconds after, the speaker is %.2f m away", seed, d)
		}
	}
}

// Check the whole 16:9 shot, allowing each walker room for their shoulders.
// People passing behind the speaker belong in the background.
func (g *game) checkForeground(t *testing.T, seed uint64, toEye mgl32.Vec3, fov float32) {
	t.Helper()
	dx, dz := float64(toEye[0]), float64(toEye[2])
	d := math.Hypot(dx, dz)
	dx, dz = dx/d, dz/d
	slope := math.Tan(float64(fov)/2) * 16 / 9
	from := g.at.Agents[0].Position
	for i := 1; i < crowd.People; i++ {
		a := g.at.Agents[i]
		x, z := a.Position.X-from.X, a.Position.Z-from.Z
		ahead := dx*x + dz*z
		if ahead < 0 || ahead > d {
			continue
		}
		gap := math.Abs(dz*x-dx*z) - (d-ahead)*slope
		if gap < a.Radius {
			t.Fatalf("seed %d tick %d: walker %d is %.3f m clear of the shot, needs %.3f m", seed, g.at.Tick, i, gap, a.Radius)
		}
	}
}
