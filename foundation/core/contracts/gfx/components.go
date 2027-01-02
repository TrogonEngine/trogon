package gfx

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

//go:generate go run github.com/trogonengine/trogon/foundation/core/tools/schemagen -lock ../../schema.lock

// MeshInstance draws a mesh asset at the entity's world.global_transform.
// The mesh and material are asset GUIDs; the scene renderer loads and
// uploads them, and draws nothing for the entity until the mesh is ready.
//
//god3:component name=gfx.mesh_instance id=6 version=1
type MeshInstance struct {
	// Mesh is the GUID of a mesh asset.
	Mesh uuid.UUID `god3:"id=1,name=mesh,class=authored,ref=asset:mesh"`
	// Material is the GUID of a material asset; the nil UUID is the
	// default material.
	Material uuid.UUID `god3:"id=2,name=material,class=authored,ref=asset:material"`
	// Color is linear RGBA and multiplies the material's base colour.
	Color mgl32.Vec4 `god3:"id=3,name=color,class=authored,min=0,colour"`
	// Channels are the light channels it is in, one per bit: a light
	// reaches it when the two share one. 0 is every channel.
	Channels uint8 `god3:"id=4,name=channels,class=authored"`
}

// SceneLight is a point, spot or area light at the entity's
// world.global_transform. A spot light points down the entity's local -Z,
// and an area light faces it, its height along local +Y.
//
//god3:component name=gfx.light id=7 version=1
type SceneLight struct {
	// Type is the [LightType]: point, spot, rectangle, disc or tube.
	Type uint8 `god3:"id=1,name=type,class=authored,max=4,enum=point|spot|rect|disc|tube"`
	// Color is linear RGB.
	Color mgl32.Vec3 `god3:"id=2,name=color,class=authored,min=0,colour"`
	// Intensity multiplies Color; light falls off with the inverse square.
	Intensity float32 `god3:"id=3,name=intensity,class=authored,min=0"`
	// Range is where the light fades to zero.
	Range float32 `god3:"id=4,name=range,class=authored,min=0,unit=m"`
	// Inner and Outer are a spot light's cone half-angles.
	Inner float32 `god3:"id=5,name=inner,class=authored,min=0,max=1.5707964,unit=rad"`
	Outer float32 `god3:"id=6,name=outer,class=authored,min=0,max=1.5707964,unit=rad"`
	// Shadows requests one map for a spot, five for a wide spot or six for a point light.
	Shadows bool `god3:"id=7,name=shadows,class=authored"`
	// Width and Height are an area light's size: a disc's diameter is
	// Width; a tube is Width long, along local X, and Height thick.
	Width  float32 `god3:"id=8,name=width,class=authored,min=0,unit=m"`
	Height float32 `god3:"id=9,name=height,class=authored,min=0,unit=m"`
	// TwoSided makes an area light glow on its back too.
	TwoSided bool `god3:"id=10,name=two_sided,class=authored"`
	// Profile gives four angular brightness samples. Zero leaves the default distribution.
	Profile mgl32.Vec4 `god3:"id=11,name=profile,class=authored,min=0,max=1"`
	// Pattern is a spot light's 4 by 4 projection mask, row-major from top left.
	Pattern uint32 `god3:"id=12,name=pattern,class=authored,min=0,max=65535"`
	// Volumetric controls the strength of local light scattering in fog.
	Volumetric float32 `god3:"id=13,name=volumetric,class=authored,min=0,max=16"`
	// Temperature tints Color by a colour temperature ([KelvinRGB]) without
	// changing the brightness; 0 leaves Color alone.
	Temperature float32 `god3:"id=14,name=temperature,class=authored,min=0,max=25000,unit=K"`
	// Channels are the light channels it lights, one per bit; 0 is every
	// channel. See [MeshInstance.Channels].
	Channels uint8 `god3:"id=15,name=channels,class=authored"`
	// Image is the picture it sends out, counted from 1 in the renderer's
	// LightImages; 0 is none. See [Light.Image].
	Image uint8 `god3:"id=16,name=image,class=authored,max=63"`
	// Projector is its scalar distribution, counted from 1 in the
	// renderer's Projectors; 0 is none.
	Projector uint8 `god3:"id=17,name=projector,class=authored,max=64"`
}

// DefaultMeshInstance is a new MeshInstance: no mesh, the default
// material, white.
func DefaultMeshInstance() MeshInstance { return MeshInstance{Color: mgl32.Vec4{1, 1, 1, 1}} }

// DefaultSceneLight is a new SceneLight: a white point light of
// intensity 1 reaching 10 m, with a 20 to 30 degree cone if made a spot
// and a 1 m square if made an area light.
func DefaultSceneLight() SceneLight {
	return SceneLight{Color: mgl32.Vec3{1, 1, 1}, Intensity: 1, Range: 10, Inner: 0.34906584, Outer: 0.5235988, Width: 1, Height: 1}
}

// Camera is the view of a scene: the entity's world.global_transform
// places it, looking down its local -Z with +Y up (scale is ignored). The
// projection is reverse-Z with an infinite far plane (§6).
//
//god3:component name=gfx.camera id=8 version=1
type Camera struct {
	// FovY is the vertical field of view.
	FovY float32 `god3:"id=1,name=fov_y,class=authored,min=0.01,max=3.1,unit=rad"`
	// Near is the near plane distance.
	Near float32 `god3:"id=2,name=near,class=authored,min=0.001,unit=m"`
	// Clear is the background colour, linear RGBA.
	Clear mgl32.Vec4 `god3:"id=3,name=clear,class=authored,min=0,colour"`
}

// Sun is the scene's directional light, shining down the entity's local
// -Z. A world has at most one, and one more with Moon set.
//
//god3:component name=gfx.sun id=9 version=1
type Sun struct {
	// Color is linear RGB radiance; it may exceed 1.
	Color mgl32.Vec3 `god3:"id=1,name=color,class=authored,min=0,colour"`
	// Ambient is the environment's brightness without a sky: a uniform
	// environment of Color*Ambient.
	Ambient float32 `god3:"id=2,name=ambient,class=authored,min=0"`
	// Shadows turns on cascaded shadow maps.
	Shadows bool `god3:"id=3,name=shadows,class=authored"`
	// ShadowDistance is how far from the camera shadows reach; 0 is 40 m.
	ShadowDistance float32 `god3:"id=4,name=shadow_distance,class=authored,min=0,unit=m"`
	// Temperature tints Color by a colour temperature ([KelvinRGB]) without
	// changing the brightness; 0 leaves Color alone.
	Temperature float32 `god3:"id=5,name=temperature,class=authored,min=0,max=25000,unit=K"`
	// Channels are the light channels it lights, one per bit; 0 is every
	// channel. See [MeshInstance.Channels].
	Channels uint8 `god3:"id=6,name=channels,class=authored"`
	// Moon makes it the world's second directional light, for a moon beside
	// the sun or a second sun. Its Ambient is not used, and its shadows
	// reach as far as the sun's when both have shadows.
	Moon bool `god3:"id=7,name=moon,class=authored"`
}

// DefaultCamera is a new Camera: 45 degrees, near plane at 0.1 m, black.
func DefaultCamera() Camera {
	return Camera{FovY: 0.7853982, Near: 0.1, Clear: mgl32.Vec4{0, 0, 0, 1}}
}

// DefaultSun is a new Sun: white, a little ambient light, no shadows.
func DefaultSun() Sun { return Sun{Color: mgl32.Vec3{1, 1, 1}, Ambient: 0.1} }
