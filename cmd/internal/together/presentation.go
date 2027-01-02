package together

import (
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/cmd/internal/tour"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const (
	settle = 100 * time.Millisecond
	snap   = 3 // metres: farther than a player walks in the prediction window
)

// presentation lives on this machine, outside the world's checkpoints.
type presentation struct {
	person tour.Person
	tick   uint64
	feet   mgl32.Vec3
	active bool
	offset mgl32.Vec3
	left   time.Duration
}

// observe compares the two poses of the same tick when rollback reaches
// the present again. Ordinary movement, even over several ticks per frame,
// adds no lag. A join or teleport discards any unfinished correction.
func (v *presentation) observe(tick uint64, feet mgl32.Vec3, active bool) {
	if tick < v.tick {
		return
	}
	d := v.feet.Sub(feet)
	if !active || !v.active || tooFar(d) {
		v.offset, v.left = mgl32.Vec3{}, 0
	} else if tick == v.tick && d != (mgl32.Vec3{}) {
		v.offset, v.left = v.offset.Add(d), settle
		if tooFar(v.offset) {
			v.offset, v.left = mgl32.Vec3{}, 0
		}
	}
	v.tick, v.feet, v.active = tick, feet, active
}

func tooFar(d mgl32.Vec3) bool {
	return float32(d[0]*d[0])+float32(d[1]*d[1])+float32(d[2]*d[2]) > snap*snap
}

// Keep extracting between ticks while a stationary player settles.
func (p *Plugin) smoothing(core.FrameTime) bool {
	for i := range p.cfg.Players {
		if p.views[i].left > 0 {
			return true
		}
	}
	return false
}

// smooth translates both meshes together in the renderer's back packet.
// The camera, collision bodies and every world transform stay as simulated.
func (p *Plugin) smooth(ctx *core.SystemCtx) {
	packets := ctx.MustResource[*gfx.Packets]()
	if !packets.Extract(ctx.Time()) {
		return
	}
	instances := packets.Back().Instances
	for i := range p.cfg.Players {
		v := &p.views[i]
		if v.left == 0 {
			continue
		}
		left := max(0, v.left-ctx.Time().Delta)
		v.offset, v.left = v.offset.Mul(float32(left)/float32(v.left)), left
		for j := range instances {
			m := &instances[j]
			if m.Entity == v.person.Torso || m.Entity == v.person.Visor {
				for axis, d := range v.offset {
					m.Transform[12+axis] += d
				}
			}
		}
	}
}
