package gfx

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

// ScenePortal is a [Portal] in the entity's local XY plane, centred on it
// and seen from its local +Z side.
//
//god3:component name=gfx.portal id=25 version=1
type ScenePortal struct {
	Width  float32 `god3:"id=1,name=width,class=authored,min=0,unit=m"`
	Height float32 `god3:"id=2,name=height,class=authored,min=0,unit=m"`
	// Exit is the entity in front of which the portal leads, on its local
	// +Z side. None makes a mirror.
	Exit uuid.UUID `god3:"id=3,name=exit,class=authored,ref=entity"`
	// The other fields are those of [Portal].
	Round      bool       `god3:"id=4,name=round,class=authored"`
	Tint       mgl32.Vec3 `god3:"id=5,name=tint,class=authored,min=0,colour"`
	Roughness  float32    `god3:"id=6,name=roughness,class=authored,min=0,max=1"`
	Fresnel    float32    `god3:"id=7,name=fresnel,class=authored,min=0,max=1"`
	Fallback   mgl32.Vec3 `god3:"id=8,name=fallback,class=authored,min=0,colour"`
	Depth      uint8      `god3:"id=9,name=depth,class=authored"`
	Resolution float32    `god3:"id=10,name=resolution,class=authored,min=0,max=2"`
	Range      float32    `god3:"id=11,name=range,class=authored,min=0,unit=m"`
}

// DefaultScenePortal is a new ScenePortal: a mirror of one by two metres.
func DefaultScenePortal() ScenePortal {
	return ScenePortal{Width: 1, Height: 2, Tint: mgl32.Vec3{1, 1, 1}, Depth: 1, Resolution: 1}
}

// Portal returns the portal at a transform. exit is the transform of its
// Exit entity, or nil if there is none.
func (s *ScenePortal) Portal(at mgl32.Mat4, exit *mgl32.Mat4) Portal {
	p := Portal{Transform: at, Size: mgl32.Vec2{s.Width, s.Height}, Round: s.Round, Tint: s.Tint, Roughness: s.Roughness,
		Fresnel: s.Fresnel, Fallback: s.Fallback, Depth: s.Depth, Resolution: s.Resolution, Range: s.Range}
	if exit != nil {
		p.Exit = *exit
	}
	return p
}

// SceneScreen shows what a camera sees on the gfx.mesh_instance of the same
// entity, in place of its material: a security monitor, a rear-view mirror.
// It needs a renderer with [ViewTextures].
//
//god3:component name=gfx.screen id=26 version=1
type SceneScreen struct {
	// Camera is the entity whose gfx.camera to show.
	Camera uuid.UUID `god3:"id=1,name=camera,class=authored,ref=entity"`
	// Width and Height are the picture's size in pixels.
	Width  uint32 `god3:"id=2,name=width,class=authored,max=4096"`
	Height uint32 `god3:"id=3,name=height,class=authored,max=4096"`
	// Interval is the least time between two pictures; 0 draws every frame.
	// Nothing is drawn while the screen is out of sight.
	Interval float32 `god3:"id=4,name=interval,class=authored,min=0,unit=s"`
	// Brightness is how bright a white pixel glows.
	Brightness float32 `god3:"id=5,name=brightness,class=authored,min=0"`
}

// DefaultSceneScreen is a new SceneScreen: 15 pictures a second.
func DefaultSceneScreen() SceneScreen {
	return SceneScreen{Width: 640, Height: 360, Interval: 1. / 15, Brightness: 1}
}
