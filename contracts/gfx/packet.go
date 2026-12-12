package gfx

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/contracts/gfx/ibl"
	"uuid"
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

// MeshFormat is the vertex layout of [MeshData].
type MeshFormat uint8

// Mesh formats. A MeshPosNormal mesh is widened at upload with texture
// coordinate 0 and a tangent perpendicular to the normal, so it draws
// with untextured materials.
const (
	MeshPosNormal MeshFormat = iota
	MeshPosNormalUVTangent
)

// Floats returns the floats per vertex of f.
func (f MeshFormat) Floats() int {
	if f == MeshPosNormalUVTangent {
		return MeshFullVertexFloats
	}
	return MeshVertexFloats
}

// MeshData is an indexed triangle mesh with interleaved vertices. It is
// what the renderer consumes; the baked mesh format of contracts/assets
// converts to it without reordering when it is MeshPosNormalUVTangent.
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

// IndexRange is a range of a mesh's indices: Count indices from First.
type IndexRange struct{ First, Count uint32 }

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
	Revision    uint64
	Views       []View
	Instances   []Instance
	Palettes    []Palette
	Billboards  []Billboard
	Sun         DirectionalLight
	Lights      []Light
	Probes      []ProbePlacement
	Environment Environment
}

// Reset empties the packet and keeps its capacity.
func (p *FramePacket) Reset() {
	p.Frame, p.Tick, p.Alpha, p.Revision = 0, 0, 0, 0
	p.Views = p.Views[:0]
	p.Instances = p.Instances[:0]
	p.Palettes = p.Palettes[:0]
	p.Billboards = p.Billboards[:0]
	p.Lights = p.Lights[:0]
	p.Probes = p.Probes[:0]
	p.Sun = DirectionalLight{}
	p.Environment = Environment{}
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
)

// View is one camera rendering into a target: by default its own offscreen
// texture of Width by Height pixels, read back with [Renderer.ReadView].
// An offscreen view of zero width or height is skipped, not an error.
type View struct {
	Width, Height uint32
	Target        ViewTarget
	X, Y          uint32     // top-left surface pixel for TargetPanel
	View          mgl32.Mat4 // world to view
	Proj          mgl32.Mat4 // view to clip; use PerspectiveReverseZ
	Clear         Color
}

// Billboard is a transparent quad in world units. Zero axes give a soft
// camera-facing particle. A surface supplies two orthogonal unit axes
// and uses uniform opacity. Its layer is negated when seen from behind
// (the front normal is Right cross Up).
type Billboard struct {
	Position, Center mgl32.Vec3
	Right, Up        mgl32.Vec3
	HalfSize         mgl32.Vec2
	Color            mgl32.Vec4
	Emitter          uint32
	Layer            int32
}

// Influence blends up to four joints. Weights must sum to one.
type Influence struct {
	Joints  [4]uint16
	Weights [4]float32
}

const MaxPaletteJoints = 128
const MaxPalettes = 64

// Palette stores joint * inverse-bind matrices for one character. Multiple
// submeshes can share the same palette without duplicating the upload.
type Palette struct {
	Count    uint32
	Matrices [MaxPaletteJoints]mgl32.Mat4
}

// Instance is one mesh drawn with a material, a model transform and a
// colour. The renderer batches instances by (mesh, material).
type Instance struct {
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
	Transform mgl32.Mat4 // model to world; uniform scale
	Color     mgl32.Vec4 // linear RGBA, multiplies the base colour
}

// DirectionalLight is the sun.
type DirectionalLight struct {
	Direction mgl32.Vec3 // the direction light travels, world space
	Color     mgl32.Vec3 // linear RGB radiance; may exceed 1 (HDR)
	// Ambient is the environment's brightness when the packet has no sky
	// ([Environment.Sky] zero): a uniform environment of Color*Ambient.
	Ambient float32
	// Shadows turns on cascaded shadow maps for the sun.
	Shadows bool
	// ShadowDistance is how far from the camera shadows reach, in metres
	// (§6: there is no far plane). 0 means 40.
	ShadowDistance float32
	// Angle is the sun's angular diameter in radians: shadows soften with
	// the distance from their caster by this much. 0 means
	// [DefaultSunAngle]; below 0, shadows are hard.
	Angle float32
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
)

// Light is a point or spot light. A view shades with up to 8 of them
// (forward; clustered lighting is later, decision 0006) and up to 4
// shadowed spot lights; when a packet has more, the renderer picks by
// brightness at the camera, deterministically and with hysteresis, and
// counts the rest.
type Light struct {
	Type      LightType
	Position  mgl32.Vec3
	Direction mgl32.Vec3 // spot lights: where the cone points
	Color     mgl32.Vec3 // linear RGB
	Intensity float32    // multiplies Color; inverse-square falloff
	Range     float32    // metres; light fades to 0 there
	// Spot cone half-angles in radians: full intensity inside Inner,
	// none outside Outer.
	Inner, Outer float32
	// Shadows asks for a shadow map (§6 indoor lighting): one for a spot,
	// six cube faces for a point light.
	Shadows bool
	// Radius is the light source's size in metres: its shadows soften
	// with the distance from their caster. 0 means [DefaultLightRadius];
	// below 0, shadows are hard.
	Radius float32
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
}

// Sky is a procedural sky: a gradient from the ground through the horizon
// to the zenith, in linear HDR colours. It lights the scene as the
// environment (IBL) and is drawn behind it.
type Sky struct {
	Zenith, Horizon, Ground mgl32.Vec3
}

// Environment is the scene's image-based lighting and exposure.
type Environment struct {
	// IBL supplies a baked background and image-based lighting in place of Sky.
	// The maps must match the renderer probe size. Treat them as immutable
	// for the lifetime of all packets using them. Nil selects the procedural path.
	IBL *ibl.Map
	// Sky lights the scene and is drawn as the background when it is not
	// zero. A zero sky means a uniform environment of the sun's colour
	// times Sun.Ambient, and the view's clear colour as background.
	Sky Sky
	// Intensity scales the environment's light. 0 means 1.
	Intensity float32
	// Exposure scales the HDR image before ACES tone mapping. 0 means 1.
	Exposure float32
	// NoAO turns screen-space ambient occlusion off.
	NoAO bool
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
