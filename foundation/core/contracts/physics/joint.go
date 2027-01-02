package physics

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Attach sets what the joint says about the other end so that it is at rest
// with its entity at self and Other at other, the world being
// [world.IdentityGlobal]: Rest, and OtherAnchor to where Anchor is. The
// anchors of a distance joint are apart, so that keeps both, and takes the
// distance between them for Length, Min and Max. It refuses another end that
// is scaled to 0 on an axis.
func (j *Joint) Attach(self, other world.GlobalTransform) error {
	at := func(g world.GlobalTransform, p mgl32.Vec3) world.GlobalTransform {
		return world.Compose(g, world.Transform{Position: p, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}})
	}
	here := at(self, j.Anchor)
	local, _, err := world.KeepWorld(other, here)
	if err != nil {
		return err
	}
	j.Rest = local.Rotation
	if j.Kind != JointDistance {
		j.OtherAnchor = local.Position
		return nil
	}
	d := here.Position.Sub(at(other, j.OtherAnchor).Position)
	// Vec3.Len is not the same on every processor.
	j.Length = float32(math.Sqrt(float64(float32(d[0]*d[0]) + float32(d[1]*d[1]) + float32(d[2]*d[2]))))
	j.Min, j.Max = j.Length, j.Length
	return nil
}
