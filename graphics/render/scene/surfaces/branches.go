package surfaces

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Branch describes a limb from the pivot at its local origin to Tip.
// Parent is one-based and must precede its children. Zero means rooted.
// Rest.Transform is relative to the parent. Both detail meshes share a pivot.
type Branch struct {
	Parent      int
	Rest        gfx.Instance
	FarMesh     gfx.MeshID
	FarMaterial gfx.MaterialID
	Tip         mgl32.Vec3
	// Angular stiffness in Nm/rad. Yield and Strength are torques in Nm.
	// Zero Yield disables permanent set, zero Strength prevents fracture.
	Stiffness, Yield, Strength float32
	// Persistent state. Bend and Set are world-space rotation vectors.
	World           mgl32.Mat4
	Bend, Set       mgl32.Vec3
	Damage          float32
	Broken, Settled bool
	Velocity, Spin  mgl32.Vec3
	force, torque   mgl32.Vec3
}

type BranchTree struct {
	Branches []Branch
}

func turnBranch(m mgl32.Mat4, rotation mgl32.Vec3) mgl32.Mat4 {
	angle := rotation.Len()
	if angle < 1e-7 {
		return m
	}
	origin := m.Col(3)
	m = mgl32.HomogRotate3D(angle, rotation.Mul(1/angle)).Mul4(m)
	m.SetCol(3, origin)
	return m
}

func (t *BranchTree) pose() {
	for i := range t.Branches {
		b := &t.Branches[i]
		if b.Broken {
			continue
		}
		m := b.Rest.Transform
		if b.Parent > 0 {
			m = t.Branches[b.Parent-1].World.Mul4(m)
		}
		b.World = turnBranch(m, b.Bend)
	}
}

// Step applies world-space tip forces in newtons. Nil unloads the tree.
// A separating joint keeps its last pose, children and motion IDs. It no
// longer transmits torque to its former parent on subsequent steps.
func (t *BranchTree) Step(seconds float32, forces []mgl32.Vec3, ground LeafGround) error {
	if !(seconds >= 0 && seconds <= math.MaxFloat32) || len(forces) != 0 && len(forces) != len(t.Branches) {
		return errors.New("surfaces: invalid branch time or forces")
	}
	for i := range t.Branches {
		b := &t.Branches[i]
		if b.Parent < 0 || b.Parent > i || !(b.Stiffness > 0 && b.Yield >= 0 && b.Strength >= 0) {
			return errors.New("surfaces: invalid branch hierarchy or material")
		}
		b.force, b.torque = mgl32.Vec3{}, mgl32.Vec3{}
	}
	t.pose()
	if seconds == 0 {
		return nil
	}
	for i := len(t.Branches) - 1; i >= 0; i-- {
		b := &t.Branches[i]
		if b.Broken {
			continue
		}
		if len(forces) != 0 {
			b.force = b.force.Add(forces[i])
			arm := b.World.Mul4x1(b.Tip.Vec4(0)).Vec3()
			b.torque = b.torque.Add(arm.Cross(forces[i]))
		}
		if b.Parent > 0 {
			parent := &t.Branches[b.Parent-1]
			lever := b.World.Col(3).Sub(parent.World.Col(3)).Vec3()
			parent.force = parent.force.Add(b.force)
			parent.torque = parent.torque.Add(b.torque).Add(lever.Cross(b.force))
		}
	}
	relax := float32(-math.Expm1(-9 * float64(seconds)))
	for i := range t.Branches {
		b := &t.Branches[i]
		if b.Broken {
			b.fall(seconds, ground)
			continue
		}
		torque := b.torque.Len()
		if b.Strength > 0 {
			ratio := torque / b.Strength
			stress := max(0, ratio-.35)
			b.Damage = min(1, b.Damage+seconds*stress*stress)
			if ratio >= 1 || b.Damage >= 1 {
				b.Broken, b.Damage = true, 1
				b.Spin = b.torque.Mul(2 / max(.01, torque))
				continue
			}
		}
		if b.Yield > 0 && torque > b.Yield {
			b.Set = b.Set.Add(b.torque.Mul((1 - b.Yield/torque) * seconds * .32 / b.Stiffness))
			if n := b.Set.Len(); n > .7 {
				b.Set = b.Set.Mul(.7 / n)
			}
		}
		target := b.Set.Add(b.torque.Mul(1 / b.Stiffness))
		if n := target.Len(); n > 1.3 {
			target = target.Mul(1.3 / n)
		}
		b.Bend = b.Bend.Add(target.Sub(b.Bend).Mul(relax))
		if b.Bend.Sub(target).LenSqr() < 1e-10 {
			b.Bend = target
		}
	}
	t.pose()
	return nil
}

func (b *Branch) fall(dt float32, ground LeafGround) {
	if b.Settled {
		return
	}
	m := turnBranch(b.World, b.Spin.Mul(dt))
	pos := m.Col(3).Vec3().Add(b.Velocity.Mul(dt))
	pos[1] -= 4.905 * dt * dt
	b.Velocity[1] -= 9.81 * dt
	tip := m.Mul4x1(b.Tip.Vec4(0)).Vec3().Add(pos)
	lift := float32(-math.MaxFloat32)
	for _, p := range []mgl32.Vec3{pos, tip} {
		h := float32(0)
		if ground != nil {
			h, _, _ = ground(p[0], p[2])
		}
		lift = max(lift, h-p[1])
	}
	if lift >= 0 {
		pos[1] += lift
		b.Settled = true
		b.Velocity, b.Spin = mgl32.Vec3{}, mgl32.Vec3{}
	}
	m.SetCol(3, pos.Vec4(1))
	b.World = m
}

// Append shares the simulated transforms across detail changes, visible
// geometry and shadow casters. Call Step(0,nil,nil) for the initial pose.
func (t *BranchTree) Append(p *gfx.FramePacket, far bool) {
	for i := range t.Branches {
		b := &t.Branches[i]
		instance := b.Rest
		if far && b.FarMesh != 0 {
			instance.Mesh, instance.Material = b.FarMesh, b.FarMaterial
		}
		instance.Transform = b.World
		if instance.Mesh != 0 {
			p.Instances = append(p.Instances, instance)
		}
	}
}
