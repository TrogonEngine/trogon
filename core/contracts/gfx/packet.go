package gfx

import (
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx/ibl"
)

// MeshID names a mesh uploaded with [Renderer.CreateMesh].
type MeshID uint64

// MeshVertexFloats is the number of floats per vertex of a
// [MeshPosNormal] mesh: position (3) and normal (3).
const MeshVertexFloats = 6

// MeshFullVertexFloats is the number of floats per vertex of a
// [MeshPosNormalUVTangent] mesh: position (3), normal (3), texture
// coordinate (2) and tangent (4, w is the bitangent sign), the layout the
// renderer draws with.
const MeshFullVertexFloats = 12

// MeshExtraVertexFloats is the number of floats per vertex of a
// [MeshPosNormalUVTangentUV1Color] mesh: the [MeshFullVertexFloats] of
// the standard layout, then a second texture coordinate (2) and a linear
// RGBA vertex colour (4).
const MeshExtraVertexFloats = 18

// MeshFormat is the vertex layout of [MeshData].
type MeshFormat uint8

// Mesh formats. A MeshPosNormal mesh is widened at upload with texture
// coordinate 0 and a tangent perpendicular to the normal, so it draws
// with untextured materials. A MeshPosNormalUVTangentUV1Color mesh adds a
// second UV set, which [MaterialTextures.UV1] selects per texture, and a
// vertex colour that multiplies the base colour (glTF TEXCOORD_1 and
// COLOR_0); meshes without them keep the cheaper MeshPosNormalUVTangent.
const (
	MeshPosNormal MeshFormat = iota
	MeshPosNormalUVTangent
	MeshPosNormalUVTangentUV1Color
)

// Floats returns the floats per vertex of f.
func (f MeshFormat) Floats() int {
	switch f {
	case MeshPosNormalUVTangent:
		return MeshFullVertexFloats
	case MeshPosNormalUVTangentUV1Color:
		return MeshExtraVertexFloats
	}
	return MeshVertexFloats
}

// MeshData is an indexed triangle mesh with interleaved vertices. It is
// what the renderer consumes; the baked mesh format of contracts/assets
// converts to it without reordering when it is MeshPosNormalUVTangent or
// MeshPosNormalUVTangentUV1Color with both extra attributes.
type MeshData struct {
	// Skin has one influence per vertex, or is empty for rigid geometry.
	Skin     []Influence
	Label    string
	Format   MeshFormat
	Vertices []float32 // Format.Floats() per vertex
	Indices  []uint32
	// Submeshes splits Indices into ranges drawn separately, each with
	// its own material ([Instance.Submesh]). Empty is one submesh of
	// every index.
	Submeshes []IndexRange
	// Meshlets cluster Indices (decision 0018): the renderer culls them on
	// the GPU, a cluster at a time, so only the clusters a camera can see
	// are drawn. They need one submesh. The plugins/assets/bake/meshopt
	// package builds them.
	Meshlets []Meshlet
	// LODs are simplified versions of the mesh, coarser in turn: the
	// renderer draws an instance with the coarsest whose Error looks
	// smaller than a pixel from the camera. They need one submesh.
	LODs []MeshLOD
	// Morphs are the shapes instances can be blended towards with
	// [Instance.Morphs].
	Morphs []MorphTarget
	// Baked is a motion of all vertices, played with [Instance.Play]. It
	// excludes Skin and Morphs. Vertices is the shape of an instance that
	// plays nothing.
	Baked *BakedMotion
}

// MeshLOD is a simplified version of a mesh: triangles over its vertices,
// optionally in meshlets, and the most it strays from the full mesh in
// object units.
type MeshLOD struct {
	Indices  []uint32
	Meshlets []Meshlet
	Error    float32
}

// Meshlet is a cluster of a mesh's triangles: IndexCount indices from
// FirstIndex, a bounding sphere, and a normal cone. Every triangle faces
// away from an eye at e when dot(normalize(ConeApex - e), ConeAxis) >=
// ConeCutoff; a ConeCutoff of 1 or more never culls.
type Meshlet struct {
	FirstIndex, IndexCount uint32
	Center                 mgl32.Vec3
	Radius                 float32
	ConeAxis               mgl32.Vec3
	ConeCutoff             float32
	ConeApex               mgl32.Vec3
}

// MaxMeshLODs is the most LODs a mesh may have.
const MaxMeshLODs = 7

// IndexRange selects Count consecutive items starting at First.
type IndexRange struct{ First, Count uint32 }

// PuddleRegion bounds a horizontal wet receiver in packet space. The
// centre Y sets its reflection plane and HalfSize gives XZ extents.
type PuddleRegion struct {
	Center   mgl32.Vec3
	HalfSize mgl32.Vec2
}

// FramePacket is everything the renderer needs for one frame. The
// simulation fills it at the end of PostUpdate (§3, §5.2); the renderer
// reads only the packet, never the world. It holds handles and values, no
// pointers into simulation state. Reset keeps the slices' capacity so a
// pooled packet is refilled without allocating.
//
// Stage A hands the packet over in the same loop, through [Packets].
// Extraction blends each instance's previous and current transform with
// the frame's alpha before it writes Transform (§3: interpolated transform
// propagation, then extraction), so the renderer draws the blend and never
// sees the simulation.
type FramePacket struct {
	Frame uint64  // frame number, for logs and stats
	Tick  uint64  // last simulated tick
	Alpha float32 // interpolation alpha the transforms were blended with
	// Revision is the world revision the packet was extracted from.
	// [Renderer.Settled] answers for a revision.
	Revision uint64
	// Elapsed is the real time of the frame that filled the packet, in
	// seconds. Auto exposure moves by it each time the packet is drawn; 0
	// holds it still.
	Elapsed   float32
	Views     []View
	Instances []Instance
	// PuddleRegions describes candidate planes for reflective wet materials.
	// An empty list uses simulated pools or the climate water level.
	PuddleRegions []PuddleRegion
	// GIProxies replaces the visible geometry for automatic indirect
	// lighting only. Supply rigid, low-cost meshes in packet coordinates.
	// Lights, sun and the probe grid are shared with the visible scene.
	// An empty list traces the original geometry including deformation.
	GIProxies         []Instance
	Palettes          []Palette
	Joints            []mgl32.Mat4 // named by Palettes
	Billboards        []Billboard
	GaussianSH        []mgl32.Vec3 // spherical harmonic coefficients indexed by Billboard.GaussianSH
	GaussianMaterials []GaussianMaterial
	GPUEmitters       []GPUEmitter
	Looks             []ParticleLook // named by Billboard.Look
	Sun               DirectionalLight
	Lights            []Light
	// LightSpectra holds spectral multipliers in spectral reference
	// captures. Sources have one-based indices. Zero uses RGB alone.
	LightSpectra []Spectrum
	Probes       []ProbePlacement
	Environment  Environment
	Fog          Fog
	Decals       []Decal
	Morphs       []MorphWeight // named by Instance.Morphs
	// Moon is a second directional light: the moon beside the sun, or a
	// second sun. Its Ambient is not used. When both have shadows, the sun's ShadowDistance holds for both.
	Moon DirectionalLight
	// Capsules shade the ambient light around characters.
	Capsules []Capsule
	// CapsuleJoints records the bindings made by AddCapsules for animated playback.
	CapsuleJoints []CapsuleJoint
	// Portals are the mirrors and the openings to other places.
	Portals []Portal
	// FogVolumes are patches of fog. A view draws up to MaxFogVolumes.
	FogVolumes []FogVolume
	// Strikes are the strokes of lightning. The first MaxStrikes are drawn.
	Strikes []Strike
	// Volumes are the smoke, fire and clouds with a shape of their own.
	Volumes []Volume
	// Liquids are the simulated liquids to draw.
	Liquids []Liquid
	// PostVolumes blend looks into places, on top of the renderer's own.
	// Higher priority blends last.
	PostVolumes []PostProcessVolume
	// HeatVolumes are patches of hot air. A view draws up to MaxHeatVolumes.
	HeatVolumes []HeatVolume
	// Plays are what instances of meshes with a [BakedMotion] do, named by
	// [Instance.Play], and PlaySeconds the time they follow.
	Plays       []ClipPlay
	PlaySeconds float64
	// Trails is the ground that keeps tracks, and TrailStamps what pressed
	// them, by rising serial.
	Trails      TrailField
	TrailStamps []TrailStamp
	// Grass bends plants away from what moves through them.
	Grass GrassField
	// GrassPushers are the things that move through them.
	GrassPushers []GrassPusher
	// HairVolumes are the places where hair shades itself.
	HairVolumes []HairVolume
}

// Reset empties the packet and keeps its capacity.
func (p *FramePacket) Reset() {
	p.Frame, p.Tick, p.Alpha, p.Revision = 0, 0, 0, 0
	p.Views = p.Views[:0]
	p.Instances = p.Instances[:0]
	p.PuddleRegions = p.PuddleRegions[:0]
	p.GIProxies = p.GIProxies[:0]
	p.Palettes = p.Palettes[:0]
	p.Joints = p.Joints[:0]
	p.Billboards = p.Billboards[:0]
	p.GaussianSH = p.GaussianSH[:0]
	p.GaussianMaterials = p.GaussianMaterials[:0]
	p.GPUEmitters = p.GPUEmitters[:0]
	p.Looks = p.Looks[:0]
	p.Lights = p.Lights[:0]
	p.LightSpectra = p.LightSpectra[:0]
	p.Probes = p.Probes[:0]
	p.Sun, p.Moon = DirectionalLight{}, DirectionalLight{}
	p.Environment = Environment{}
	p.Elapsed, p.Fog, p.Decals = 0, Fog{}, p.Decals[:0]
	p.Morphs = p.Morphs[:0]
	p.Capsules = p.Capsules[:0]
	p.CapsuleJoints = p.CapsuleJoints[:0]
	p.Portals = p.Portals[:0]
	p.FogVolumes = p.FogVolumes[:0]
	p.Strikes = p.Strikes[:0]
	p.Volumes = p.Volumes[:0]
	p.Liquids = p.Liquids[:0]
	p.PostVolumes = p.PostVolumes[:0]
	p.HeatVolumes = p.HeatVolumes[:0]
	p.Plays, p.PlaySeconds = p.Plays[:0], 0
	p.Trails, p.TrailStamps = TrailField{}, p.TrailStamps[:0]
	p.Grass, p.GrassPushers = GrassField{}, p.GrassPushers[:0]
	p.HairVolumes = p.HairVolumes[:0]
}

// ViewTarget says where a view is drawn.
type ViewTarget uint8

// View targets.
const (
	// TargetOffscreen draws into a texture the renderer owns, of the
	// view's Width by Height. Read it back with [Renderer.ReadView].
	TargetOffscreen ViewTarget = iota
	// TargetSurface draws into the window's swapchain image (see
	// [SurfaceDevice]). The image's size wins over the view's Width and
	// Height; a frame with no image skips the view.
	TargetSurface
	// TargetPanel renders offscreen and copies Width by Height pixels
	// into the surface at X,Y. It owns the surface for this frame:
	// pixels outside the panel are cleared before the UI overlay.
	TargetPanel
	// TargetTexture draws into the view's Texture, made by [ViewTextures],
	// before the views with other targets, which then show this frame's
	// picture. In the view itself, and in the TargetTexture views drawn
	// before it, the texture holds the picture of the frame before: a camera
	// may look at its own screen.
	TargetTexture
)

// Foveation protects the gaze area during adaptive shading. Center is
// normalized from the top left of this view. Radius and Transition are
// fractions of its shorter dimension. Zero Radius disables gaze tracking.
// Zero Transition uses one radius of gradual falloff.
type Foveation struct {
	Center             mgl32.Vec2
	Radius, Transition float32
}

// View is one camera rendering into a target: by default its own offscreen
// texture of Width by Height pixels, read back with [Renderer.ReadView].
// An offscreen view of zero width or height is skipped, not an error.
type View struct {
	Water         WaterMedium // optional local waterline and optical medium
	Foveation     Foveation
	Optics        Optics
	Width, Height uint32
	Target        ViewTarget
	X, Y          uint32     // top-left surface pixel for TargetPanel
	View          mgl32.Mat4 // world to view
	Proj          mgl32.Mat4 // view to clip; use PerspectiveReverseZ
	Clear         Color
	Lens          Lens
	// Texture is what a TargetTexture view draws into. Width and Height 0
	// are the texture's size; another size is scaled to fit it.
	Texture TextureID
	// Interval is the least time in seconds between two pictures of a
	// TargetTexture view, by the packets' Elapsed. 0 draws every frame.
	Interval float32
	// WhenSeen leaves a TargetTexture view out of the frames in which no
	// instance with a material that uses Texture is in another view.
	WhenSeen bool
	// Clip is a world plane (normal, offset). When it is not zero, only what
	// has dot(normal, position) + offset >= 0 is drawn, exactly to the
	// pixel. The camera must be on the other side. Do not put it in Proj.
	Clip mgl32.Vec4
}

// GaussianMaterial describes a relightable surface in world space. Diffuse
// is linear reflectance. Roughness is perceptual, from zero to one.
type GaussianMaterial struct {
	Normal, Diffuse mgl32.Vec3
	Roughness       float32
}

// Billboard is a transparent quad in world units. Zero axes give a soft
// camera-facing particle. Up alone, a unit vector, gives a streak: its long
// side follows Up and it turns around Up to face the camera. A surface
// supplies two orthogonal unit axes and uses uniform opacity. Its layer is
// negated when seen from behind (the front normal is Right cross Up).
type Billboard struct {
	// GaussianDepth selects a 3D Gaussian when positive. HalfSize then
	// gives the first two standard deviations along Right and Up, and
	// GaussianDepth the third along their cross product.
	GaussianDepth float32
	// GaussianSH names 1, 4, 9 or 16 RGB coefficients in FramePacket.GaussianSH.
	// Zero count uses the billboard colour alone.
	GaussianSH IndexRange
	// GaussianMaterial is a one-based index into FramePacket.GaussianMaterials.
	// Zero selects captured radiance.
	GaussianMaterial uint32
	// PackedCloud and PackedIndex select a record uploaded by AppendCompressedPLY.
	// Position and axes remain available to the CPU for sorting and culling.
	PackedCloud TextureID
	PackedIndex uint32
	// MotionID is stable for the life of a particle. Zero disables tracking.
	// IDs are independent of mesh motion IDs and shared by all views.
	MotionID         uint64
	Position, Center mgl32.Vec3
	Right, Up        mgl32.Vec3
	HalfSize         mgl32.Vec2
	Color            mgl32.Vec4
	Emitter          uint32
	Layer            int32
	// Look is the index of the look in the packet's Looks, plus one. Zero is
	// the zero ParticleLook: an unlit soft disc.
	Look uint32
	// Age is the share of the particle's life that has passed, Seconds the
	// time since its birth and Seed a number in [0, 1) that stays with it.
	// Particle shaders read them.
	Age, Seconds, Seed float32
	// Spin turns a camera-facing particle counterclockwise, in radians.
	Spin float32
}

// ParticleLook is how billboards are shaded. All billboards of one source
// usually share one.
type ParticleLook struct {
	// ShadowOpacity scales alpha for soft particle shadows on surfaces.
	// Zero disables shadows. Additive and unseen particles cast none.
	ShadowOpacity float32
	// Shader is the [ParticleShaderOf] a shader added with
	// [ParticleShaders]. Zero is the built-in soft disc.
	Shader ParticleShader
	// Params are the shader's own settings.
	Params mgl32.Vec4
	// Blend is how the colour is laid over what is behind.
	Blend ParticleBlend
	// Light is how much of the colour takes the scene's light, from 0 (all
	// of it glows by itself) to 1.
	Light float32
	// Scatter is how much light passes through, from 0 (a solid surface, dark
	// on the far side) to 1 (thin smoke, lit the same from every side).
	Scatter float32
	// Round bends the lit surface from a flat card (0) to a ball (1).
	Round float32
	// Texture, when not zero, is an image from [Renderer.UploadTexture]
	// drawn over the quad. The built-in particle shows it, tinted by the
	// billboard's colour, instead of its disc; a particle shader reads it
	// as Particle.texel. A texture the renderer does not know draws as none
	// (white in the 2D scene).
	Texture TextureID
	// Atlas cuts the texture into a grid of Atlas[0] columns by Atlas[1]
	// rows of frames, numbered left to right from the top row. Zero is one.
	Atlas [2]uint16
	// Flipbook picks the frame of the atlas each particle shows.
	Flipbook Flipbook
	// Soft fades the particle out over this many metres in front of the
	// scene behind it, so it meets the ground and walls without a hard
	// line. Zero keeps the hard edge. The 2D scene ignores it.
	Soft float32
	// Heat makes the air around the particle shimmer, times the opacity of
	// its colour's alpha: 1 for the hot air over a fire. The particle itself
	// is drawn too, unless Blend is ParticleUnseen. The 2D scene ignores it.
	Heat float32
}

// ParticleBlend is how a particle's colour is laid over what is behind it.
type ParticleBlend uint8

// Particle blends.
const (
	// ParticleAlpha covers what is behind by the colour's alpha.
	ParticleAlpha ParticleBlend = iota
	// ParticleAdditive adds the colour, times its alpha, to what is behind:
	// fire and magic.
	ParticleAdditive
	// ParticlePremultiplied takes a colour already multiplied by its alpha:
	// it covers what is behind by the alpha and adds the colour, so one
	// texture can hold both glowing and covering parts.
	ParticlePremultiplied
	// ParticleUnseen draws nothing but the Heat of the particle.
	ParticleUnseen
)

// Flipbook picks the frame of a look's atlas that a particle shows. The
// zero Flipbook shows the first frame all its life.
type Flipbook struct {
	// Frames is how many frames play, from the first; zero is every frame
	// of the atlas.
	Frames uint16
	// Rate plays the frames at this many per second of the particle's
	// Seconds. Zero spreads them over its life instead, by its Age, when
	// the atlas has more than one frame.
	Rate float32
	// Loop starts again after the last frame; otherwise the last frame
	// stays. Without Rate the frames play once over the life either way.
	Loop bool
	// Blend cross-fades each frame into the next.
	Blend bool
	// Random starts each particle at a frame picked by its Seed, so a
	// still atlas gives each particle one of its pictures.
	Random bool
}

// ParticleShader identifies a particle shader by its name. It holds no
// pointer, so a packet can carry it.
type ParticleShader uint64

// ParticleShaderOf returns the identifier of a name: its 64-bit FNV-1a hash,
// or zero for an empty name.
func ParticleShaderOf(name string) ParticleShader {
	if name == "" {
		return 0
	}
	h := uint64(14695981039346656037)
	for i := range len(name) {
		h = (h ^ uint64(name[i])) * 1099511628211
	}
	return ParticleShader(h)
}

// ParticleShaders draws billboards with shaders the program adds. The 3D
// renderer and the 2D scene both implement it, with the same shader text.
type ParticleShaders interface {
	// AddParticleShader compiles the WGSL of one particle shader and makes it
	// available to [ParticleLook.Shader]. The text defines
	//
	//	fn surface(p: Particle) -> Surface
	//
	// and may define its own helpers. Adding a name again replaces its text;
	// when the new text does not compile, the old one stays in use. Call it
	// between frames.
	AddParticleShader(name, wgsl string) error
}

// Influence blends up to four joints. Weights must sum to one.
type Influence struct {
	Joints  [4]uint16
	Weights [4]float32
}

// MaxPaletteJoints is the most joints one [Palette] has, and MaxFrameJoints
// the most that all those of a packet have together. A renderer leaves out
// what is drawn with a palette past that, and counts it in
// [RenderStats].JointOverflows.
const (
	MaxPaletteJoints = 128
	MaxFrameJoints   = 1 << 16
)

// Palette is a range of [FramePacket.Joints]: the matrices joint *
// inverse-bind of one character. Its submeshes and parts can share it.
type Palette struct{ First, Count uint32 }

// AddPalette appends a palette of n joints. It returns the number for
// [Instance.Palette] and the matrices to fill in, which hold anything until
// then and stay good until the next call.
func (p *FramePacket) AddPalette(n int) (palette uint32, joints []mgl32.Mat4) {
	first := len(p.Joints)
	p.Joints = slices.Grow(p.Joints, n)[:first+n]
	p.Palettes = append(p.Palettes, Palette{uint32(first), uint32(n)})
	return uint32(len(p.Palettes)), p.Joints[first:]
}

// Instance is one mesh drawn with a material, a model transform and a
// colour. The renderer batches instances by (mesh, material).
type Instance struct {
	// MotionID identifies one moving opaque, masked or glass part (including skin and morphs) across frames for temporal
	// reconstruction. Use a distinct, stable nonzero value per visible part.
	// Zero uses only camera motion. Assign a fresh ID after teleporting.
	MotionID uint64
	// Fade is a signed screen-coverage threshold for cell transitions.
	// Zero is fully visible. Positive values fade out, negative values
	// admit the complementary pixels of the incoming representation.
	Fade    float32
	Entity  uuid.UUID // optional picking identity, zero for anonymous geometry
	Palette uint32    // one-based index in FramePacket.Palettes, zero for rigid meshes
	Mesh    MeshID
	// Material is 0 for the default material: white, dielectric,
	// roughness 0.6, tinted by Color.
	Material MaterialID
	// Submesh is the part of the mesh drawn: an index into
	// [MeshData.Submeshes], 0 for a mesh without any. An instance of a
	// submesh the mesh does not have is not drawn.
	Submesh   uint32
	Transform mgl32.Mat4 // model to world; the scale may be uneven or mirrored
	Color     mgl32.Vec4 // linear RGBA, multiplies the base colour
	// Morphs are the weights of the mesh's morph targets; those not in it
	// are 0.
	Morphs MorphRange
	// ReflectInWater opts this opaque or masked part into planar ocean captures.
	ReflectInWater bool
	// Channels are the light channels the instance is in, one per bit. A
	// light reaches it, and it casts that light's shadows, when the two
	// share a channel. Zero is every channel.
	Channels uint8
	// Play is the one-based index in [FramePacket.Plays] of what a mesh with
	// a [BakedMotion] does. Zero leaves it still.
	Play uint32
}

// DirectionalLight is the sun.
type DirectionalLight struct {
	// Spectrum is a one-based index into FramePacket.LightSpectra.
	Spectrum  uint32
	Direction mgl32.Vec3 // the direction light travels, world space
	Color     mgl32.Vec3 // linear RGB radiance; may exceed 1 (HDR)
	// Ambient is the environment's brightness when the packet has no sky
	// ([Environment.Sky] zero): a uniform environment of Color*Ambient.
	Ambient float32
	// Shadows turns on cascaded shadow maps for the sun. Traced and
	// path-traced views test rays instead, also only when it is set.
	Shadows bool
	// ShadowDistance is how far from the camera shadows reach, in metres
	// (§6: there is no far plane). 0 means 40.
	ShadowDistance float32
	// Angle is the sun's angular diameter in radians: shadows soften with
	// the distance from their caster by this much. 0 means
	// [DefaultSunAngle]; below 0, shadows are hard.
	Angle float32
	// Channels are the light channels it lights ([Instance.Channels]).
	// Zero is every channel.
	Channels uint8
}

// DefaultSunAngle is the sun's angular diameter seen from the Earth,
// about half a degree.
const DefaultSunAngle = 0.0093

// DefaultLightRadius is the size of a point or spot light's source, in
// metres, when [Light.Radius] is 0.
const DefaultLightRadius = 0.05

// LightType is the kind of a [Light].
type LightType uint8

// Light types.
const (
	LightPoint LightType = iota
	LightSpot
	// LightRect is a rectangle of Width by Height metres that glows on
	// its front side, the one Direction points to.
	LightRect
	// LightDisc is a disc of Width metres across that glows on its front
	// side, the one Direction points to.
	LightDisc
	// LightTube is a glowing tube with round ends, Width metres long and
	// Height metres thick. It lies along the side that is a rectangle's
	// Width, and glows all around.
	LightTube
)

// Light is a point, spot or area light. A view shades with up to
// MaxLights of them (the renderer's own limit), each pixel with those of
// its cluster (clustered forward lighting, decision 0006); a point or spot
// light can cast shadows, up to the renderer's shadow slots. When a packet
// has more lights, the renderer picks by brightness at the camera,
// deterministically and with hysteresis, and counts the rest.
type Light struct {
	// Spectrum is a one-based index into FramePacket.LightSpectra.
	Spectrum uint32
	// Projector selects a high-resolution distribution in renderer settings (one-based).
	Projector uint8
	Type      LightType
	Position  mgl32.Vec3 // an area light's centre
	// Direction is where a spot light's cone points, and the way an area
	// light's front side faces.
	Direction mgl32.Vec3
	Color     mgl32.Vec3 // linear RGB
	// Intensity multiplies Color; light falls off with the inverse square
	// of the distance. An area light is as bright straight in front of it,
	// far away, as a point light of the same intensity, and spreads that
	// light over its area: the larger, the softer its highlights.
	Intensity float32
	// Range is in metres: the light fades to 0 there, measured from an
	// area light's surface.
	Range float32
	// Spot cone half-angles in radians: full intensity inside Inner,
	// none outside Outer.
	Inner, Outer float32
	// Shadows asks for a shadow map (§6 indoor lighting): one for a spot,
	// six cube faces for a point light. An area light casts from its
	// centre: one face over its front, and a second over its back when it
	// is two-sided; its size softens the shadow and Radius is unused. A
	// tube light casts from its centre too, six faces like a point light.
	Shadows bool
	// ShadowNear moves the shadow camera's near plane away from a distant
	// source for higher depth precision. Casters closer than this are clipped.
	// Zero selects the ordinary 5 cm minimum.
	ShadowNear float32
	// Radius is the light source's size in metres: its shadows soften
	// with the distance from their caster. 0 means [DefaultLightRadius];
	// below 0, shadows are hard.
	Radius float32
	// Width and Height are an area light's size in metres: a rectangle's
	// sides along its right and Up axes, a disc's diameter (Width), a
	// tube's length and diameter.
	Width, Height float32
	// Up is the direction of a rectangle's Height side, turned to lie in
	// its plane; zero means world +Y (or +Z for a light facing up or down).
	Up mgl32.Vec3
	// TwoSided makes an area light glow on its back side too.
	TwoSided bool
	// Profile gives four relative gains sampled at equal cosine intervals
	// from the light axis to the spot edge or the back of a point light.
	// Each gain is clamped to [0,1]. All zero keeps the default distribution.
	Profile mgl32.Vec4
	// Pattern is a 4x4 spot projection. Bit zero is the top left, one
	// transmits light. A zero mask disables the pattern.
	Pattern uint32
	// Volumetric scales local fog illumination. Zero disables scattering.
	Volumetric float32
	// Channels are the light channels it lights ([Instance.Channels]).
	// Zero is every channel.
	Channels uint8
	// Image is one plus the index of a picture given to the renderer
	// (render.Config.LightImages), which tints the light: a spot throws it
	// over its cone like a slide, a point light all around, and a rectangle
	// or disc shows it on its face. Zero is none.
	Image uint8
}

// ProbePlacement places a room probe ([Renderer.CreateProbe]) for this
// frame: where it was captured from and the room's box it covers. An
// instance whose position is inside a probe's box takes its indirect
// light from that probe, box-projected (§6 indoor lighting); others use
// the environment.
type ProbePlacement struct {
	Probe          ProbeID
	Position       mgl32.Vec3 // capture point, inside the box
	BoxMin, BoxMax mgl32.Vec3
	Intensity      float32 // 0 means 1
	RefreshFrames  uint32  // 0 for explicit captures only, otherwise minimum frames between live updates
}

// Sky is a procedural sky: a gradient from the ground through the horizon
// to the zenith, in linear HDR colours. It lights the scene as the
// environment (IBL) and is drawn behind it.
type Sky struct {
	Zenith, Horizon, Ground mgl32.Vec3
}

// AmbientOcclusion controls screen-space shading of nearby surfaces.
type AmbientOcclusion struct {
	// Horizon integrates paired depth horizons and steers diffuse lighting with the bent normal.
	Horizon                bool
	Radius, Strength, Bias float32
	// ClampToEdge extends the last visible depth sample beyond the image.
	// Use it in enclosed rooms where walls continue outside the viewport.
	// By default samples outside the viewport contribute no occlusion.
	ClampToEdge bool
}

// VolumetricFog is a world-space medium integrated up to scene depth.
// Colours are linear. The zero value disables fog.
type VolumetricFog struct {
	// SunShafts adds linear RGB scattering along sunlit segments inside
	// the sun shadow cascades. Zero disables the extra directional light.
	SunShafts mgl32.Vec3
	// SunShaftDistance fades shafts out by this view depth in metres.
	// Zero uses the last shadow cascade. The rest of the fog is unaffected.
	SunShaftDistance float32
	// GroundBounce approximates diffuse reflected light near the fog base.
	GroundBounce          mgl32.Vec3
	Density               float32    // extinction per world unit at and below BaseHeight
	Color                 mgl32.Vec3 // ambient in-scattering
	BaseHeight, Falloff   float32    // density above the base decays exponentially per unit
	Start, Distance       float32    // clear foreground and maximum integration distance (default 200)
	Sun, Anisotropy       float32    // directional scattering strength and asymmetry (-0.9 to 0.9)
	NoiseScale, Variation float32    // noise cells per world unit, amount (0 to 1)
	Offset                mgl32.Vec3 // wind and floating-origin compensation in world units
	Steps                 int        // 0 selects 12, limited to 1..48
}

// WindTunnel adds flow along the segment from Start to End in packet
// XZ coordinates. Flow falls smoothly to zero at Radius from the segment.
type WindTunnel struct {
	Start, End    mgl32.Vec2
	Radius, Speed float32
}

// WindShelter leaves a wake downstream of a building, ridge or wall.
// Instance selects the one-based packet instance whose transformed mesh
// bounds to use. Otherwise Center and Half specify a box in packet space.
// Strength ranges from zero (solid by default) to one (fully solid).
type WindShelter struct {
	Instance     uint32
	Center, Half mgl32.Vec3
	Strength     float32
}

// Wind drives materials with a nonzero WindBend. Velocity is in metres per
// second. Offset is the absolute XZ coordinate of the packet origin.
type Wind struct {
	Velocity, Offset mgl32.Vec2
	Seconds, Gust    float32
	Tunnels          [4]WindTunnel
	Shelters         [4]WindShelter
}

// CloudLayer is a horizontal bank of drifting volumetric clouds. Density
// zero disables it. Offset includes wind travel and origin compensation.
type CloudLayer struct {
	BaseHeight, Thickness, Density float32
	Coverage, Scale, Distance      float32
	ShadowStrength                 float32 // direct sunlight attenuation, 0 disables, 1 uses full extinction
	Offset                         mgl32.Vec2
	Steps                          int
}

// Daylight adds a sun disc to a procedural sky and aerial perspective to
// opaque geometry. Both are optional. Units are metres and radians.
type Daylight struct {
	// Night blends the procedural sky, sea and clouds into moonlight
	// (0 to 1). At night the directional light supplies the moon.
	Night           float32
	StarAngle       float32 // rotation of the star field, in radians
	SunRadius       float32 // angular radius, zero keeps the ordinary sky
	Haze            float32 // extinction per metre, zero disables aerial perspective
	Start, Distance float32 // clear foreground and optional full horizon fade
}

// Environment is the scene's image-based lighting and exposure.
type Environment struct {
	// SkySpectrum selects a one-based FramePacket.LightSpectra entry
	// for the sky, including image-based lighting.
	SkySpectrum uint32
	Climate     Climate
	// HalfResolutionAtmosphere integrates fog and clouds at half the
	// scene width and height, then reconstructs them using opaque depth.
	HalfResolutionAtmosphere bool
	Daylight                 Daylight
	Wind                     Wind
	Clouds                   CloudLayer
	Fog                      VolumetricFog
	// IBL supplies image-based lighting. When Air is enabled it draws the
	// sky and distance haze while the map still lights surfaces.
	// The maps must match the renderer probe size. Treat them as immutable
	// for the lifetime of all packets using them. Nil selects the procedural path.
	IBL *ibl.Map
	// Sky lights the scene and is drawn as the background when it is not
	// zero. A zero sky means a uniform environment of the sun's colour
	// times Sun.Ambient, and the view's clear colour as background.
	Sky Sky
	// SkyRefreshFrames limits procedural lighting updates during a
	// continuous Daylight animation. The visible sky still changes every
	// frame. Ignored when the cube itself is the visible background.
	// With a value > 1, live probes keep their own RefreshFrames cadence.
	// Leave zero for cuts, stills and the final frame of an animation.
	SkyRefreshFrames uint32
	// Intensity scales the environment's light. 0 means 1.
	Intensity float32
	// Exposure scales the HDR image before ACES tone mapping. 0 means 1.
	Exposure float32
	// NoAO turns screen-space ambient occlusion off.
	NoAO bool
	// AO tunes screen-space ambient occlusion. Zero values use the
	// existing defaults (0.6 world units, strength 1, bias 0.03).
	AO AmbientOcclusion
	// Bloom is how much of the blurred image is mixed in before tone
	// mapping, so bright and emissive surfaces glow. 0 means
	// [DefaultBloom].
	Bloom float32
	// NoBloom turns bloom off.
	NoBloom bool
	// RayTracing traces rays on the GPU each frame (decision 0017): the
	// sun's shadows, ambient occlusion and mirror-like reflections, through
	// a BVH of the frame's meshes. It replaces sun shadow maps, contact
	// shadows and SSAO.
	RayTracing bool
	// Irradiance is baked indirect light (decision 0017): inside its box
	// it replaces the environment's diffuse light. Nil means none.
	Irradiance *IrradianceVolume
	// NoContactShadows turns off the short screen-space shadows that the
	// sun casts where small details touch (in the ambient occlusion pass).
	NoContactShadows bool
	// LightTracing traces lighting per pixel in place of the raster lights.
	LightTracing LightTracing
	// Caustics adds light focused by glass and polished metal.
	Caustics Caustics
	// GlassDispersion spreads what is seen through glass with an
	// [MaterialOptics.AbbeNumber] into colours. Off, that number only
	// affects spectral reference captures.
	GlassDispersion bool
	// Air draws a physically based atmosphere in place of Sky.
	Air Air
	// Aerosols are moving local additions to the planetary haze when Air is on.
	Aerosols [4]Aerosol
	// FogVolumes sets how the packet's fog volumes are drawn.
	FogVolumes FogVolumeSettings
	// CloudCover draws painted clouds in place of the Clouds.
	CloudCover CloudCover
	// UpperCloudCover is an optional second independently painted deck.
	// Its base must be at or above the top of the lower cover.
	UpperCloudCover CloudCover
	// RainShadows tests visibility from rain to the sun and moon against
	// opaque scene casters, including those outside the camera frustum.
	RainShadows bool
	// Optics adds rainbows and ice halos.
	Optics SkyOptics
	// Aurora adds northern lights.
	Aurora Aurora
}

// IrradianceVolume is baked diffuse light: a grid of Res probes spread
// evenly from Min to Max, corners included (an axis of one probe puts it
// halfway). Probe (i, j, k) is SH[i + Res[0]·(j + Res[1]·k)]: the L1
// spherical harmonics of E(n)/π, the cosine-weighted mean radiance around
// n, already convolved, as RGB coefficients c0 (Y00), c1 (Y1,-1, along y),
// c2 (Y10, along z) and c3 (Y11, along x). A surface of normal n and
// diffuse colour d reflects d · max(0, 0.282095·c0 + 0.488603·(c1·n.y +
// c2·n.z + c3·n.x)); the volume is not scaled by Environment.Intensity.
// It holds the sky as the scene occludes it, emissive surfaces and
// bounced light, but not the sun or lights seen directly, which the
// renderer draws. The plugins/assets/bake/gi package bakes one.
//
// The renderer uploads it when the pointer or Version changes.
type IrradianceVolume struct {
	Min, Max mgl32.Vec3
	Res      [3]int
	SH       [][4][3]float32
	Version  uint64
}

// MaxIrradianceProbes is the most probes an IrradianceVolume may hold.
const MaxIrradianceProbes = 1 << 16

// DefaultBloom is the bloom strength of an Environment that sets none.
const DefaultBloom = 0.04
