package gfx

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
)

// Fragment is an authored rigid piece. Local maps its mesh coordinates
// into the intact model at the break, defaulting to identity. The second
// submesh represents the newly exposed cut. Kick and Spin are world-space
// changes to the inherited linear and angular velocity.
type Fragment struct {
	Mesh               MeshID
	Local              mgl32.Mat4
	Exterior, Interior MaterialID
	Kick, Spin         mgl32.Vec3
}

// Fracture switches one rigid instance to pre-cut mesh particles. Parent
// contains the pose at the break, Velocity is that of its pivot, and
// AngularVelocity is in world radians per second.
type Fracture struct {
	Parent                                  Instance
	Pieces                                  []Fragment
	Tick                                    uint64
	Lifetime                                uint32
	Velocity, AngularVelocity, Acceleration mgl32.Vec3
}

// Append emits either the intact parent or the moving fragments into a
// fresh frame. Supply the animated intact pose before the fracture tick.
func (f *Fracture) Append(p *FramePacket) error {
	if p == nil || f.Parent.Mesh == 0 || len(f.Pieces) == 0 || f.Lifetime == 0 || f.Lifetime > 1<<24 || f.Parent.Palette != 0 || f.Parent.Morphs.Count != 0 {
		return fmt.Errorf("gfx: invalid rigid fracture")
	}
	if p.Tick < f.Tick {
		p.Instances = append(p.Instances, f.Parent)
		return nil
	}
	if p.Tick-f.Tick >= uint64(f.Lifetime) {
		return nil
	}
	for i, piece := range f.Pieces {
		if piece.Mesh == 0 {
			return fmt.Errorf("gfx: fracture piece %d has no mesh", i)
		}
	}
	pivot := f.Parent.Transform.Col(3).Vec3()
	for i, piece := range f.Pieces {
		local := piece.Local
		if local == (mgl32.Mat4{}) {
			local = mgl32.Ident4()
		}
		model := f.Parent.Transform.Mul4(local)
		origin := model.Col(3).Vec3()
		v := f.Velocity.Add(f.AngularVelocity.Cross(origin.Sub(pivot))).Add(piece.Kick)
		mat := f.Parent.Material
		if piece.Exterior != 0 {
			mat = piece.Exterior
		}
		e := GPUEmitter{Count: 1, Seed: uint32(i + 1), StartTick: f.Tick, Burst: true, Lifetime: f.Lifetime,
			Mesh: piece.Mesh, Material: mat, MeshBasis: model.Mat3(), AngularVelocity: f.AngularVelocity.Add(piece.Spin),
			Origin: origin, Velocity: v, Acceleration: f.Acceleration, Color: f.Parent.Color,
			Start: mgl32.Vec2{1, 1}, End: mgl32.Vec2{1, 1}, PreserveOpacity: true}
		e.Submaterials[1] = piece.Interior
		p.GPUEmitters = append(p.GPUEmitters, e)
	}
	return nil
}
