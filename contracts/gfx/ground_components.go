package gfx

import "github.com/trogonengine/core"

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
