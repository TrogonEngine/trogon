package testscene

import (
	"fmt"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// EntityID returns the stable ID of placement i in a world made by [Spawn].
func EntityID(i int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("0193a000-0000-7000-8000-%012x", 0x1000+i)) // i = -1, -2: camera, sun
}

// Spawn adds the scene to s: its objects as entities with
// world.transform, world.name and gfx.mesh_instance, and one entity each
// for the camera (gfx.camera) and the sun (gfx.sun). The store's types
// must include the gfx components (the scene renderer plugin registers
// them).
func Spawn(s world.Store) error {
	if err := spawnCameraAndSun(s); err != nil {
		return err
	}
	names := [...]string{shapes.Cube: "cube", shapes.Sphere: "sphere", shapes.Floor: "floor"}
	for i, p := range Placements() {
		e, err := s.Spawn(EntityID(i))
		if err != nil {
			return err
		}
		t, err := s.Add(e, world.TransformComponentID)
		if err != nil {
			return err
		}
		tr := world.IdentityTransform()
		tr.Position, tr.Scale = p.Position, p.Scale
		*t.(*world.Transform) = tr
		n, err := s.Add(e, world.NameComponentID)
		if err != nil {
			return err
		}
		n.(*world.Name).Text = core.MustText(fmt.Sprintf("%s %d", names[p.Shape], i))
		mi, err := s.Add(e, gfx.MeshInstanceComponentID)
		if err != nil {
			return err
		}
		*mi.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: uuid.UUID(shapes.MeshGUID(p.Shape)), Color: p.Color}
	}
	return nil
}

// spawnCameraAndSun adds the camera, turned to look at the scene's centre,
// and the sun, turned to shine along [Sun]'s direction.
func spawnCameraAndSun(s world.Store) error {
	eye, at := Camera()
	camTr := world.IdentityTransform()
	camTr.Position = eye
	camTr.Rotation = LookRotation(eye, at)
	cam, err := spawnWith(s, EntityID(-1), "camera", camTr, gfx.CameraComponentID)
	if err != nil {
		return err
	}
	c := s.Get(cam, gfx.CameraComponentID).(*gfx.Camera)
	*c = gfx.Camera{FovY: FovY, Near: 0.1, Clear: mgl32.Vec4{float32(Clear.R), float32(Clear.G), float32(Clear.B), float32(Clear.A)}}

	sun := Sun()
	sunTr := world.IdentityTransform()
	sunTr.Rotation = mgl32.QuatBetweenVectors(mgl32.Vec3{0, 0, -1}, sun.Direction.Normalize())
	e, err := spawnWith(s, EntityID(-2), "sun", sunTr, gfx.SunComponentID)
	if err != nil {
		return err
	}
	*s.Get(e, gfx.SunComponentID).(*gfx.Sun) = gfx.Sun{Color: sun.Color, Ambient: sun.Ambient}
	return nil
}

// spawnWith spawns a named entity with a transform and one more component.
func spawnWith(s world.Store, id uuid.UUID, name string, tr world.Transform, c core.ComponentID) (world.Entity, error) {
	e, err := s.Spawn(id)
	if err != nil {
		return e, err
	}
	t, err := s.Add(e, world.TransformComponentID)
	if err != nil {
		return e, err
	}
	*t.(*world.Transform) = tr
	n, err := s.Add(e, world.NameComponentID)
	if err != nil {
		return e, err
	}
	n.(*world.Name).Text = core.MustText(name)
	_, err = s.Add(e, c)
	return e, err
}

// LookRotation returns the rotation that turns an entity at eye to look at
// at (its local -Z towards at, +Y up): a camera's world.transform rotation.
func LookRotation(eye, at mgl32.Vec3) mgl32.Quat {
	look := mgl32.LookAtV(eye, at, mgl32.Vec3{0, 1, 0})
	return mgl32.Mat4ToQuat(look.Mat3().Transpose().Mat4()) // the view's rotation, inverted
}
