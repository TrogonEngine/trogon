package gfx

import "uuid"

// SceneVideo plays a film on the gfx.mesh_instance of the same entity, in
// place of its material. The mesh needs texture coordinates.
//
//god3:component name=gfx.video id=27 version=1
type SceneVideo struct {
	// Video names the film. The game says what each name stands for
	// (scenerender.Config.Video).
	Video uuid.UUID `god3:"id=1,name=video,class=authored"`
	// Playing moves it with the game's time.
	Playing bool `god3:"id=2,name=playing,class=authored"`
	// Loop starts over at the end. Otherwise the last frame stays.
	Loop bool `god3:"id=3,name=loop,class=authored"`
	// Speed multiplies time.
	Speed float32 `god3:"id=4,name=speed,class=authored,min=0,max=16"`
	// Start is where in the film it begins. A change jumps there.
	Start float32 `god3:"id=5,name=start,class=authored,min=0,unit=s"`
	// Brightness is how bright a white pixel glows.
	Brightness float32 `god3:"id=6,name=brightness,class=authored,min=0"`
	// Image also shows the film in one of the renderer's light images,
	// counted from 1 as in [SceneLight.Image]; 0 is none.
	Image uint8 `god3:"id=7,name=image,class=authored,max=63"`
}

// DefaultSceneVideo is a new SceneVideo: it plays in a loop.
func DefaultSceneVideo() SceneVideo {
	return SceneVideo{Playing: true, Loop: true, Speed: 1, Brightness: 1}
}
