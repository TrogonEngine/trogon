// The overlay substitutes a height sampler for the terrain argument to
// moment and stands. The stride, foot sampling and pose solver are the SDK's.
package crowd

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/characters/presence"
	"github.com/trogonengine/core/contracts/world"
	nav "github.com/trogonengine/navigation"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
)

type profile string

func (p profile) Height(x, z float32) (float32, bool) {
	switch p {
	case "ramp":
		return .15 * z, true
	case "step":
		if z >= 0 {
			return .12, true
		}
		return 0, true
	case "edge":
		return min(z, 0) * .16, true // grade break at the patch edge
	}
	panic("unknown profile")
}

type sample struct {
	Terrain                                             profile
	Tick, Foot                                          int
	Phase                                               string
	Part, Gap, Slide, Pelvis, BodyZ, Ground, FlatPelvis float64
}

func TestStridePhases(t *testing.T) {
	people, err := person.Make()
	if err != nil {
		t.Fatal(err)
	}
	poser, err := people.Poser()
	if err != nil {
		t.Fatal(err)
	}
	index := func(name string) int {
		return slices.IndexFunc(people.Rig.Joints, func(j presence.Joint) bool { return j.Name == name })
	}
	hips, feet := index("hips"), [2]int{index("foot.l"), index("foot.r")}
	joints := make([]world.GlobalTransform, len(people.Rig.Joints))
	level := make([]world.GlobalTransform, len(joints))
	file, err := os.Create(filepath.Join(os.Getenv("TROGON_STRIDE_OUT"), "steps.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(file)
	p := &Plugin{places: &places{}}
	for _, ground := range []profile{"ramp", "step", "edge"} {
		at := State{Walkers: make([]Walker, 1), Agents: make([]nav.Agent, 1)}
		w, a := &at.Walkers[0], &at.Agents[0]
		a.Position.Z = -4.6
		w.stand(a.Position, 1)
		a.Velocity.Z = 1.3
		var anchor [2]mgl32.Vec3
		var prior [2]string
		for tick := 1; tick <= 420; tick++ {
			at.Tick = uint64(tick)
			a.Position.Z += a.Velocity.Z / 60
			w.step(1.0/60, a.Position, a.Velocity, 0, 1)
			body := p.stands(&at, ground, 0)
			m := p.moment(&at, ground, 0, &presence.Character{}, 60)
			poser.Pose(joints, body, 0, &m)
			flat := m
			for k := range flat.Soles {
				flat.Soles[k].Height = 0
				flat.Soles[k].Normal = mgl32.Vec3{0, 1, 0}
			}
			poser.Pose(level, body, 0, &flat)
			if tick <= 60 {
				continue
			}
			for k, j := range feet {
				part := w.part(k)
				phase := "landing"
				switch {
				case part >= person.Duty:
					phase = "swing"
				case part >= .52*person.Duty:
					phase = "roll"
				case part >= .16*person.Duty:
					phase = "support"
				}
				point := func(j int, v mgl32.Vec3) mgl32.Vec3 { return joints[j].Rotation.Rotate(v).Add(joints[j].Position) }
				heel := point(j, mgl32.Vec3{0, -person.Ankle, -.06})
				ball := point(j+1, mgl32.Vec3{0, -.022, 0})
				above := func(v mgl32.Vec3) float64 { h, _ := ground.Height(v[0], v[2]); return float64(v[1] - h) }
				low := min(above(heel), above(ball))
				contact := ball
				if phase == "landing" {
					contact = heel
				}
				// Follow the same anchor through support and toe roll.
				if prior[k] == "" || phase != prior[k] && !(phase == "roll" && prior[k] == "support") {
					anchor[k] = contact
				}
				prior[k] = phase
				d := contact.Sub(anchor[k])
				row := sample{Terrain: ground, Tick: tick, Foot: k, Phase: phase, Part: part, Gap: low, Slide: math.Hypot(float64(d[0]), float64(d[2])),
					Pelvis: float64(joints[hips].Position[1] - body.Position[1]), FlatPelvis: float64(level[hips].Position[1] - body.Position[1]),
					BodyZ: float64(body.Position[2]), Ground: float64(body.Position[1])}
				if err := enc.Encode(row); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
