package gfx

import "github.com/go-gl/mathgl/mgl32"

// MaxPortalViews is the most extra views a frame draws for its portals.
// Portals past it, the smallest on the screen first, show their Fallback.
const MaxPortalViews = 16

// MaxPortalDepth is the most portals a view can look through in a row.
const MaxPortalDepth = 5

// Portal is a flat opening in the world that shows another view of the same
// scene: a mirror, or a way to look at another place. It needs no ray
// tracing. The renderer draws the opening itself; put the frame, the wall
// and the glass around it with ordinary instances.
//
// Each portal on the screen costs a view of the size it covers.
type Portal struct {
	// Transform places the opening: a rectangle in the local XY plane,
	// centred on the origin, seen from its local +Z side. Scale is ignored.
	Transform mgl32.Mat4
	// Size is its width and height in metres.
	Size mgl32.Vec2
	// Exit is where a portal leads: what lies in front of Exit, along its
	// local +Z, shows in the opening. Two portals that name each other's
	// Transform as their Exit are a doorway to walk through. The zero matrix
	// makes a mirror.
	Exit mgl32.Mat4
	// Round cuts the opening to the ellipse inside the rectangle.
	Round bool
	// Tint multiplies the image, in linear RGB. Zero is white.
	Tint mgl32.Vec3
	// Roughness blurs the image from 0, a perfect mirror, to 1. Things blur
	// more the further they are from a rough mirror; here all blur alike.
	Roughness float32
	// Fresnel makes a mirror reflect less when seen face on, as glass and
	// polished stone do: 0 is a silvered mirror that reflects everything,
	// and 0.04 is glass. The rest is Fallback.
	Fresnel float32
	// Normal is a tangent-space normal map that bends the image, by
	// Distortion. It covers one metre, times NormalScale.
	Normal      TextureID
	Distortion  float32
	NormalScale float32 // metres; 0 is 1
	// Fallback is the colour of the opening, in linear RGB radiance, where
	// it shows no view: past Depth or Range, or the limits of a frame.
	Fallback mgl32.Vec3
	// Depth is how often it shows inside itself or another portal, from 1,
	// the default for 0, to [MaxPortalDepth].
	Depth uint8
	// Resolution scales the pixels of its view: 0 is 1, the resolution of
	// the view it is in. 0.5 costs about a third.
	Resolution float32
	// Range is how far from the camera, in metres, it still shows a view.
	// 0 has no limit.
	Range float32
}

// Mirror reports whether p shows its own side of the world.
func (p *Portal) Mirror() bool { return p.Exit == (mgl32.Mat4{}) }

// PortalStats count the portals of the last frame.
type PortalStats struct {
	Views   int // extra views drawn for portals
	Dropped int // openings on the screen that MaxPortalViews left without one
}

// ViewTextures is a [Renderer] that draws views into textures, for materials
// and particles to show: a security monitor, a minimap, a mirror in a car.
type ViewTextures interface {
	// CreateViewTexture makes an sRGB texture with mip levels. It is black
	// until a [View] whose Target is [TargetTexture] and whose Texture is
	// this one has been drawn. Use it like an uploaded texture and free it
	// with DestroyTexture.
	CreateViewTexture(label string, width, height uint32) (TextureID, error)
}

// DynamicTextures is a [Renderer] with textures the program rewrites, such
// as the frames of a video.
type DynamicTextures interface {
	// CreateDynamicTexture makes an sRGB texture with mip levels, black
	// until the first WriteDynamicTexture. Free it with DestroyTexture.
	CreateDynamicTexture(label string, width, height uint32) (TextureID, error)
	// WriteDynamicTexture replaces the picture with rows of RGBA8 pixels
	// from the top left. The GPU makes the mip levels. Call it between
	// frames.
	WriteDynamicTexture(id TextureID, rgba []byte) error
}
