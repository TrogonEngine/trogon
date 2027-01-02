package crowd_test

import (
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/crowd"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// spread is where most of many measurements are.
type spread []float64

func (s spread) at(part float64) float64 {
	slices.Sort(s)
	return s[min(int(part*float64(len(s))), len(s)-1)]
}

// TestFeet measures what is drawn, at the joints: how far the ball of a foot
// moves while it is on the ground, and how far the sole is from the ground
// then.
func TestFeet(t *testing.T) {
	t.Parallel()
	g := start(t, setup{seed: 42})
	feet := [2]int{g.joint(t, "foot.l"), g.joint(t, "foot.r")}
	cast, _ := presence.Of(g.w)
	at := func(e world.Entity) world.GlobalTransform {
		return *g.s.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform)
	}
	over := func(p mgl32.Vec3) float64 {
		h, _ := g.land.Height(p[0], p[2])
		return float64(p[1] - h)
	}
	var slide, gap, sink spread
	var down [crowd.People][2]bool
	var first [crowd.People][2]mgl32.Vec3
	var joints []world.Entity
	for g.at.Scene.Act != crowd.ActOver {
		g.tick()
		for i := range crowd.People {
			joints = cast.Joints(crowd.PersonID(i), joints[:0])
			if joints[0].IsZero() {
				continue
			}
			size := g.place(i).Scale[0]
			for k, j := range feet {
				w := &g.at.Walkers[i]
				part := math.Mod(w.Part+.5*float64(k), 1)
				if part >= person.Duty || g.at.Tick < 10 {
					down[i][k] = false
					continue
				}
				foot, toe := at(joints[j]), at(joints[j+1])
				point := func(of world.GlobalTransform, p mgl32.Vec3) mgl32.Vec3 {
					return of.Rotation.Rotate(p.Mul(size)).Add(of.Position)
				}
				heel, ball := point(foot, mgl32.Vec3{0, -person.Ankle, -.06}), point(toe, mgl32.Vec3{0, -.022, 0})
				// The lowest of the two carries the weight.
				low := min(over(heel), over(ball))
				gap, sink = append(gap, max(low, 0)), append(sink, max(-low, 0))
				if flat := part > .17*person.Duty; !flat {
					down[i][k] = false
					continue // it rolls over the heel, which the ball does not
				}
				if !down[i][k] {
					down[i][k], first[i][k] = true, ball
				}
				d := ball.Sub(first[i][k])
				slide = append(slide, math.Hypot(float64(d[0]), float64(d[2])))
			}
		}
	}
	mm := func(s spread) [3]float64 { return [3]float64{s.at(.5) * 1000, s.at(.99) * 1000, s.at(1) * 1000} }
	sl, ga, si := mm(slide), mm(gap), mm(sink)
	t.Logf("median, 99 %% and most, in mm, of %d feet on the ground: slide %.2f, over the ground %.2f, in the ground %.2f", len(slide), sl, ga, si)
	for _, c := range []struct {
		what        string
		got         [3]float64
		most, worst float64 // 99 % of them, and all
	}{{"slide", sl, 5, 60}, {"float", ga, 15, 60}, {"sink", si, 15, 60}} {
		if c.got[1] > c.most || c.got[2] > c.worst {
			t.Errorf("feet %s by %.1f mm, 99 %% of them by less than %.1f; want %.0f and %.0f", c.what, c.got[2], c.got[1], c.worst, c.most)
		}
	}
}

// joint is the index of a joint in the rig.
func (g *game) joint(t testing.TB, name string) int {
	t.Helper()
	p, err := everyone()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(p.Rig.Joints, func(j presence.Joint) bool { return j.Name == name })
	if i < 0 {
		t.Fatalf("no joint %s", name)
	}
	return i
}
