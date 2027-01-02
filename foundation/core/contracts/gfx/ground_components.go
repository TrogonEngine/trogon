package gfx

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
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

// SceneTracks lets the ground around the camera keep the tracks of
// gfx.track_source. Materials with a trail show them. A scene needs one.
//
//god3:component name=gfx.tracks id=43 version=1
type SceneTracks struct {
	// Size is the side of the square around the camera that is kept.
	Size float32 `god3:"id=1,name=size,class=authored,min=1,max=1000,unit=m"`
	// Fill is how many millimetres of snow or dust fall in a minute, and
	// Level the share of the relief that the wind takes in a minute.
	Fill  float32 `god3:"id=2,name=fill,class=authored,min=0"`
	Level float32 `god3:"id=3,name=level,class=authored,min=0"`
}

// DefaultSceneTracks is a new SceneTracks: 25 m, and nothing fills them.
func DefaultSceneTracks() SceneTracks { return SceneTracks{Size: 25} }

// SceneTrackSource presses tracks where the entity touches the ground. The
// entity's origin is the lowest point, on the ground as it is without
// tracks: the sole of a foot, or the point under a wheel. Its forward axis
// is -Z.
//
//god3:component name=gfx.track_source id=44 version=1
type SceneTrackSource struct {
	// Shape is round, box or foot. A foot prints where it comes to rest, and
	// the others draw a line.
	Shape core.Text `god3:"id=1,name=shape,class=authored"`
	// Width and Length are the whole size. A round one has only a width.
	Width  float32 `god3:"id=2,name=width,class=authored,min=0.01,max=40,unit=m"`
	Length float32 `god3:"id=3,name=length,class=authored,min=0.01,max=40,unit=m"`
	Depth  float32 `god3:"id=4,name=depth,class=authored,min=0.001,max=2,unit=m"`
	// Rim is how high the ground rises beside the track.
	Rim float32 `god3:"id=5,name=rim,class=authored,min=0,max=1,unit=m"`
	// Wall is how steep the sides stand: 0.7 in sand, 1.5 in mud, 3 in snow.
	Wall float32 `god3:"id=6,name=wall,class=authored,min=0,max=1000"`
	// Tread is the distance between the lugs of a tyre, 0 for none.
	Tread float32 `god3:"id=7,name=tread,class=authored,min=0,max=100,unit=m"`
	// Up says that it is off the ground: a game sets it in a jump.
	Up bool `god3:"id=8,name=up,class=authored"`
}

// DefaultSceneTrackSource is a new SceneTrackSource: a shoe in snow.
func DefaultSceneTrackSource() SceneTrackSource {
	return SceneTrackSource{Shape: core.MustText("foot"), Width: .11, Length: .3, Depth: .08, Rim: .015, Wall: 3}
}

// SceneGrass lets plants around the camera bend away from every
// gfx.grass_pusher. Materials with [WindBend.Push] show it. A scene needs one.
//
//god3:component name=gfx.grass id=45 version=1
type SceneGrass struct {
	// Size is the side of the square around the camera that is kept.
	Size float32 `god3:"id=1,name=size,class=authored,min=1,max=1000,unit=m"`
	// Swing is how often a freed blade swings in a second, Damping how fast
	// that dies down, from 0 to 1, and Recovery the seconds after which
	// trodden plants stand again. 0 means the default.
	Swing    float32 `god3:"id=2,name=swing,class=authored,min=0,max=100"`
	Damping  float32 `god3:"id=3,name=damping,class=authored,min=0,max=1"`
	Recovery float32 `god3:"id=4,name=recovery,class=authored,min=0,max=10000,unit=s"`
}

// DefaultSceneGrass is a new SceneGrass: 32 m, and a path stays for a while.
func DefaultSceneGrass() SceneGrass {
	return SceneGrass{Size: 32, Swing: 1.7, Damping: .22, Recovery: 4}
}

// SceneGrassPusher bends the plants around the entity. Put it on the shins
// of a character, a wheel or a rolling stone.
//
//god3:component name=gfx.grass_pusher id=46 version=1
type SceneGrassPusher struct {
	Radius   float32 `god3:"id=1,name=radius,class=authored,min=0.01,max=100,unit=m"`
	Strength float32 `god3:"id=2,name=strength,class=authored,min=0,max=1"`
	// Up says that it is off the ground.
	Up bool `god3:"id=3,name=up,class=authored"`
}

// DefaultSceneGrassPusher is a new SceneGrassPusher: a leg.
func DefaultSceneGrassPusher() SceneGrassPusher { return SceneGrassPusher{Radius: .15, Strength: 1} }

// SceneHairVolume lets the hair around the entity shade itself. Put it on the
// head bone. Only materials with strand_shadow use it. See [HairVolume].
//
//god3:component name=gfx.hair_volume id=47 version=1
type SceneHairVolume struct {
	// Radius is half the side of the cube, which must hold all the hair.
	Radius float32 `god3:"id=1,name=radius,class=authored,min=0.01,max=20,unit=m"`
}

// DefaultSceneHairVolume is a new SceneHairVolume: a head with short hair.
func DefaultSceneHairVolume() SceneHairVolume { return SceneHairVolume{Radius: .2} }
