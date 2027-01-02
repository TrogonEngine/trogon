package crowd

import (
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// A foot straddles a 12 cm riser. In one direction the ball reaches
// the upper step and in the other the heel does.
type riser struct{ axis int }

func (r riser) Height(x, z float32) (float32, bool) {
	if r.axis == 0 && x >= 0 || r.axis == 2 && z >= 0 {
		return .12, true
	}
	return 0, true
}

func TestStepSupport(t *testing.T) {
	people, err := person.Make()
	if err != nil {
		t.Fatal(err)
	}
	poser, err := people.Poser()
	if err != nil {
		t.Fatal(err)
	}
	foot := slices.IndexFunc(people.Rig.Joints, func(j presence.Joint) bool { return j.Name == "foot.l" })
	pose := make([]world.GlobalTransform, len(people.Rig.Joints))
	p := &Plugin{places: &places{}}
	at := State{Walkers: make([]Walker, People), Agents: make([]nav.Agent, People)}
	for _, i := range []int{0, 1, 2} {
		for _, yaw := range []float64{0, math.Pi / 2, math.Pi, -math.Pi / 2} {
			ground := riser{axis: 2}
			if math.Abs(yaw) == math.Pi/2 {
				ground.axis = 0
			}
			point := nav.Point{X: -.032, Z: -.032}
			at.Agents[i].Position = point
			w := &at.Walkers[i]
			w.Walk, w.Yaw = 1, yaw
			w.stand(point, size(i))
			scale := float32(size(i))
			body := world.Transform{Position: mgl32.Vec3{float32(point.X), 0, float32(point.Z)}, Rotation: tour.Heading(yaw), Scale: mgl32.Vec3{scale, scale, scale}}
			for _, part := range []float64{.01, .2, .4, .58} {
				w.Part = part
				m := p.moment(&at, ground, i, &presence.Character{}, 60)
				poser.Pose(pose, body, i, &m)
				// Measure actual joints, independently of the contact estimator.
				above := func(j int, v mgl32.Vec3) float32 {
					xyz := pose[j].Rotation.Rotate(v.Mul(scale)).Add(pose[j].Position)
					h, _ := ground.Height(xyz[0], xyz[2])
					return xyz[1] - h
				}
				heel := above(foot, mgl32.Vec3{0, -person.Ankle, -.06})
				ball := above(foot+1, mgl32.Vec3{0, -.022, 0})
				if gap := min(heel, ball); !(gap >= -.001 && gap <= .001) {
					t.Errorf("scale %g yaw %.3f phase %g: heel and ball %g, %g metres over ground", scale, yaw, part, heel, ball)
				}
			}
		}
	}
}
