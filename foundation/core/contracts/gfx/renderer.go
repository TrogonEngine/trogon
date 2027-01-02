package gfx

import (
	"fmt"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// PassOrder places a pass in the frame. Lower runs first.
type PassOrder int

// The built-in pass slots (§6).
const (
	PassShadow      PassOrder = 100
	PassOpaque      PassOrder = 200
	PassSky         PassOrder = 250
	PassTransparent PassOrder = 300
	PassDebugDepth  PassOrder = 320 // depth-tested lines, gizmos, outlines
	PassPost        PassOrder = 350
	PassOverlay     PassOrder = 400
	PassUI          PassOrder = 500
)

// Pass records commands for one view. The renderer opens a render pass on
// the view's colour and depth targets before Encode and closes it after;
// the first pass of a view clears them. Passes with equal order run in
// registration order.
//
// With the built-in passes on, the colour target of passes before
// [PassPost] is the view's linear HDR target (RGBA16Float, §6); the
// built-in tone-mapping pass at PassPost writes the view's output, and
// later passes (overlay, UI) draw onto the output.
type Pass interface {
	Name() string
	Encode(ctx *PassContext) error
}

// TargetPass is a [Pass] that draws into targets of its own, such as shadow
// maps, the ambient-occlusion buffer or the tone-mapped output. The
// renderer opens no render pass for it: Encode begins and ends its own on
// ctx.Cmds. A pass that writes the view's colour or depth target loads it
// as ctx.ColorLoad or ctx.DepthLoad say and then sets them to LoadKeep.
type TargetPass interface {
	Pass
	OwnTargets() bool
}

// PassContext is what a pass gets for one view of one frame. It is only
// valid during Encode.
type PassContext struct {
	Samples   uint8 // sample count of Color during this pass
	Packet    *FramePacket
	View      *View
	ViewIndex int
	// Frame counts the renderer's frames from 1. Views come in any order and
	// some not at all, so a pass starts its work for a frame when Frame
	// changes, not at view 0.
	Frame uint64
	// Cmds is the frame's command list. A pass appends draws; it does not
	// begin or end render passes.
	Cmds      *CommandList
	Pipelines PipelineCache
	// FrameGroup is bind group 0 for this view (view-projection and sun),
	// matching the layout from [Renderer.FrameLayout].
	FrameGroup  BindGroupID
	ColorFormat TextureFormat
	Depth       DepthState // reverse-Z, Depth32Float

	// Width and Height are the view's size in pixels.
	Width, Height uint32
	// Color and DepthTarget are the textures the renderer opens passes on
	// for this view (the HDR target before PassPost when the built-in
	// passes are on). They can be larger than the view: render targets
	// are allocated in size buckets (§15.11), and the view is their
	// top-left Width by Height pixels. A TargetPass that begins its own
	// render pass on them sets RenderPassDesc.Width and Height to the
	// view's size, and a shader that samples them maps pixels with the
	// Frame's target size (frame.target_size), not its viewport.
	// After tone mapping Color is the output, and the scene depth in
	// DepthTarget may have another resolution or a border around the
	// view: a TargetPass that reads it finds the texel of an output pixel
	// with overlay_texel of overlay_depth.wgsl.
	Color, DepthTarget TextureID
	// ColorLoad and DepthLoad say how the next pass on the view's colour
	// and depth targets must load them: LoadClear until a pass has drawn.
	ColorLoad, DepthLoad LoadOp
	// ClearColor is the view's clear colour.
	ClearColor Color
}

// ShaderProgram is a WGSL source the pipeline cache builds variants of.
//
// Feature keys select variants: bit i of [PipelineKey.Features] defines
// Features[i] for the source's #ifdef / #ifndef / #else / #endif lines.
type ShaderProgram struct {
	Name          string
	WGSL          string
	Features      []string
	VertexEntry   string
	FragmentEntry string
	// BindGroupLayouts are the pipeline's groups in order; group 0 is
	// usually [Renderer.FrameLayout].
	BindGroupLayouts []BindGroupLayoutID
	// VertexLayouts are the vertex layouts the program can be used with;
	// [PipelineKey.VertexLayout] picks one.
	VertexLayouts [][]VertexBufferLayout
}

// PipelineKey identifies one pipeline: shader variant, vertex layout,
// blend, depth, culling and sample count (§6). It is comparable and holds
// no pointer.
type PipelineKey struct {
	Shader       string
	Features     uint32
	VertexLayout uint8
	Topology     Topology
	Cull         CullMode
	Blend        BlendMode
	Depth        DepthState
	ColorFormat  TextureFormat
	SampleCount  uint8 // 0 means 1
	// Lighting selects the built-in lighting variant for the frame.
	// The renderer sets 0 for standard lighting, 1 for extra features
	// such as light channels, tube lights, light images and a second
	// directional light, or 2 for dry surfaces.
	Lighting uint8
	// ShadingRate is [PipelineDesc].ShadingRate. The renderer sets it.
	ShadingRate bool
}

// PipelineStats are the pipeline cache's counters.
type PipelineStats struct {
	Pipelines  int    // built and cached
	Hits       uint64 // Get or Lookup found the pipeline
	Misses     uint64 // Get or Lookup did not
	Prewarmed  uint64 // built by Prewarm, outside a frame
	Background uint64 // built by Request on the background builder
	// InFrame counts pipelines compiled inside a frame. A frame that
	// compiles a pipeline can hitch (about 50 ms on Metal), so this should
	// stay 0 once a scene is loaded.
	InFrame uint64
	Failed  uint64
	Pending int // requested and not yet built
}

// PipelineCache builds pipelines ahead of the frame and caches them.
type PipelineCache interface {
	// Prewarm builds every key now, on the caller's goroutine. Call it at
	// load time, outside a frame.
	Prewarm(keys ...PipelineKey) error
	// Request queues keys to be built on a background goroutine. Lookup
	// finds them once built.
	Request(keys ...PipelineKey)
	// Lookup returns a built pipeline without building one.
	Lookup(key PipelineKey) (PipelineID, bool)
	// Get returns the pipeline for key, building it if needed. A build
	// inside a frame is counted in PipelineStats.InFrame and logged.
	Get(key PipelineKey) (PipelineID, error)
	// Settled reports whether no requested build is pending.
	Settled() bool
	Stats() PipelineStats
}

// LightStats count the lights of the last frame's views (§15.12).
type LightStats struct {
	Lights   int // lights shaded, summed over views
	Overflow int // lights left out because a view had more than 256
	// Shadowed counts point and spot lights drawn with shadow maps;
	// ShadowOverflow those that asked for them past a view's 12 slots (a
	// spot takes one, a wide spot five, a point light six).
	Shadowed       int
	ShadowOverflow int
	// ClusterOverflow counts light-cluster entries left out because a
	// view's clusters held more than 65536 (the dimmest lights go first).
	ClusterOverflow int
}

// ShaderStats count shader reloads and what happened to bad shaders.
type ShaderStats struct {
	Reloads        uint64 // reloads that replaced a shader
	ReloadFailures uint64 // reloads that kept the last good one
	// BackgroundReloads counts the Reloads built on the background
	// builder (BackgroundShaderReloader) rather than by ReloadShader.
	BackgroundReloads uint64
	// ErrorDraws counts draws made with the error material because their
	// shader never compiled (§3 error policy, §15.12).
	ErrorDraws uint64
}

// RenderStats are the renderer's counters.
type RenderStats struct {
	SceneSamples uint32 // colour and depth samples per pixel in the latest view
	Preset       string // selected by the client, empty for packet-controlled rendering
	// Last encoded view, excluding unused allocation bucket borders.
	InternalWidth, InternalHeight uint32
	OutputWidth, OutputHeight     uint32
	PoseSamples                   int    // visible character palettes in the latest frame packet
	JointOverflows                uint64 // excess palettes omitted across all frames
	Frames                        uint64
	Draws                         uint64 // draw commands recorded, all frames
	Instances                     uint64 // instances drawn, all frames
	// SurfaceFrames counts surface views drawn into a window's swapchain
	// image; SkippedViews counts views skipped: surface views because the
	// window had no image (minimized, or the surface lost), offscreen
	// views because their width or height was zero.
	SurfaceFrames uint64
	SkippedViews  uint64
	Passes        int // registered passes
	// FramesInFlight is how many submitted frames the GPU may still be
	// working on before the renderer waits.
	FramesInFlight  int
	DeferredPending int    // objects waiting for the GPU before being freed
	DeferredFreed   uint64 // objects freed by deferred deletion
	// DeferredBytes is the memory the objects waiting in deferred
	// deletion hold; DeferredWaits counts the waits for the GPU made to
	// keep it under the renderer's bound (a resize storm).
	DeferredBytes uint64
	DeferredWaits uint64
	Pipelines     PipelineStats
	Device        DeviceStats
	// Memory is VRAM by asset type against the budget (§6).
	Memory  MemoryStats
	Lights  LightStats
	Decals  DecalStats
	Morphs  MorphStats
	Shaders ShaderStats
	// ProbeCaptures counts room probes and environments captured.
	ProbeCaptures uint64
	// MeshBVHs counts the ray-tracing BVHs of meshes built, off the frame;
	// PendingBVHs is how many are queued or building.
	MeshBVHs    uint64
	PendingBVHs int
	// SkippedDraws counts draws left out because their pipeline was still
	// being built in the background; such a frame is not settled.
	SkippedDraws uint64
	// CulledCasters counts instances left out of a shadow map because
	// their bounds are outside its view, all frames and maps.
	CulledCasters uint64
	Capsules      CapsuleStats
	Portals       PortalStats
	FogVolumes    weather.FogVolumeStats
	// Displacement counts the surfaces moved by a height map.
	Displacement DisplacementStats
	Volumes      VolumeStats
	Liquids      LiquidStats
}

// DisplacementStats describes the latest frame's displaced instances
// ([SurfaceGraph.Displacement]).
type DisplacementStats struct {
	RayRefits     int    // changed poses that reused ray topology
	RayBuilds     int    // cuts copied to the CPU to build ray topology
	RayReadbackNS int64  // nanoseconds spent reading cut vertices and indices
	Instances     int    // drawn with displaced geometry
	Waiting       int    // drawn flat until their mesh is prepared
	Flat          int    // drawn flat because the relief is under half a pixel or not supported
	Triangles     uint64 // of all displaced instances
	Updates       int    // instances whose geometry was made again in this frame
}

// Settle says whether the renderer has finished everything a revision of
// the world needs (§6 render.settled): a frame of that revision or later
// was drawn with nothing missing, no pipeline build or probe capture is
// pending, and the GPU has finished that frame. Captures and golden images
// wait for it.
type Settle struct {
	Settled bool
	// Revision is the newest packet revision drawn.
	Revision uint64
	// Incomplete is set when the last frame left something out (a draw
	// waiting for its pipeline, a probe not yet captured).
	Incomplete       bool
	PendingPipelines int
	PendingProbes    int
	// GPUBusy is set while the GPU has not finished the last frame.
	GPUBusy bool
}

// ShaderError is a shader error at one line of a program's source (§6:
// on a validation failure, log the line). File is the program's own name
// for a line of the WGSL it was registered or reloaded with, and the
// include's name for a line of an #include; Line is 1-based in File.
type ShaderError struct {
	File string
	Line int
	Err  error
}

func (e *ShaderError) Error() string { return fmt.Sprintf("%v (at %s:%d)", e.Err, e.File, e.Line) }

func (e *ShaderError) Unwrap() error { return e.Err }

// BackgroundShaderReloader is a [Renderer] that can hot-reload a shader
// off the frame (§6 shader hot reload, §15.18): the program's variants and
// pipelines in use are compiled on the renderer's background builder and
// replace the old ones at a safe point, the start of the next frame drawn
// after they are built. Until then, and for good if the new source fails,
// the last good ones draw.
type BackgroundShaderReloader interface {
	// RequestShaderReload queues a reload of program name with wgsl. A
	// request for a program that has one queued and not yet started
	// replaces it. It fails at once for an unknown program.
	RequestShaderReload(name, wgsl string) error
	// ShaderReload reports the reloads requested for name.
	ShaderReload(name string) ShaderReload
}

// ShaderReload is the state of a program's background reloads. Requests
// are numbered from 1; Done < Requested while one is queued, building or
// waiting for the safe point.
type ShaderReload struct {
	// Requested is the number of the latest request.
	Requested uint64
	// Done is the number of the latest request that finished: applied,
	// or failed with Err. A request replaced before it started is never
	// done by itself; the one that replaced it is.
	Done uint64
	// Err is why request Done failed (a [*ShaderError] inside names the
	// line), or nil if it was applied.
	Err error
}

// Renderer is the engine renderer (plugins/render): an ordered pass list,
// a pipeline cache, deferred deletion and offscreen views. Its methods are
// called from the goroutine that renders, except Pipelines().Request,
// which is safe from any goroutine.
type Renderer interface {
	Caps() Caps
	Device() Device
	// FrameLayout is the layout of bind group 0 (frame data).
	FrameLayout() BindGroupLayoutID

	// RegisterPass adds a pass at order.
	RegisterPass(order PassOrder, p Pass) error
	// RegisterShader makes a program available to the pipeline cache.
	RegisterShader(p *ShaderProgram) error
	Pipelines() PipelineCache

	// CreateMesh uploads a mesh.
	CreateMesh(m *MeshData) (MeshID, error)
	// DestroyMesh frees a mesh once the GPU no longer uses it.
	DestroyMesh(id MeshID) error

	// UploadTexture uploads a material texture, accounting it as
	// MemTexture. Over the VRAM budget, top mip levels are dropped.
	UploadTexture(t *TextureData) (TextureID, error)
	// DestroyTexture frees an uploaded texture once the GPU no longer
	// uses it.
	DestroyTexture(t TextureID) error
	// CreateMaterial makes a material and queues its pipelines to be built
	// in the background. A material whose shader does not compile draws
	// with the error material.
	CreateMaterial(m *MaterialDesc) (MaterialID, error)
	// DestroyMaterial frees a material once the GPU no longer uses it.
	DestroyMaterial(id MaterialID) error
	// ReloadShader replaces a registered program's WGSL (shader
	// hot-reload): every variant in use is compiled again. On any failure
	// the last good shader and pipelines stay in use and the error, with
	// the line, is returned and logged (§6).
	ReloadShader(name, wgsl string) error

	// CreateProbe makes a room probe. It is captured at the next frame
	// whose packet places it, with that packet's scene, and again after
	// each CaptureProbe.
	CreateProbe(label string) (ProbeID, error)
	// CaptureProbe asks for the probe to be captured again.
	CaptureProbe(id ProbeID) error
	// DestroyProbe frees a probe.
	DestroyProbe(id ProbeID) error

	// Settled reports whether the renderer has settled for revision (§6).
	Settled(revision uint64) Settle
	// Defer frees r once every frame submitted so far has finished on the
	// GPU.
	Defer(r Resource)

	// Render draws one frame from p and submits it. It waits first if
	// FramesInFlight frames are still on the GPU.
	Render(p *FramePacket) error
	// ReadView copies view i of the last rendered frame into dst as
	// tightly packed RGBA8 (Width*Height*4 bytes), top row first, through
	// [ReadPixels]. It waits for the GPU.
	ReadView(i int, dst []byte) error

	Stats() RenderStats
	// Close waits for the GPU and frees everything the renderer created.
	// It does not close the device.
	Close() error
}

// ViewCapturer is the optional picture taking of a [Renderer], found by type
// assertion. Package graphics/render/media/photo uses it for screenshots.
type ViewCapturer interface {
	// KeepViews makes views of the window readable: while it is on,
	// [Renderer.ReadView] returns their last picture too. Each costs a
	// texture and a copy, so turn it on only for the frame to read.
	KeepViews(on bool)
	// ViewSize is the size in pixels of view i as last drawn, which for the
	// window is not in the packet.
	ViewSize(i int) (w, h uint32)
	// HideUI leaves out every pass from [PassUI] on and the HUD.
	HideUI(on bool)
}
