package map2d

import (
	"fmt"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/simulation/physics/flat"
)

// Body makes a solid root collider a movable object in a 2D run.
// Velocity is the initial velocity. Read [Run.Body] for the live state.
//
//god3:component name=map2d.body id=201 version=1
type Body struct {
	Dynamic         bool    `god3:"id=1,name=dynamic,class=authored"`
	Mass            float32 `god3:"id=2,name=mass,class=authored,min=0.000001,unit=kg"`
	VelocityX       float32 `god3:"id=3,name=velocity_x,class=authored,unit=m/s"`
	VelocityY       float32 `god3:"id=4,name=velocity_y,class=authored,unit=m/s"`
	Friction        float32 `god3:"id=5,name=friction,class=authored,min=0"`
	Restitution     float32 `god3:"id=6,name=restitution,class=authored,min=0,max=1"`
	FixedRotation   bool    `god3:"id=7,name=fixed_rotation,class=authored"`
	AngularVelocity float32 `god3:"id=8,name=angular_velocity,class=authored,unit=rad/s"`
}

// DefaultBody leaves the tile static until Dynamic is enabled.
func DefaultBody() Body { return Body{Mass: 10, Friction: .5} }

// GetBody returns the authored settings or [DefaultBody] for an ordinary tile.
func GetBody(st world.Store, e world.Entity) Body {
	if b, ok := st.Get(e, BodyComponentID).(*Body); ok {
		return *b
	}
	return DefaultBody()
}

// SetBody adds or edits body settings in one undo step.
func SetBody(d *document.Document, id uuid.UUID, b Body) error {
	const label = "Set 2D body"
	st, _ := world.StoreOf(d.World())
	e, ok := st.Lookup(id)
	if !ok {
		return fmt.Errorf("missing body %s", id)
	}
	if info, ok := st.Get(e, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
		return fmt.Errorf("locked body %s", id)
	}
	if _, role := Bounds(st, e); role != Solid || !st.Has(e, world.TransformComponentID) {
		return fmt.Errorf("body %s needs a solid 2D collider", id)
	}
	g, _ := world.WorldTransform(st, e)
	col := st.Get(e, physics.ColliderComponentID).(*physics.Collider)
	if b.Dynamic {
		if err := checkBody(st, e, col); err != nil {
			return err
		}
	}
	poly, _ := st.Get(e, PolygonComponentID).(*Polygon)
	f, _, _, _, err := tile(id, g, col, poly)
	if err != nil {
		return err
	}
	var space flat.Space
	if err := space.AddBody(b.makeBody(f, col, g)); err != nil {
		return err
	}
	old := GetBody(st, e)
	if old == b {
		return nil
	}
	return editSetting(d, st, e, label, &b)
}

func checkBody(st world.Store, e world.Entity, col *physics.Collider) error {
	id := st.ID(e)
	switch {
	case col == nil || col.Trigger || st.Has(e, physics.CharacterBodyComponentID):
		return fmt.Errorf("dynamic body %s needs a solid collider without a character", id)
	case col.Shape != physics.ShapeBox && col.Shape != physics.ShapeSphere && col.Shape != physics.ShapeCapsule:
		return fmt.Errorf("dynamic body %s needs a box, circle or capsule", id)
	case col.Motion != physics.MotionStatic || OneWay(st, e):
		return fmt.Errorf("dynamic body %s cannot be kinematic or one-way", id)
	case st.Has(e, world.ParentComponentID):
		return fmt.Errorf("dynamic body %s must be a root entity", id)
	}
	return nil
}

func (b Body) makeBody(f flat.Collider, col *physics.Collider, g world.GlobalTransform) flat.Body {
	v := flat.DefaultBody()
	// Keep the transform origin as the body origin, with the scaled
	// collider centre in local space. The solver rotates about its mass.
	v.ID, v.Rotation = f.ID, f.Rotation
	v.Shape = f.Shape.Offset(mgl32.Vec2{col.Center[0] * g.Scale[0], col.Center[1] * g.Scale[1]})
	v.Position = mgl32.Vec2{g.Position[0], g.Position[1]}
	v.Layer, v.Mask = f.Layer, f.Mask
	v.Density, v.Mass, v.Friction, v.Restitution = 0, b.Mass, b.Friction, b.Restitution
	v.Velocity = mgl32.Vec2{b.VelocityX, b.VelocityY}
	v.AngularVelocity, v.FixedRotation = b.AngularVelocity, b.FixedRotation
	return v
}

// Body returns a snapshot of the simulation, including velocity and sleep state.
func (r *Run) Body(id uuid.UUID) (flat.Body, bool) { return r.space.Body(id) }
