package gfx

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

// Fog is exponential height fog: Density at Height, thinning by a factor of
// e every 1/Falloff metres above it and thickening below. It covers the
// scene, the background and the particles alike. A zero Density is no fog.
type Fog struct {
	Color   mgl32.Vec3 // linear RGB radiance of fog too thick to see through
	Density float32    // extinction per metre at Height
	Falloff float32    // per metre; 0 is the same density everywhere
	Height  float32    // world Y
	Start   float32    // metres from the camera that stay clear
	// MaxOpacity is the most the fog covers. 0 means 1.
	MaxOpacity float32
	// Sun is how much of the sun's colour the fog scatters to a camera that
	// looks towards it, from 0 to 1.
	Sun float32
}

// Lens is how a view's image is exposed and focused. The zero value changes
// nothing.
type Lens struct {
	// SkinDiffusion enables a depth-aware gather for opaque subsurface materials.
	SkinDiffusion bool
	// MotionBlur is the shutter-open fraction of one rendered frame, 0–1.
	// Motion is reconstructed from the camera and opaque scene depth.
	MotionBlur float32
	// MaxMotionPixels caps the full streak in output pixels (default 20, max 64).
	MaxMotionPixels float32
	// MotionStart protects a tracked subject. Blur fades in from this
	// distance to 1.5 times this distance. Zero applies it at every depth.
	MotionStart float32
	// Origin is the absolute world position of the packet's local origin.
	// Set it for cameras in worlds that rebase their coordinates.
	Origin [3]float64
	// Cut resets motion history when reusing a view slot for a new shot.
	Cut bool
	// DefocusPixels gives the blur radius at infinity in output pixels.
	// Depth of field needs both values positive. Radius is capped at 12.
	DefocusPixels float32
	// SamplePairs limits the shared motion and defocus gather (default 4, max 8).
	SamplePairs uint32
	// Contrast and Vibrance adjust
	// display-linear colour before overlays (-1 to 1, neutral at zero).
	Contrast, Vibrance float32

	// AutoExposure scales the image so that its average luminance becomes
	// middle grey, on top of [Environment.Exposure]. The light of fog, clouds
	// and water before the scene counts too. The factor stays between
	// 2^MinEV and 2^MaxEV; both 0 mean -4 and 4. The first frame of a view
	// is exposed at once; later ones follow at SpeedUp towards a brighter
	// scene and SpeedDown towards a darker one, by the packet's Elapsed.
	AutoExposure       bool
	MinEV, MaxEV       float32
	SpeedUp, SpeedDown float32 // per second; 0 means 3 and 1
	// Vignette darkens the corners: 0 not at all, 1 to black.
	Vignette float32
	// Grain adds noise of this strength to the shown image, 0 to 1. It
	// depends on the pixel and the packet's Frame alone.
	Grain float32
	// FStop is the aperture of depth of field, as on a camera with a 24 mm
	// high sensor: the smaller, the stronger the blur. 0 keeps everything
	// sharp. FocusDistance is the distance in metres along the view that is
	// in focus; 0 also keeps everything sharp.
	FStop, FocusDistance float32
}

// Decal projects a material onto the opaque surfaces inside a box. The
// projector looks down the box's local -Z; the texture's top is local +Y.
type Decal struct {
	// Region selects an atlas rectangle (u, v, width, height) in the pre-lighting pass. Zero selects the full texture.
	Region mgl32.Vec4
	// Transform maps the unit cube around the origin to the box in the world.
	Transform mgl32.Mat4
	// Material gives the surface. Its alpha times Color's alpha is the
	// opacity; its shader and alpha mode are ignored.
	Material MaterialID
	Color    mgl32.Vec4 // linear RGBA, multiplies the base colour
	// MaxAngle is how far a surface may turn away from the projector, in
	// radians. The decal fades over the last quarter of it. 0 means 70
	// degrees.
	MaxAngle float32
	// Order sorts overlapping decals: higher ones cover lower ones, and at
	// the same order later ones in the packet cover earlier ones.
	Order int32
}

// MaxDecals is the most decals a view draws. The renderer drops the highest
// in drawing order past it and counts them in [RenderStats.Decals].
const MaxDecals = 256

// DecalStats count the decals of the last frame's views.
type DecalStats struct {
	Drawn    int // summed over views
	Overflow int // left out because a view had more than [MaxDecals]
}

// SceneFog fills the world with height fog or volumetric fog at the height of the entity's
// world.global_transform. A world has at most one.
//
//god3:component name=gfx.fog id=15 version=1
type SceneFog struct {
	// Color is linear RGB radiance.
	Color mgl32.Vec3 `god3:"id=1,name=color,class=authored,min=0,colour"`
	// Density is the extinction per metre at the entity's height.
	Density float32 `god3:"id=2,name=density,class=authored,min=0,unit=1/m"`
	// Falloff is how fast the fog thins with height; 0 is uniform fog.
	Falloff float32 `god3:"id=3,name=falloff,class=authored,min=0,unit=1/m"`
	// Start is the distance from the camera that stays clear.
	Start float32 `god3:"id=4,name=start,class=authored,min=0,unit=m"`
	// MaxOpacity caps coverage for basic height fog. Zero means 1.
	MaxOpacity float32 `god3:"id=5,name=max_opacity,class=authored,min=0,max=1"`
	// Sun is how much the fog glows towards the sun.
	Sun float32 `god3:"id=6,name=sun,class=authored,min=0,max=1"`
	// Volumetric integrates lighting through fog, including local lights and sun shafts.
	Volumetric bool `god3:"id=7,name=volumetric,class=authored"`
	// SunShafts adds linear RGB god rays in volumetric fog. Requires a shadow-casting sun.
	SunShafts mgl32.Vec3 `god3:"id=8,name=sun_shafts,class=authored,min=0,colour"`
	// SunShaftDistance fades out the rays by this depth. Zero uses the last shadow cascade.
	SunShaftDistance float32 `god3:"id=9,name=sun_shaft_distance,class=authored,min=0,unit=m"`
	// Distance limits volumetric integration. Zero uses 200 metres.
	Distance float32 `god3:"id=10,name=distance,class=authored,min=0,unit=m"`
	// Steps sets the volumetric sample count. Zero uses 12.
	Steps uint8 `god3:"id=11,name=steps,class=authored,max=48"`
	// Anisotropy controls directional scattering. Positive values favour looking towards the sun.
	Anisotropy float32 `god3:"id=12,name=anisotropy,class=authored,min=-0.9,max=0.9"`
}

// DefaultSceneFog is a new SceneFog: a light grey haze that hides half of
// what is 70 m away, and thins to a third every 10 m up.
func DefaultSceneFog() SceneFog {
	return SceneFog{Color: mgl32.Vec3{0.5, 0.55, 0.6}, Density: 0.01, Falloff: 0.1, MaxOpacity: 1, Sun: 0.3}
}

// SceneDecal projects a material asset from the entity's
// world.global_transform onto the opaque surfaces inside its box, looking
// down the entity's local -Z. It is drawn once its material has loaded.
//
//god3:component name=gfx.decal id=16 version=1
type SceneDecal struct {
	// Material is the GUID of a material asset; the nil UUID is the default
	// material.
	Material uuid.UUID `god3:"id=1,name=material,class=authored,ref=asset:material"`
	// Size is the box: width, height and depth.
	Size mgl32.Vec3 `god3:"id=2,name=size,class=authored,min=0,unit=m"`
	// Color is linear RGBA and multiplies the material's base colour.
	Color mgl32.Vec4 `god3:"id=3,name=color,class=authored,min=0,colour"`
	// MaxAngle is how far a surface may turn away from the projector; 0 is
	// 70 degrees.
	MaxAngle float32 `god3:"id=4,name=max_angle,class=authored,min=0,max=1.5707964,unit=rad"`
	// Order sorts overlapping decals; higher ones cover lower ones.
	Order int32 `god3:"id=5,name=order,class=authored"`
}

// DefaultSceneDecal is a new SceneDecal: a white square metre, half a metre
// deep.
func DefaultSceneDecal() SceneDecal {
	return SceneDecal{Size: mgl32.Vec3{1, 1, 0.5}, Color: mgl32.Vec4{1, 1, 1, 1}}
}

// SceneLens gives the gfx.camera of the same entity a [Lens].
//
//god3:component name=gfx.lens id=18 version=1
type SceneLens struct {
	SkinDiffusion bool `god3:"id=17,name=skin_diffusion,class=authored"`
	// AutoExposure scales the image to a middle grey average. The factor
	// stays between 2^MinEV and 2^MaxEV, and follows a brighter scene at
	// SpeedUp and a darker one at SpeedDown.
	AutoExposure bool    `god3:"id=1,name=auto_exposure,class=authored"`
	MinEV        float32 `god3:"id=2,name=min_ev,class=authored,min=-16,max=16"`
	MaxEV        float32 `god3:"id=3,name=max_ev,class=authored,min=-16,max=16"`
	SpeedUp      float32 `god3:"id=4,name=speed_up,class=authored,min=0,unit=1/s"`
	SpeedDown    float32 `god3:"id=5,name=speed_down,class=authored,min=0,unit=1/s"`
	// Vignette darkens the corners, 1 to black. Grain is the strength of
	// the film grain.
	Vignette float32 `god3:"id=6,name=vignette,class=authored,min=0,max=1"`
	Grain    float32 `god3:"id=7,name=grain,class=authored,min=0,max=1"`
	// FStop is the aperture of depth of field; 0 keeps everything sharp.
	FStop float32 `god3:"id=8,name=f_stop,class=authored,min=0"`
	// FocusDistance is the distance along the view that is in focus.
	FocusDistance   float32 `god3:"id=9,name=focus_distance,class=authored,min=0,unit=m"`
	MotionBlur      float32 `god3:"id=10,name=motion_blur,class=authored,min=0,max=1"`
	MaxMotionPixels float32 `god3:"id=11,name=max_motion_pixels,class=authored,min=0,max=64"`
	MotionStart     float32 `god3:"id=12,name=motion_start,class=authored,min=0,unit=m"`
	DefocusPixels   float32 `god3:"id=13,name=defocus_pixels,class=authored,min=0,max=12"`
	SamplePairs     uint32  `god3:"id=14,name=sample_pairs,class=authored,min=0,max=8"`
	Contrast        float32 `god3:"id=15,name=contrast,class=authored,min=-1,max=1"`
	Vibrance        float32 `god3:"id=16,name=vibrance,class=authored,min=-1,max=1"`
}

// DefaultSceneLens is a new SceneLens, which changes nothing until a field
// is set.
func DefaultSceneLens() SceneLens {
	return SceneLens{MinEV: -4, MaxEV: 4, SpeedUp: 3, SpeedDown: 1, FocusDistance: 5}
}

// Lens returns the settings as a view takes them.
func (l *SceneLens) Lens() Lens {
	return Lens{SkinDiffusion: l.SkinDiffusion, AutoExposure: l.AutoExposure, MinEV: l.MinEV, MaxEV: l.MaxEV, SpeedUp: l.SpeedUp, SpeedDown: l.SpeedDown,
		Vignette: l.Vignette, Grain: l.Grain, FStop: l.FStop, FocusDistance: l.FocusDistance,
		MotionBlur: l.MotionBlur, MaxMotionPixels: l.MaxMotionPixels, MotionStart: l.MotionStart,
		DefocusPixels: l.DefocusPixels, SamplePairs: l.SamplePairs, Contrast: l.Contrast, Vibrance: l.Vibrance}
}

// Iris controls depth-of-field highlights. Zero gives a round pupil.
// Blades is 0 or 3–16. Rotation is in radians, Squeeze is the horizontal
// stretch (0 means 1). Roundness and CatEye range from 0 to 1.
type Iris struct {
	Blades                               int
	Rotation, Roundness, Squeeze, CatEye float32
}

// Optics specifies a per-view film gate and color transform.
type Optics struct {
	Iris Iris
	// Optional filmback height (metres), manual gain, centre metering
	// strength, radial distortion and glare. Zero values preserve defaults.
	SensorHeight, Gain, Meter, Distortion, Glare float32
	UseCurve                                     bool
	Curve                                        [17]mgl32.Vec3
}
