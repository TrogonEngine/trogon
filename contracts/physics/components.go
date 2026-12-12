package physics

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

//go:generate go run github.com/trogonengine/trogon/tools/schemagen

// Collider shapes.
const (
	ShapeBox     uint8 = iota // HalfExtents
	ShapeSphere               // Radius
	ShapeCapsule              // Radius, Height: a segment along local Y
	// ShapeMesh is the triangles of the mesh asset Mesh, scaled per axis
	// and double-sided. It may be static or kinematic. A mesh used as a
	// trigger is ignored.
	ShapeMesh
)

// Collider motions.
const (
	// MotionStatic is level geometry. It may move, but the broadphase is
	// rebuilt when it does.
	MotionStatic uint8 = iota
	// MotionKinematic is moved by gameplay every tick: doors, platforms.
	MotionKinematic
)

// Collider is a shape at the entity's world.global_transform. Scale
// scales it: a box and a mesh per axis, a sphere and a capsule by the
// largest axis.
//
//god3:component name=physics.collider id=10 version=1
type Collider struct {
	Shape uint8 `god3:"id=1,name=shape,class=authored,max=3,enum=box|sphere|capsule|mesh"`
	// Center offsets the shape in the entity's local space.
	Center      mgl32.Vec3 `god3:"id=2,name=center,class=authored,unit=m"`
	HalfExtents mgl32.Vec3 `god3:"id=3,name=half_extents,class=authored,min=0,unit=m"`
	Radius      float32    `god3:"id=4,name=radius,class=authored,min=0,unit=m"`
	// Height is the length of a capsule's segment, between the centres of
	// its end spheres.
	Height float32 `god3:"id=5,name=height,class=authored,min=0,unit=m"`
	Motion uint8   `god3:"id=6,name=motion,class=authored,max=1,enum=static|kinematic"`
	// Trigger makes the collider report overlaps instead of blocking.
	Trigger bool `god3:"id=7,name=trigger,class=authored"`
	// Layer is the layers the collider is on; queries and characters whose
	// mask shares a bit with it see it.
	Layer uint32 `god3:"id=8,name=layer,class=authored,flags=@layers"`
	// Mask is, for a trigger, the layers of characters and kinematic bodies it reports.
	Mask uint32 `god3:"id=9,name=mask,class=authored,flags=@layers"`
	// Mesh is the GUID of the mesh asset of a ShapeMesh collider: usually
	// the one its gfx.mesh_instance draws, or a simpler collision mesh.
	Mesh uuid.UUID `god3:"id=10,name=mesh,class=authored,ref=asset:mesh"`
}

// DefaultCollider is a new Collider: a static 1 m box on layer 1.
func DefaultCollider() Collider {
	return Collider{Shape: ShapeBox, HalfExtents: mgl32.Vec3{0.5, 0.5, 0.5}, Radius: 0.5, Height: 1, Layer: 1, Mask: AllLayers}
}

// CharacterBody is a capsule moved by the character controller. The
// entity's origin is at the feet: the capsule's segment runs from Radius
// to Radius+Height above it. The velocity and capsule are in world units.
// Under a parent, displacement is converted to local space before writing
// world.transform. A singular parent freezes motion.
//
// Each physics step moves the body by Velocity times the tick's duration,
// sliding along what blocks it, stepping up ledges up to StepHeight, and
// snapping down to a floor within SnapLength while it walks on one. It
// then writes back Velocity without the part that went into a surface,
// and sets OnFloor and FloorNormal. Gameplay adds gravity and input to
// Velocity; physics never does.
//
//god3:component name=physics.character id=11 version=1
type CharacterBody struct {
	Radius     float32 `god3:"id=1,name=radius,class=authored,min=0.01,unit=m"`
	Height     float32 `god3:"id=2,name=height,class=authored,min=0,unit=m"`
	StepHeight float32 `god3:"id=3,name=step_height,class=authored,min=0,unit=m"`
	// MaxSlope is the steepest floor, from horizontal. Steeper surfaces
	// are walls: the body slides along them and does not climb.
	MaxSlope   float32 `god3:"id=4,name=max_slope,class=authored,min=0,max=1.57,unit=rad"`
	SnapLength float32 `god3:"id=5,name=snap_length,class=authored,min=0,unit=m"`
	// Layer is the layers the body is on (for triggers, queries and other
	// characters); Mask is the layers that block it.
	Layer uint32 `god3:"id=6,name=layer,class=authored,flags=@layers"`
	Mask  uint32 `god3:"id=7,name=mask,class=authored,flags=@layers"`

	Velocity    mgl32.Vec3 `god3:"id=8,name=velocity,class=runtime,unit=m/s"`
	OnFloor     bool       `god3:"id=9,name=on_floor,class=runtime"`
	FloorNormal mgl32.Vec3 `god3:"id=10,name=floor_normal,class=runtime"`
}

// DefaultCharacterBody is a new CharacterBody: a 1.8 m tall, 0.6 m wide
// capsule that climbs 0.35 m steps and 45 degree slopes.
func DefaultCharacterBody() CharacterBody {
	return CharacterBody{Radius: 0.3, Height: 1.2, StepHeight: 0.35, MaxSlope: 0.7853982, SnapLength: 0.2,
		Layer: 1, Mask: AllLayers}
}
