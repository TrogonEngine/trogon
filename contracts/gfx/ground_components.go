package gfx

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/core"
)

// SceneClipPlay plays the baked motion ([BakedMotion]) of the
// gfx.mesh_instance of the same entity. The time is that of the simulation,
// so all that play the same clip at the same offset are in step, and a world
// that is edited shows the first moment.
//
//god3:component name=gfx.clip_play id=40 version=1
type SceneClipPlay struct {
	// Clip is the name of the clip; empty is the mesh's first. A name that
	// the mesh does not have leaves it at rest.
	Clip core.Text `god3:"id=1,name=clip,class=authored"`
	// Speed is the seconds of the clip that pass in a second, and Offset
	// where in it, in seconds, the play starts.
	Speed  float32 `god3:"id=2,name=speed,class=authored,min=-100,max=100"`
	Offset float32 `god3:"id=3,name=offset,class=authored,unit=s"`
	// Next is a second clip, and Blend its share of the shape. Raise it from
	// 0 to 1 to pass from one clip to the other.
	Next       core.Text `god3:"id=4,name=next,class=authored"`
	Blend      float32   `god3:"id=5,name=blend,class=authored,min=0,max=1"`
	NextSpeed  float32   `god3:"id=6,name=next_speed,class=authored,min=-100,max=100"`
	NextOffset float32   `god3:"id=7,name=next_offset,class=authored,unit=s"`
}

// DefaultSceneClipPlay is a new SceneClipPlay: the first clip at its own
// speed.
func DefaultSceneClipPlay() SceneClipPlay { return SceneClipPlay{Speed: 1, NextSpeed: 1} }

// SceneCloth makes the gfx.mesh_instance of the same entity a sheet of cloth.
// Its mesh is the sheet at rest, in metres: a grid of even cells without a
// skin or targets. The points of the mesh inside the pin box follow the
// entity, for example a child of a hand or of a pole. Without any the sheet
// falls from where the entity starts. Bodies with gfx.cloth_collider push it.
// A world that is edited shows it at rest.
//
//god3:component name=gfx.cloth id=41 version=1
type SceneCloth struct {
	// PinMin and PinMax are the corners of the pin box in the mesh's space.
	// Two equal corners pin nothing.
	PinMin mgl32.Vec3 `god3:"id=1,name=pin_min,class=authored,unit=m"`
	PinMax mgl32.Vec3 `god3:"id=2,name=pin_max,class=authored,unit=m"`
	// Weight is in kg/m². Stretch and Shear are the stiffness along and
	// across the threads in N/m, and Bend the rigidity in N·m.
	Weight  float32 `god3:"id=3,name=weight,class=authored,min=0.01,max=20"`
	Stretch float32 `god3:"id=4,name=stretch,class=authored,min=1"`
	Shear   float32 `god3:"id=5,name=shear,class=authored,min=0.1"`
	Bend    float32 `god3:"id=6,name=bend,class=authored,min=0.0000001"`
	// Damping is the share of the speed lost in a second, and Drag scales
	// the grip of the air.
	Damping   float32 `god3:"id=7,name=damping,class=authored,min=0.001"`
	Drag      float32 `god3:"id=8,name=drag,class=authored,min=0.001"`
	Thickness float32 `god3:"id=9,name=thickness,class=authored,min=0.001,unit=m"`
	// SelfCollision keeps the folds apart, at about twice the cost.
	SelfCollision bool `god3:"id=10,name=self_collision,class=authored"`
	// Wind is in metres per second, and Gust how unsteady it is.
	Wind mgl32.Vec3 `god3:"id=11,name=wind,class=authored"`
	Gust float32    `god3:"id=12,name=gust,class=authored,min=0,max=4"`
}

// DefaultSceneCloth is a new SceneCloth: cotton in still air, without pins.
func DefaultSceneCloth() SceneCloth {
	return SceneCloth{Weight: .2, Stretch: 4000, Shear: 200, Bend: 1e-4, Damping: .3, Drag: 1, Thickness: .01}
}

// SceneClothCollider is a body that cloth can not pass: a box with rounded
// edges at the entity. Without a half size it is a sphere, and with one half
// size a capsule along that axis. The entity's scale does not apply. The 32
// bodies nearest to a cloth count.
//
//god3:component name=gfx.cloth_collider id=42 version=1
type SceneClothCollider struct {
	Half     mgl32.Vec3 `god3:"id=1,name=half,class=authored,min=0,unit=m"`
	Radius   float32    `god3:"id=2,name=radius,class=authored,min=0,unit=m"`
	Friction float32    `god3:"id=3,name=friction,class=authored,min=0,max=4"`
}

// DefaultSceneClothCollider is a new SceneClothCollider: a ball.
func DefaultSceneClothCollider() SceneClothCollider {
	return SceneClothCollider{Radius: .25, Friction: .3}
}
