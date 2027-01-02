package map2d

import (
	"encoding/binary"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
	"github.com/trogonengine/trogon/simulation/physics/flat"
)

// PushForce is the player's maximum push on a movable tile, in newtons.
const PushForce = 600

// Remember what Play wrote so that a quaternion round trip never wakes
// a sleeping body and initial velocity is applied only once.
type bodyInput struct {
	settings Body
	rotation mgl32.Quat
}

func (r *Run) syncBody(st world.Store, f flat.Collider) error {
	e, _ := st.Lookup(f.ID)
	cfg := GetBody(st, e)
	col := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
	g := st.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform)
	b := cfg.makeBody(f, col, *g)
	old, ok := r.space.Body(f.ID)
	if !ok {
		r.space.Remove(f.ID) // an ordinary tile may have become dynamic
		return r.space.AddBody(b)
	}
	prev := r.previous[f.ID]
	if prev.rotation == st.Get(e, world.TransformComponentID).(*world.Transform).Rotation {
		b.Rotation = old.Rotation
	}
	if cfg.VelocityX == prev.settings.VelocityX {
		b.Velocity[0] = old.Velocity[0]
	}
	if cfg.VelocityY == prev.settings.VelocityY {
		b.Velocity[1] = old.Velocity[1]
	}
	if cfg.AngularVelocity == prev.settings.AngularVelocity && cfg.FixedRotation == prev.settings.FixedRotation {
		b.AngularVelocity = old.AngularVelocity
	}
	b.Sleeping = old.Sleeping
	if b == old {
		return nil
	}
	return r.space.SetBody(b)
}

// writeBodies updates only the Play transforms. Keep static map hashes
// unchanged and append dynamic state in stable entity order.
func (r *Run) writeBodies(st world.Store) {
	if len(r.m.Bodies) == 0 {
		return
	}
	r.buf = binary.LittleEndian.AppendUint32(r.buf, uint32(len(r.m.Bodies)))
	for _, id := range r.m.Bodies {
		b, _ := r.space.Body(id)
		e, _ := st.Lookup(id)
		tr := st.Get(e, world.TransformComponentID).(*world.Transform)
		tr.Position[0], tr.Position[1] = b.Position[0], b.Position[1]
		s, c := exact.Sincos(float64(b.Rotation) * .5)
		tr.Rotation = mgl32.Quat{W: float32(c), V: mgl32.Vec3{0, 0, float32(s)}}
		r.previous[id] = bodyInput{GetBody(st, e), tr.Rotation}
		r.buf = append(r.buf, id[:]...)
		for _, v := range [...]float32{b.Position[0], b.Position[1], b.Rotation, b.Velocity[0], b.Velocity[1], b.AngularVelocity} {
			r.buf = binary.LittleEndian.AppendUint32(r.buf, math.Float32bits(v))
		}
	}
}
