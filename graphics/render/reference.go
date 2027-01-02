package render

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/internal/sobol"
)

// ReferenceStrips persists complete readbacks for a single camera sample.
// The owner isolates the scene, camera and render settings. A successful
// restore fills all of dst. Neither method may retain the byte slice.
type ReferenceStrips interface {
	RestoreStrip(pass, first, rows int, seed uint32, dst []byte) (bool, error)
	SaveStrip(pass, first, rows int, seed uint32, src []byte) error
}

// ReferenceSettings configures a bounded offline capture. Previous is
// optional. Match parts by MotionID, never by transient draw order. With
// pose playback, its Tick and Alpha say which pose it had. Skinned parts
// get no motion if the tracks have changed since a frame drawn after it.
type ReferenceSettings struct {
	Sources ReferenceSources
	// VisibleLights intersects analytic area lamps along camera,
	// glass and glossy paths, without a separate emissive mesh.
	VisibleLights bool
	// Bidirectional connects diffuse camera vertices to the first hit
	// from a shadowed point, spot, rectangular, disc or tube light.
	Bidirectional bool
	// RandomWalk scatters light inside closed subsurface geometry in
	// radiometric surface captures.
	RandomWalk bool
	// SamplePupil importance samples the visible aperture per sensor region.
	SamplePupil bool
	// Diffraction integrates the Fraunhofer pattern of the iris.
	Diffraction bool
	// Diaphragm moves the stop into an air gap at this distance in mm
	// from the rear reference plane. Zero keeps the stop on that plane.
	Diaphragm float32
	// Ghosts adds selected paths with two internal reflections. GhostOnly
	// isolates their radiance for inspection and compositing.
	Ghosts    []LensGhost
	GhostOnly bool
	// Lens replaces the pinhole with a physical prescription.
	Lens           []LensSurface
	LightGroups    []ReferenceLightGroup
	DeepSamples    int  // maximum deep records per pixel per pass, zero disables
	SeparatePasses bool // capture the source contributions in ReferenceFrame.Passes
	Mattes         bool // retain per-path primary coverage for object and material masks
	// FirstRow and RowCount select a horizontal band in full-frame
	// coordinates. Both zero selects the entire frame.
	FirstRow, RowCount int
	// StripRows caps the work between checkpoints. Zero uses device limits.
	StripRows    int
	Strips       ReferenceStrips
	ResetHistory bool
	// DenoisePasses traces 1–64 passes of Samples paths at one shutter
	// time. One measures noise within a pass (at least two RGB paths or
	// two full spectra). Zero traces one pass without filtering.
	DenoisePasses   int
	DenoiseDirect   bool // filter the sampled soft-shadow component independently
	DenoiseSpectral bool // suppress mixing across coherent spectral bands
	Confidence      bool // estimate raw variance and effective independent path count
	ApertureGuides  bool // compare depth distributions over the lens when denoising
	// Adaptive is the target relative RMS error of the linear beauty
	// estimate. Zero uses Samples everywhere, otherwise Samples is a cap.
	Adaptive float32
	// PathBudget caps the sum of camera paths across all denoise passes
	// including independent pilot samples. Samples remains a per-pass ceiling.
	PathBudget uint64
	// Sobol uses scrambled low-discrepancy samples for the camera,
	// source selection and surface paths.
	Sobol bool
	// VolumePaths samples free flights and scattering directions in
	// participating media. Each scattering event consumes one bounce.
	VolumePaths bool
	// Caustics traces focused light into a world-space photon map.
	Caustics ReferenceCaustics
	// Spectral samples 16 visible bands. Use complete multiples of 16 paths per pixel.
	Spectral bool
	// Signed keeps the negative parts that noise and colours outside the
	// gamut leave in spectral light. Set it to average several captures,
	// then call ReferenceFrame.Clip on the mean. Clamped captures would
	// average to too much light.
	Signed bool
	// AdaptiveWavelengths distributes each 16-path batch using the
	// scene's authored spectra and compensates for the density.
	AdaptiveWavelengths bool
	// Polarized carries Stokes weights through dielectric interfaces.
	// Polarizer also inserts a linear analyzer. Its angle is in radians
	// from camera right toward camera up. Nil leaves the analyzer out.
	Polarized bool
	Polarizer *float32
	// Panorama traces a 2:1 equirectangular image. The centre looks
	// forward, the seam is behind the camera and depth is radial.
	Panorama bool
	// ThinLens samples the view aperture in world space for the beauty passes.
	ThinLens bool
	// Scene gives light the raster passes' units and materials their GGX
	// highlights, so that Beauty is what the real-time picture converges
	// to. Otherwise lamps shine as radiometric sources (a factor of 1/pi)
	// on matte surfaces, and only metal reflects.
	Scene bool
	// Centred sends every ray through its pixel's centre, as a raster pass
	// without anti-aliasing does, instead of spreading them over the pixel.
	// The jitter of temporal anti-aliasing never moves rays or guides.
	Centred          bool
	Samples, Bounces int
	Seed             uint32
	Previous         *gfx.FramePacket
	Raster           bool // add the linear real-time HDR image at native scene size
}
type ReferencePixel struct {
	// PreviousDepth is the predicted view depth of the reprojected
	// surface in metres. Zero indicates no matching previous pose.
	PreviousDepth                                                            float32
	Raster, Direct, Indirect, Emission, Normal, Albedo, Position, Irradiance mgl32.Vec3
	Motion                                                                   mgl32.Vec2
	Depth, Roughness, Sun                                                    float32
	Object, LightMask, Layers, Reflection                                    uint32
}

func (p ReferencePixel) Beauty() mgl32.Vec3 { return p.Direct.Add(p.Indirect).Add(p.Emission) }

// ReferenceGlass describes the nearest glass that a pixel's centre ray
// meets in front of the opaque surface of its ReferencePixel. Object is
// the packet index plus one, and zero without glass.
type ReferenceGlass struct {
	Object uint32
	Depth  float32
	Normal mgl32.Vec3 // faces the camera
	Motion mgl32.Vec2
}

// Clip removes the negative light of a spectral capture. TraceReference
// ends with it unless ReferenceSettings.Signed is set.
func (f *ReferenceFrame) Clip() {
	clip := func(c *mgl32.Vec3) {
		for k := range c {
			c[k] = max(0, c[k])
		}
	}
	for i := range f.Pixels {
		p := &f.Pixels[i]
		clip(&p.Direct)
		clip(&p.Indirect)
		clip(&p.Emission)
	}
	for i := range f.Denoised {
		clip(&f.Denoised[i])
	}
}

type ReferenceFrame struct {
	Panorama    bool
	LightLayers []ReferenceLightLayer
	Passes      []ReferencePasses
	Deep        [][]DeepSample
	Confidence  []ReferenceConfidence
	Coverage    [][]ReferenceCoverage
	Glass       []ReferenceGlass // nil in a scene without glass
	// LightSlots maps the bits of ReferencePixel.LightMask to packet indices.
	LightSlots    []int
	MeshBytes     []uint64
	ProbeUV       []mgl32.Vec2
	Width, Height int
	Pixels        []ReferencePixel
	// Denoised is optional scene-linear RGB. Pixels retain the raw means.
	Denoised []mgl32.Vec3
	// DirectCorrection is the optional soft-shadow adjustment already in Denoised.
	DirectCorrection []mgl32.Vec3
	// SampleCounts reports paths traced per pixel across all passes
	// when Adaptive or PathBudget is enabled. Includes budget probes.
	SampleCounts []uint32
	Instances    []gfx.Instance
	Materials    map[gfx.MaterialID]ReferenceMaterial // populated for mattes with authored IDs
	LOD          []uint8
}

// ReferenceMaterial keeps a stable matte key separate from its display label.
type ReferenceMaterial struct {
	AssetID uuid.UUID
	Label   string
}

func (r *Renderer) referencePipeline(native, connect, skin bool) (gfx.PipelineID, error) {
	idx := 0
	if native {
		idx = 1
	}
	if connect {
		idx += 2
	} else if skin {
		idx += 4
	}
	if id := r.reference[idx]; id != 0 {
		return id, nil
	}
	const name = "reference.wgsl"
	text, _ := builtinFile(name)
	src, err := expand(name, text, nil)
	if err != nil {
		return 0, err
	}
	code, err := preprocess(src.text, func(s string) bool {
		return native && s == "NATIVE_RAYS" || s == lightSwitch || connect && s == "REFERENCE_CONNECT" || skin && s == "REFERENCE_SKIN"
	})
	if err != nil {
		return 0, err
	}
	layouts := []gfx.BindGroupLayoutID{r.lay.frame, r.lay.rtCompute}
	if native {
		layouts = append(layouts, r.rt.native.layout)
		code = "enable wgpu_ray_query;\n@group(2) @binding(0) var ray_scene: acceleration_structure;\n" + code
	}
	sh, err := r.dev.CreateShader(&gfx.ShaderDesc{Label: "reference", WGSL: code})
	if err != nil {
		return 0, src.locate(err)
	}
	defer r.Defer(sh.Resource())
	id, err := r.dev.CreateComputePipeline(&gfx.ComputePipelineDesc{Label: "reference", Entry: "cs_reference", Shader: sh, BindGroupLayouts: layouts})
	if err == nil {
		r.reference[idx] = id
	}
	return id, err
}

const (
	referenceHeader = 20 * 4
	glassWords      = 10
)

func (c ReferenceSettings) referenceStride(hasMap, glass bool) int {
	// Single-pass denoising adds path variance. A live map also
	// returns two 11-word photon estimates and receiver guides.
	words := 31
	if c.DenoisePasses == 1 {
		words = 32
		if hasMap {
			words = 54
		}
	}
	if c.Adaptive > 0 || c.PathBudget != 0 {
		words++
	}
	if c.Mattes {
		words += c.Samples
		if c.weightedMattes() {
			words += c.Samples
		}
	}
	if c.DenoiseSpectral && c.DenoisePasses == 1 {
		words += 6
	}
	if glass {
		words += glassWords
	}
	if c.Confidence {
		words += 3
	}
	if c.DenoiseDirect {
		words += 4
	}
	if c.ApertureGuides {
		words += 3
	}
	if c.DeepSamples > 0 {
		words += 1 + 6*c.DeepSamples
	}
	if c.SeparatePasses {
		words += 15
	}
	return (words + 3*len(c.LightGroups)) * 4
}

// TraceReference submits an offscreen scene, waits for uploaded geometry,
// then path traces in horizontal strips. It leaves the input packet intact.
func (r *Renderer) TraceReference(ctx context.Context, p *gfx.FramePacket, c ReferenceSettings) (*ReferenceFrame, error) {
	if err := r.optionAllowed("reference capture"); err != nil {
		return nil, err
	}
	reader, ok := r.dev.(gfx.BufferReader)
	if !ok || !r.dev.Caps().Backend.DesktopCompute() || r.cfg.DisableRayTracing ||
		r.limits.MaxStorageBuffersPerShaderStage < 8 {
		return nil, gfx.ErrUnsupported
	}
	if p != nil && len(p.GPUEmitters) > 0 {
		expanded, err := r.SnapshotMeshEmitters(p)
		if err != nil {
			return nil, err
		}
		p = expanded
	}
	if p == nil || len(p.Views) != 1 || p.Views[0].Target != gfx.TargetOffscreen || len(p.Instances) == 0 || c.Samples < 1 || c.Samples > 1024 || c.Bounces < 1 || c.Bounces > 12 {
		return nil, fmt.Errorf("render: reference needs a populated offscreen view, 1–1024 samples and 1–12 bounces")
	}
	if p.Views[0].Proj[15] != 0 && (c.Panorama || c.ThinLens || len(c.Lens) > 0) {
		return nil, fmt.Errorf("render: a panorama or simulated lens needs a perspective projection")
	}
	if c.DenoiseSpectral && (!c.Spectral || c.DenoisePasses == 0) {
		return nil, fmt.Errorf("render: spectral filtering requires spectral denoise passes")
	}
	if c.Confidence && (c.DenoisePasses < 2 || c.Adaptive != 0) {
		return nil, fmt.Errorf("render: confidence requires at least two independent passes without adaptive stopping")
	}
	if c.DenoiseDirect && c.DenoisePasses == 0 {
		return nil, fmt.Errorf("render: direct light filtering requires denoise passes")
	}
	if c.ApertureGuides && (c.DenoisePasses == 0 || !c.ThinLens && len(c.Lens) == 0) {
		return nil, fmt.Errorf("render: aperture guides require denoising and a thin or physical lens")
	}
	if c.DeepSamples != 0 {
		if c.DeepSamples < c.Samples || c.DeepSamples > 65535 {
			return nil, fmt.Errorf("render: deep record capacity must be between Samples and 65535")
		}
		if c.Adaptive != 0 || c.Spectral || c.Panorama || c.VolumePaths || len(p.Portals) > 0 || len(c.Lens) > 0 || c.VisibleLights {
			return nil, fmt.Errorf("render: deep capture needs fixed RGB paths, planar pinhole or thin lens, deterministic media and no portals or visible analytic lamps")
		}
	}
	if c.Scene && (c.Sources.Emissive || c.Sources.Sky || c.Bidirectional) {
		return nil, fmt.Errorf("render: importance sampling requires the radiometric reference")
	}
	if c.RandomWalk && (c.Scene || c.Bidirectional || c.VolumePaths) {
		return nil, fmt.Errorf("render: skin random walks require a radiometric surface capture without bidirectional sampling")
	}
	tags, err := c.lightTags(p)
	if err != nil {
		return nil, err
	}
	if c.StripRows < 0 {
		return nil, fmt.Errorf("render: negative strip size")
	}
	if c.DenoisePasses < 0 || c.DenoisePasses > 64 {
		return nil, fmt.Errorf("render: denoising needs 1–64 passes")
	}
	if !(c.Adaptive >= 0 && c.Adaptive <= 1) {
		return nil, fmt.Errorf("render: adaptive error target must be in [0,1]")
	}
	if c.DenoisePasses == 1 && (c.Samples < 2 || c.Spectral && c.Samples < 32) {
		return nil, fmt.Errorf("render: single-pass denoising needs at least 2 RGB or 32 spectral samples")
	}
	if err := c.Caustics.validate(); err != nil {
		return nil, err
	}
	if c.Polarizer != nil && !finite(*c.Polarizer) {
		return nil, fmt.Errorf("render: invalid camera polarizer angle")
	}
	if c.AdaptiveWavelengths && !c.Spectral {
		return nil, fmt.Errorf("render: wavelength sampling needs spectral mode")
	}
	if c.Spectral {
		if err := checkLightSpectra(p); err != nil {
			return nil, err
		}
	}
	if c.Spectral && c.Samples%16 != 0 {
		return nil, fmt.Errorf("render: spectral capture needs a multiple of 16 samples")
	}
	v := p.Views[0]
	lens, err := c.lensTable(v)
	if err != nil {
		return nil, err
	}
	if v.Width == 0 || v.Height == 0 || uint64(v.Width)*uint64(v.Height) > 1<<26 {
		return nil, fmt.Errorf("render: invalid reference dimensions")
	}
	if err := r.checkWorkgroup("reference", 8, 8); err != nil {
		return nil, err
	}
	width, height := int(v.Width), int(v.Height)
	if c.Panorama && (width != 2*height || c.ThinLens || len(c.Lens) > 0 || c.Raster || c.FirstRow != 0 || c.RowCount != 0 && c.RowCount != height) {
		return nil, fmt.Errorf("render: panorama requires a complete 2:1 view without planar lenses or raster comparison")
	}
	if c.FirstRow != 0 || c.RowCount != 0 {
		if c.FirstRow < 0 || c.RowCount <= 0 || c.FirstRow > height-c.RowCount {
			return nil, fmt.Errorf("render: invalid reference row range")
		}
		height = c.RowCount
	}
	if err := c.checkBudget(width * height); err != nil {
		return nil, err
	}
	groups := r.limits.MaxComputeWorkgroupsPerDimension
	rowBytes := uint64(width) * uint64(c.referenceStride(false, false))
	if (uint64(v.Width)+7)/8 > groups || r.cullLimit() < referenceHeader+rowBytes {
		return nil, gfx.ErrUnsupported
	}
	packet := *p
	if c.ResetHistory {
		packet.Views = []gfx.View{v}
		packet.Views[0].Lens.Cut = true
	}
	packet.Environment.RayTracing = true
	r.rt.honest = c.Scene || c.Caustics.Photons > 0
	defer func() { r.rt.honest = false }()
	// An incomplete scene must not resubmit forever in a headless batch.
	warmup := ctx
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		warmup, cancel = context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
	}
	for {
		if err := warmup.Err(); err != nil {
			return nil, fmt.Errorf("render: preparing reference geometry: %w", err)
		}
		// Hits are places in this tree. Build it from the pose alone: saved
		// strips are read by a process that drew other frames before.
		r.rt.tlas.nodes = r.rt.tlas.nodes[:0]
		if err := r.PrewarmFrame(&packet); err != nil {
			return nil, err
		}
		if r.Stats().PendingBVHs == 0 && !r.lastIncomp {
			break
		}
		time.Sleep(time.Millisecond)
	}
	t := &r.views[0]
	s := &r.rt
	if !t.rtOn || len(s.tlas.order) == 0 {
		return nil, fmt.Errorf("render: scene has no active ray geometry: %w", gfx.ErrUnsupported)
	}
	probes, err := r.giBuffer()
	if err != nil {
		return nil, err
	}
	b := rtComputeBindings{RtNeural: pick(r.neural.atlas, r.shared.whiteLinear), RtVelocity: r.shared.whiteLinear, CloudShadeMap: r.cloudShade(), RtPreviousHdr: t.hdr, RtPreviousDepth: r.shared.whiteLinear, RtPreviousRefl: t.rtRefl, RtLights: t.lb.lights, GiProbes: probes, RtCoverage: s.coverage.buffer, RtDepth: t.depth, BlasNodes: s.blasNodes, BlasTris: s.blasTris, TlasNodes: s.tlasNodes, RtInstances: s.instances, RtIrradiance: r.shared.envIrr, RtSampler: r.shared.clampSampler}
	if prev := t.taa.frames[1-t.taa.write].color; prev != 0 {
		b.RtPreviousDepth = prev
	}
	if c.Scene {
		// The real-time paths' own light records know the sources' sizes.
		list := p.Lights
		if projected := r.shared.images.meanLights(list); projected != nil {
			list = projected
		}
		lights, err := r.sceneLights(list)
		if err != nil {
			return nil, err
		}
		defer r.Defer(lights.Resource())
		b.RtLights, b.RtIrradiance = lights, r.shared.envSpec
	}
	result := &ReferenceFrame{Width: width, Height: height, Pixels: make([]ReferencePixel, width*height), Instances: append([]gfx.Instance(nil), p.Instances...), LOD: append([]uint8(nil), r.instLOD...)}
	result.Panorama = c.Panorama
	if c.DeepSamples > 0 {
		result.Deep = make([][]DeepSample, len(result.Pixels))
	}
	if c.SeparatePasses {
		result.Passes = make([]ReferencePasses, len(result.Pixels))
	}
	for _, g := range c.LightGroups {
		result.LightLayers = append(result.LightLayers, ReferenceLightLayer{Name: g.Name, Pixels: make([]mgl32.Vec3, len(result.Pixels))})
	}
	if c.Mattes {
		result.Coverage = make([][]ReferenceCoverage, len(result.Pixels))
		result.Materials = make(map[gfx.MaterialID]ReferenceMaterial)
		for _, in := range result.Instances {
			if m, ok := r.material(in.Material); ok && m.identity.AssetID != (uuid.UUID{}) {
				result.Materials[in.Material] = m.identity
			}
		}
	}
	lightTags := r.referenceTags(c, tags)
	if p.Environment.IBL != nil {
		b.RtIrradiance = r.shared.envSpec
	}
	sources := r.sourceTable(p, c.Sources)
	spectra := r.lightSpectra(p, c)
	if c.Scene {
		for k := range min(32, len(p.Lights), pathMaxLights) {
			result.LightSlots = append(result.LightSlots, k)
		}
	} else {
		result.LightSlots = r.referenceSlots(t, 32)
	}
	if c.Adaptive > 0 || c.PathBudget != 0 {
		result.SampleCounts = make([]uint32, len(result.Pixels))
	}
	for _, in := range result.Instances {
		var amount uint64
		if m, ok := r.meshes.Get(meshHandle(in.Mesh)); ok {
			amount = r.dev.Bytes(m.vbuf.Resource()) + r.dev.Bytes(m.ibuf.Resource())
		}
		result.MeshBytes = append(result.MeshBytes, amount)
	}
	if r.frame.GiMin[3] > 0 {
		res := r.frame.GiRes
		for z := range res[2] {
			for y := range res[1] {
				for x := range res[0] {
					pos := r.frame.GiMin.Vec3()
					for axis, k := range []uint32{x, y, z} {
						if res[axis] > 1 {
							pos[axis] += (r.frame.GiMax[axis] - pos[axis]) * float32(k) / float32(res[axis]-1)
						}
					}
					if c.Panorama {
						local := v.View.Mul4x1(pos.Vec4(1)).Vec3()
						if local.LenSqr() > 0 {
							result.ProbeUV = append(result.ProbeUV, panoramaUV(local))
						}
						continue
					}
					clip := r.frame.ViewProj.Mul4x1(pos.Vec4(1))
					if clip[3] > 0 && mgl32.Abs(clip[0]) < clip[3] && mgl32.Abs(clip[1]) < clip[3] {
						result.ProbeUV = append(result.ProbeUV, mgl32.Vec2{.5 + .5*clip[0]/clip[3], .5 - .5*clip[1]/clip[3]})
					}
				}
			}
		}
	}
	// Freeze the raster, acceleration structures and history across all
	// passes. Only the paths and photon map get a new seed.
	var preview, areaPreview ReferencePreview
	var noise referenceNoise
	if c.DenoiseSpectral {
		preview.covariance = make([]colorCovariance, len(result.Pixels))
		if c.DenoisePasses == 1 {
			noise.covariance = preview.covariance
		}
	}
	if c.Confidence {
		noise.confidence = make([]confidenceMoments, len(result.Pixels))
	}
	for pass := range max(1, c.DenoisePasses) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if pass > 0 {
			// Readback completed the preceding pass. Reclaim its buffers
			// before allocating a new photon map without another Render.
			r.deletion.collect(r.dev.Completed(), r.release, r.releaseFailed)
			c.Seed += 0x9e3779b9
		}
		if err := r.traceReferencePass(ctx, reader, p, c, b, result, pass, &noise, lightTags, lens, sources, spectra); err != nil {
			return nil, err
		}
		if c.DenoisePasses > 0 {
			if c.DenoiseDirect {
				if err := areaPreview.add(result, noise.aperture, noise.area); err != nil {
					return nil, err
				}
			}
			if err := preview.add(result, noise.aperture, nil); err != nil {
				return nil, err
			}
		}
	}
	if c.Confidence {
		result.Confidence = make([]ReferenceConfidence, len(result.Pixels))
		for i, m := range noise.confidence {
			result.Confidence[i] = m.estimate(c.DenoisePasses)
		}
	}
	if c.DenoisePasses == 1 {
		result.Denoised = preview.singlePass(result, noise)
	} else if c.DenoisePasses > 1 {
		for i := range result.Pixels {
			dst, mean := &result.Pixels[i], &preview.pixels[i]
			dst.Direct, dst.Indirect, dst.Emission = mean.direct, mean.indirect, mean.emission
		}
		result.Denoised = preview.Beauty(true)
	}
	if c.DenoiseDirect {
		var filtered []mgl32.Vec3
		if c.DenoisePasses == 1 {
			filtered = areaPreview.beauty(noise.areaVariance)
		} else {
			filtered = areaPreview.Beauty(true)
		}
		// Add only the correction. Keep deterministic lamps, raw passes
		// and the independent indirect estimator intact.
		for i, v := range filtered {
			filtered[i] = v.Sub(areaPreview.pixels[i].indirect)
			result.Denoised[i] = result.Denoised[i].Add(filtered[i])
		}
		result.DirectCorrection = filtered
	}
	if c.Spectral && !c.Signed {
		result.Clip()
	}
	if c.Raster {
		if t.w != v.Width || t.h != v.Height {
			return nil, fmt.Errorf("render: raster reference requires 1:1 internal resolution")
		}
		raw := make([]byte, width*int(v.Height)*8)
		if err := r.dev.ReadTextureRegion(t.hdr, t.w, t.h, raw); err != nil {
			return nil, err
		}
		raw = raw[c.FirstRow*width*8:]
		for i := range result.Pixels {
			for j := range 3 {
				result.Pixels[i].Raster[j] = halfValue(raw[8*i+2*j:])
			}
		}
	}

	return result, nil
}

func (r *Renderer) traceReferencePass(ctx context.Context, reader gfx.BufferReader, p *gfx.FramePacket, c ReferenceSettings, b rtComputeBindings, result *ReferenceFrame, pass int, noise *referenceNoise, tags, lens, sources, spectra []byte) error {
	const header = referenceHeader
	width, height := result.Width, result.Height
	groups := r.limits.MaxComputeWorkgroupsPerDimension
	v, s := p.Views[0], &r.rt
	c.Caustics = c.Caustics.forPass(pass)
	grid, err := r.referencePhotons(ctx, reader, p, c, b, spectra)
	if err != nil {
		return err
	}
	glass := slices.ContainsFunc(s.coverage.keys, func(k coverageKey) bool { return k.glass != nil })
	stride := c.referenceStride(len(grid) > 0, glass)
	rowBytes := uint64(width) * uint64(stride)
	// Limit each strip to eight rows of 8x8 groups and the available storage.
	work := uint64(width) * uint64(c.Samples*c.Bounces)
	most := uint64(262144)
	if s.native.active {
		// Hardware rays are fast enough for strips that fill the GPU.
		most = 8 << 20
	}
	// The area light table follows the pixels of a full strip.
	table := 0
	if c.Scene {
		table = pathLTCWords * 4
	}
	var sequence []byte
	if c.Sobol {
		n := c.Samples
		if c.Spectral {
			n /= 16
		}
		sequence = sobol.Sequence(n)
	}
	tables := table + len(grid) + len(tags) + len(lens) + len(sources) + len(spectra)
	cards := s.particles.payload()
	fixed := uint64(header + tables + len(sequence) + len(cards))
	if fixed+rowBytes > r.cullLimit() {
		return fmt.Errorf("render: reference tables and one scanline exceed device limits: %w", gfx.ErrUnsupported)
	}
	rows := int(min(uint64(height), 8*min(groups, 8), (r.cullLimit()-fixed)/rowBytes, max(1, most/work)))
	if c.StripRows > 0 {
		rows = min(rows, c.StripRows)
	}
	size := header + width*rows*stride
	volumes := len(r.plumes.drawn) > 0
	if volumes && c.RandomWalk {
		return fmt.Errorf("render: skin random walks cannot use the plume volume pipeline")
	}
	var pipe gfx.PipelineID
	if volumes {
		pipe, err = r.volumePipeline(true)
	} else {
		// The light-side estimator assumes clear connections between
		// surfaces. Keep the camera estimator for participating effects.
		connect := c.Bidirectional && len(cards) == 0 && s.coverage.splats.root == 0
		pipe, err = r.referencePipeline(s.native.active, connect, c.RandomWalk)
	}
	if err != nil {
		return err
	}
	buf, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "reference", Size: uint64(size + tables + len(sequence) + len(cards)), Usage: gfx.BufferStorage | gfx.BufferCopyDst | gfx.BufferCopySrc, Tag: gfx.MemRenderTarget})
	if err != nil {
		return err
	}
	defer r.Defer(buf.Resource())
	b.RtOut = buf
	if c.Scene {
		if err := r.dev.WriteBuffer(buf, uint64(size), packedLTC()); err != nil {
			return err
		}
	}
	if len(grid) > 0 {
		if err := r.dev.WriteBuffer(buf, uint64(size+table), grid); err != nil {
			return err
		}
	}
	group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "reference", Layout: r.lay.rtCompute, Entries: b.entries()})
	if err != nil {
		return err
	}
	defer r.Defer(group.Resource())
	var motion []previousSurface
	if pass == 0 {
		motion = r.previousSurfaces(c.Previous, result.Instances, v, c.Panorama)
	}
	weight := 1 / float32(pass+1)
	raw := make([]byte, size)
	if len(cards) > 0 {
		offset := size + tables + len(sequence)
		if err := r.dev.WriteBuffer(buf, uint64(offset), cards); err != nil {
			return err
		}
		putU32(raw[76:], uint32(offset/4))
	}
	var deep deepScratch
	modes := uint32(c.DeepSamples) << 16
	if c.Panorama {
		modes |= 1
	}
	if c.VolumePaths {
		modes |= 2
	}
	if c.Caustics.Beams && volumes && len(grid) > 0 {
		modes |= 4
	}
	if c.VisibleLights {
		modes |= 8
	}
	if c.weightedMattes() {
		modes |= 16
	}
	if c.Polarized || c.Polarizer != nil {
		modes |= 32
	}
	if c.Polarizer != nil {
		modes |= 64
		putF32(raw[72:], *c.Polarizer)
	}
	if c.SeparatePasses {
		modes |= 128
	}
	if c.PathBudget != 0 {
		modes |= 256
	}
	if c.ApertureGuides {
		modes |= 1024
		if noise.aperture == nil {
			noise.aperture = make([]mgl32.Vec3, len(result.Pixels))
		}
	}
	if c.DenoiseDirect {
		modes |= 2048
		if noise.area == nil {
			noise.area = make([]mgl32.Vec3, len(result.Pixels))
			if c.DenoisePasses == 1 {
				noise.areaVariance = make([]float32, len(result.Pixels))
			}
		}
	}
	if c.Confidence {
		modes |= 4096
	}
	if noise.covariance != nil {
		modes |= 8192
	}
	if glass {
		modes |= 16384
		if pass == 0 {
			result.Glass = make([]ReferenceGlass, len(result.Pixels))
		}
	}
	putU32(raw[64:], modes)
	if len(sequence) > 0 {
		offset := size + tables
		if err := r.dev.WriteBuffer(buf, uint64(offset), sequence); err != nil {
			return err
		}
		putU32(raw[60:], uint32(offset/4))
	}
	var flags uint32
	if c.Spectral {
		flags |= 1
	}
	if c.ThinLens {
		if !(r.frame.Focus[1] > 0) {
			return fmt.Errorf("render: thin lens requires enabled depth of field, aperture and focus")
		}
		flags |= 2
	}
	if c.Centred {
		flags |= 8
	}
	if c.Scene {
		flags |= 4 | uint32(size/4)<<5
	}
	if c.DenoisePasses == 1 {
		flags |= 16
		noise.paths = make([]float32, len(result.Pixels))
		if len(grid) > 0 {
			noise.photons = make([]photonEstimate, len(result.Pixels))
			noise.secondary = make([]photonGuide, len(result.Pixels))
			noise.sparse = c.Caustics.Photons <= 8192
			noise.lowCount = c.Caustics.Photons <= 1024
			noise.worldRadius = c.Caustics.radius()
			// The camera decides how the radius shrinks with distance.
			noise.radius = c.Caustics.radius() * float32(v.Height) * mgl32.Abs(v.Proj[5]) * .5
			noise.parallel = v.Proj[15] != 0
			if c.Panorama {
				noise.radius = c.Caustics.radius() * float32(v.Height) / math.Pi
			}
		}
	}
	if len(spectra) > 0 {
		offset := size + tables - len(spectra)
		if err := r.dev.WriteBuffer(buf, uint64(offset), spectra); err != nil {
			return err
		}
		putU32(raw[68:], uint32(offset/4))
	}
	if len(sources) > 0 {
		offset := size + table + len(grid) + len(tags) + len(lens)
		if err := r.dev.WriteBuffer(buf, uint64(offset), sources); err != nil {
			return err
		}
		putU32(raw[56:], uint32(offset/4))
	}
	if len(lens) > 0 {
		offset := size + table + len(grid) + len(tags)
		if err := r.dev.WriteBuffer(buf, uint64(offset), lens); err != nil {
			return err
		}
		putU32(raw[52:], uint32(offset/4))
	}
	if len(tags) > 0 {
		offset := size + table + len(grid)
		if err := r.dev.WriteBuffer(buf, uint64(offset), tags); err != nil {
			return err
		}
		putU32(raw[40:], uint32(offset/4))
		putU32(raw[44:], uint32(len(c.LightGroups)))
	}
	if c.Mattes {
		putU32(raw[48:], uint32(c.Samples))
	}
	binary.LittleEndian.PutUint32(raw[28:], flags)
	putU32(raw[36:], math.Float32bits(c.Adaptive))
	if len(grid) > 0 {
		putU32(raw[32:], uint32((size+table)/4))
	}
	var plan []uint32
	if c.PathBudget != 0 {
		putU32(raw, uint32(v.Width))
		putU32(raw[4:], v.Height)
		putU32(raw[12:], uint32(c.Bounces))
		plan, err = r.probeBudget(ctx, reader, c, pass, width, height, rows, stride, raw, buf, pipe, group, volumes)
		if err != nil {
			return err
		}
	}
	for y := 0; y < height; y += rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(height-y, rows)
		for j, x := range []uint32{v.Width, v.Height, uint32(c.Samples), uint32(c.Bounces), uint32(c.FirstRow + y), uint32(n), c.Seed} {
			binary.LittleEndian.PutUint32(raw[j*4:], x)
		}
		data := raw[header : header+width*n*stride]
		// Replay the same reduction order for noise, light groups, depth,
		// path counts and matte ranks, even for a partially saved pass.
		restored := false
		if c.Strips != nil {
			restored, err = c.Strips.RestoreStrip(pass, c.FirstRow+y, n, c.Seed, data)
			if err != nil {
				return err
			}
		}
		if !restored {
			upload := raw[:header]
			if plan != nil {
				for j, count := range plan[y*width : (y+n)*width] {
					putU32(data[j*stride:], count)
				}
				upload = raw[:header+len(data)]
			}
			if err = r.dev.WriteBuffer(buf, 0, upload); err != nil {
				return err
			}
			if err := r.dispatchReference(pipe, group, (v.Width+7)/8, (uint32(n)+7)/8, volumes); err != nil {
				return err
			}
			if err = reader.ReadBuffer(buf, header, data); err != nil {
				return err
			}
			if c.Strips != nil {
				if err = c.Strips.SaveStrip(pass, c.FirstRow+y, n, c.Seed, data); err != nil {
					return err
				}
			}
		}
		for i := range n * width {
			word := func(j int) uint32 { return binary.LittleEndian.Uint32(data[i*stride+j*4:]) }
			scalar := func(j int) float32 { return math.Float32frombits(word(j)) }
			triple := func(j int) mgl32.Vec3 { return mgl32.Vec3{scalar(j), scalar(j + 1), scalar(j + 2)} }
			dst := &result.Pixels[y*width+i]
			pixel := y*width + i
			end := stride / 4
			paths := c.Samples
			if result.SampleCounts != nil {
				end--
				n := word(end)
				paths = int(n)
				if n == 0 || n > uint32(c.Samples) || c.Spectral && n%16 != 0 {
					return fmt.Errorf("render: invalid adaptive sample count %d", n)
				}
				if plan != nil {
					if plan[pixel] != n {
						return fmt.Errorf("render: path allocation mismatch at pixel %d", pixel)
					}
					n += uint32(budgetProbe * c.cyclePaths())
				}
				result.SampleCounts[pixel] += n
			}
			if c.Mattes {
				end -= c.Samples
				if c.weightedMattes() {
					end -= c.Samples
				}
				result.Coverage[pixel], err = r.referenceCoverage(c, result.Coverage[pixel], paths, word, end)
				if err != nil {
					return err
				}
			}
			end -= 3 * len(c.LightGroups)
			if c.SeparatePasses {
				result.Passes[pixel].Blend(ReferencePasses{
					PrimaryMesh: triple(end - 15), SecondaryMesh: triple(end - 12),
					Environment: triple(end - 9), Scattering: triple(end - 6), PhotonGather: triple(end - 3),
				}, weight)
			}
			for g, layer := range result.LightLayers {
				a := layer.Pixels[pixel]
				layer.Pixels[pixel] = a.Add(triple(end + 3*g).Sub(a).Mul(weight))
			}
			if c.DeepSamples > 0 {
				if c.SeparatePasses {
					end -= 15
				}
				stack, err := deep.read(c, pixel, end-1-6*c.DeepSamples, word, scalar, triple)
				if err != nil {
					return err
				}
				if pass > 0 {
					stack = BlendDeep(result.Deep[pixel], stack, weight)
				}
				result.Deep[pixel] = stack
			}
			if glass || c.DenoiseDirect || c.ApertureGuides || c.Confidence || noise.covariance != nil {
				start := 31
				if c.DenoisePasses == 1 {
					start = 32
					if len(grid) > 0 {
						start = 54
					}
				}
				if c.ApertureGuides {
					noise.aperture[pixel] = triple(start)
					start += 3
				}
				if c.DenoiseDirect {
					noise.area[pixel] = triple(start)
					if c.DenoisePasses == 1 {
						noise.areaVariance[pixel] = scalar(start + 3)
					}
					start += 4
				}
				if c.Confidence {
					value := triple(0).Add(triple(3)).Add(triple(6))
					noise.confidence[pixel].add(value, triple(start), paths/c.cyclePaths(), pass+1)
					start += 3
				}
				if noise.covariance != nil {
					noise.covariance[pixel] = colorCovariance{triple(start), triple(start + 3)}
					start += 6
				}
				var k uint32
				if glass && pass == 0 {
					k = word(start)
				}
				if k > 0 {
					if int(k) > len(s.tlas.order) {
						return fmt.Errorf("render: invalid glass hit %d", k)
					}
					pos := triple(start + 1)
					local := v.View.Mul4x1(pos.Vec4(1)).Vec3()
					front := ReferenceGlass{Object: uint32(s.instOrder[s.tlas.order[k-1]]) + 1, Depth: -local[2], Normal: triple(start + 4)}
					if c.Panorama {
						front.Depth = local.Len()
					}
					if motion != nil {
						front.Motion, _ = motion[front.Object-1].vector(pos, word(start+7), scalar(start+8), scalar(start+9), width, int(v.Height), (c.FirstRow+y)*width+i, c.Panorama)
					}
					result.Glass[pixel] = front
				}
			}
			if noise.paths != nil {
				noise.paths[y*width+i] = scalar(31)
				if noise.photons != nil {
					for _, base := range [...]int{32, 43} {
						id := word(base + 4)
						if id == 0 {
							break
						}
						q := photonEstimate{flux: triple(base + 1), variance: scalar(base)}
						guide := photonGuide{receiver: id, depth: scalar(base + 5), position: triple(base + 6), normal: photonRGB(word(base + 9)).Mul(2).Sub(mgl32.Vec3{1, 1, 1}), albedo: photonRGB(word(base + 10))}
						noise.record(pixel, q, guide, base == 43)
					}
				}
			}
			if pass > 0 {
				// The preview accumulates RGB. Average the remaining
				// lighting here and keep the first centre ray's guides.
				dst.Direct, dst.Indirect, dst.Emission = triple(0), triple(3), triple(6)
				dst.Sun += (scalar(21) - dst.Sun) * weight
				dst.Irradiance = dst.Irradiance.Add(triple(24).Sub(dst.Irradiance).Mul(weight))
				continue
			}
			*dst = ReferencePixel{Direct: triple(0), Indirect: triple(3), Emission: triple(6), Normal: triple(9), Albedo: triple(12), Position: triple(15), Depth: scalar(18), Roughness: scalar(20), Sun: scalar(21), LightMask: word(22), Layers: word(23), Irradiance: triple(24), Reflection: word(27)}
			if k := word(19); k > 0 {
				if int(k) > len(s.tlas.order) {
					return fmt.Errorf("render: invalid reference hit %d", k)
				}
				dst.Object = uint32(s.instOrder[s.tlas.order[k-1]]) + 1
				if motion != nil {
					dst.Motion, dst.PreviousDepth = motion[dst.Object-1].vector(dst.Position, word(28), scalar(29), scalar(30), width, int(v.Height), (c.FirstRow+y)*width+i, c.Panorama)
				}
			}
		}
	}
	return nil
}

// A reference hit identifies a point on a triangle. Interpolate the same
// corners after evaluating the previous pose, before perspective division.
type previousSurface struct {
	depth     mgl32.Vec2 // clip depth offset and scale for parallel projections
	transform mgl32.Mat4
	corners   []uint32
	vertices  []mgl32.Vec4
}

func (r *Renderer) previousSurfaces(prev *gfx.FramePacket, current []gfx.Instance, v gfx.View, panorama bool) []previousSurface {
	if prev == nil || len(prev.Views) == 0 || v.Lens.Cut {
		return nil
	}
	vp := prev.Views[0].Proj.Mul4(prev.Views[0].View)
	if panorama {
		vp = prev.Views[0].View
	}
	ids := make(map[uint64]int)
	for i, in := range prev.Instances {
		if in.MotionID == 0 {
			continue
		}
		if _, exists := ids[in.MotionID]; exists {
			ids[in.MotionID] = -1
		} else {
			ids[in.MotionID] = i
		}
	}
	out := make([]previousSurface, len(current))
	// Use isolated packing counters so an offline read never changes live statistics.
	packer := Renderer{limits: r.limits}
	for i, in := range current {
		if in.MotionID == 0 {
			out[i].transform = vp
			continue
		}
		index, found := ids[in.MotionID]
		if !found || index < 0 {
			continue
		}
		old := prev.Instances[index]
		if old.Mesh != in.Mesh || old.Submesh != in.Submesh {
			continue
		}
		rt := r.rt.meshes[in.Mesh]
		if rt == nil || rt.deform == nil {
			out[i].transform = vp.Mul4(old.Transform).Mul4(in.Transform.Inv())
			continue
		}
		m, ok := r.meshes.Get(meshHandle(in.Mesh))
		if !ok || int(in.Submesh) >= len(rt.parts) {
			continue
		}
		var pose rayPoseInput
		if len(rt.deform.skin) > 0 {
			clip, tracks, known := r.animation.posed(prev)
			if !known || old.Palette == 0 || uint64(old.Palette) > uint64(len(prev.Palettes)) {
				continue
			}
			if clip != nil && uint64(old.Palette) <= uint64(len(tracks)) && !tracks[old.Palette-1].Packet {
				if clip.joints < int(m.joints) {
					continue
				}
				pose.joints = make([]mgl32.Mat4, clip.joints)
				clip.sampleActor(prev, tracks[old.Palette-1], pose.joints)
			} else {
				pal := prev.Palettes[old.Palette-1]
				if pal.Count < m.joints || uint64(pal.First)+uint64(pal.Count) > uint64(len(prev.Joints)) {
					continue
				}
				pose.joints = prev.Joints[pal.First:][:m.joints]
			}
		}
		if m.morphs != nil && m.morphs.baked != nil {
			pose.active = playActive(prev, old.Play, m.morphs.baked.clips)
		} else if m.morphs != nil && old.Morphs.Count != 0 {
			w := old.Morphs
			if uint64(w.First)+uint64(w.Count) > uint64(len(prev.Morphs)) {
				continue
			}
			var weights morphs
			packer.packWeightSet(&weights, prev.Morphs[w.First:][:w.Count], m.morphs.targets)
			pose.active = weights.data
		}
		var posed rtPoses
		if !posed.deformVertices(rt.deform, pose) {
			continue
		}
		out[i] = previousSurface{transform: vp.Mul4(old.Transform), corners: rt.parts[in.Submesh].corners, vertices: posed.vertices}
	}
	// Clip w holds the depth in a perspective view only.
	if proj := &prev.Views[0].Proj; !panorama && proj[15] != 0 && proj[10] != 0 && proj[14] != 0 {
		for i := range out {
			out[i].depth = mgl32.Vec2{proj[14], proj[10]}
		}
	}
	return out
}

func (s previousSurface) vector(pos mgl32.Vec3, triangle uint32, u, v float32, width, height, index int, panorama bool) (mgl32.Vec2, float32) {
	if len(s.vertices) > 0 {
		if uint64(triangle)*3+2 >= uint64(len(s.corners)) {
			return mgl32.Vec2{}, 0
		}
		t := s.corners[triangle*3:]
		pos = s.vertices[t[0]].Vec3().Mul(1 - u - v).Add(s.vertices[t[1]].Vec3().Mul(u)).Add(s.vertices[t[2]].Vec3().Mul(v))
	}
	clip := s.transform.Mul4x1(pos.Vec4(1))
	if clip[3] <= 0 || !finite(clip[:]...) {
		return mgl32.Vec2{}, 0
	}
	if panorama {
		uv := panoramaUV(clip.Vec3())
		dx := uv[0]*float32(width) - float32(index%width) - .5
		dx -= float32(width) * float32(math.Round(float64(dx)/float64(width)))
		return mgl32.Vec2{dx, uv[1]*float32(height) - float32(index/width) - .5}, clip.Vec3().Len()
	}
	depth := clip[3]
	if s.depth[1] != 0 {
		depth = (s.depth[0] - clip[2]) / s.depth[1]
	}
	return mgl32.Vec2{(clip[0]/clip[3]+1)*.5*float32(width) - float32(index%width) - .5, (1-clip[1]/clip[3])*.5*float32(height) - float32(index/width) - .5}, depth
}
