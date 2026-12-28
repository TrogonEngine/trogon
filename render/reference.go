package render

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// ReferenceSettings configures a bounded offline capture. Previous is
// optional. Match parts by MotionID, never by transient draw order.
type ReferenceSettings struct {
	Sources ReferenceSources
	// Lens replaces the pinhole with a spherical prescription.
	Lens        []LensSurface
	LightGroups []ReferenceLightGroup
	Mattes      bool // retain per-path primary coverage for object and material masks
	// FirstRow and RowCount select a horizontal band in full-frame
	// coordinates. Both zero selects the entire frame.
	FirstRow, RowCount int
	ResetHistory       bool
	// DenoisePasses traces 1–64 passes of Samples paths at one shutter
	// time. One measures noise within a pass (at least two RGB paths or
	// two full spectra). Zero traces one pass without filtering.
	DenoisePasses int
	// Adaptive is the target relative RMS error of the linear beauty
	// estimate. Zero uses Samples everywhere, otherwise Samples is a cap.
	Adaptive float32
	// Caustics traces focused light into a world-space photon map.
	Caustics ReferenceCaustics
	// Spectral samples 16 visible bands. Use complete multiples of 16 paths per pixel.
	Spectral bool
	// ThinLens samples the view aperture in world space for the beauty passes.
	ThinLens bool
	// Scene gives light the raster passes' units and materials their GGX
	// highlights, so that Beauty is what the real-time picture converges
	// to. Otherwise lamps shine as radiometric sources (a factor of 1/pi)
	// on matte surfaces, and only metal reflects.
	Scene bool
	// Centred sends every ray through its pixel's centre, as a raster pass
	// without anti-aliasing does, instead of spreading them over the pixel.
	Centred          bool
	Samples, Bounces int
	Seed             uint32
	Previous         *gfx.FramePacket
	Raster           bool // add the linear real-time HDR image at native scene size
}

// ReferenceGlass describes a glass interface visible to the centre ray.
// The ordinary guides still describe the opaque receiver behind it.
type ReferenceGlass struct {
	Object uint32
	Depth  float32
	Normal mgl32.Vec3
	Motion mgl32.Vec2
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

type ReferenceFrame struct {
	Glass       []ReferenceGlass // optional, row-major, zero ID outside the glass
	LightLayers []ReferenceLightLayer
	Coverage    [][]ReferenceCoverage
	// LightSlots maps the first 32 resident lights to packet indices.
	LightSlots    []int
	MeshBytes     []uint64
	ProbeUV       []mgl32.Vec2
	Width, Height int
	Pixels        []ReferencePixel
	// Denoised is optional scene-linear RGB. Pixels retain the raw means.
	Denoised []mgl32.Vec3
	// SampleCounts reports paths traced per pixel across all passes
	// when Adaptive is enabled.
	SampleCounts []uint32
	Instances    []gfx.Instance
	LOD          []uint8
}

func (r *Renderer) referencePipeline(native bool) (gfx.PipelineID, error) {
	idx := 0
	if native {
		idx = 1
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
	code, err := preprocess(src.text, func(s string) bool { return native && s == "NATIVE_RAYS" || s == lightSwitch })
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

const referenceHeader = 15 * 4

func (c ReferenceSettings) referenceStride(hasMap bool) int {
	// Single-pass denoising adds path variance. A live map also
	// returns primary photon RGB and its variance.
	words := 31
	if c.DenoisePasses == 1 {
		words = 32
		if hasMap {
			words = 43
		}
	}
	if c.Adaptive > 0 {
		words++
	}
	if c.Mattes {
		words += c.Samples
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
	if p == nil || len(p.Views) != 1 || p.Views[0].Target != gfx.TargetOffscreen || len(p.Instances) == 0 || c.Samples < 1 || c.Samples > 1024 || c.Bounces < 1 || c.Bounces > 12 {
		return nil, fmt.Errorf("render: reference needs a populated offscreen view, 1–1024 samples and 1–12 bounces")
	}
	if c.Scene && (c.Sources.Emissive || c.Sources.Sky) {
		return nil, fmt.Errorf("render: importance sampling requires the radiometric reference")
	}
	tags, err := c.lightTags(p)
	if err != nil {
		return nil, err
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
	if c.Spectral && c.Samples%16 != 0 {
		return nil, fmt.Errorf("render: spectral capture needs a multiple of 16 samples")
	}
	v := p.Views[0]
	if v.Proj[15] != 0 && (len(c.Lens) != 0 || c.ThinLens) {
		return nil, fmt.Errorf("render: a lens prescription or aperture requires perspective")
	}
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
	if c.FirstRow != 0 || c.RowCount != 0 {
		if c.FirstRow < 0 || c.RowCount <= 0 || c.FirstRow > height-c.RowCount {
			return nil, fmt.Errorf("render: invalid reference row range")
		}
		height = c.RowCount
	}
	groups := r.limits.MaxComputeWorkgroupsPerDimension
	rowBytes := uint64(width) * uint64(c.referenceStride(false))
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
	b := rtComputeBindings{RtVelocity: r.shared.whiteLinear, CloudShadeMap: r.cloudShade(), RtPreviousHdr: t.hdr, RtPreviousDepth: r.shared.whiteLinear, RtPreviousRefl: t.rtRefl, RtLights: t.lb.lights, GiProbes: probes, RtCoverage: s.coverage.buffer, RtDepth: t.depth, BlasNodes: s.blasNodes, BlasTris: s.blasTris, TlasNodes: s.tlasNodes, RtInstances: s.instances, RtIrradiance: r.shared.envIrr, RtSampler: r.shared.clampSampler}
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
	for _, g := range c.LightGroups {
		result.LightLayers = append(result.LightLayers, ReferenceLightLayer{Name: g.Name, Pixels: make([]mgl32.Vec3, len(result.Pixels))})
	}
	if c.Mattes {
		result.Coverage = make([][]ReferenceCoverage, len(result.Pixels))
	}
	lightTags := r.referenceTags(c, tags)
	if p.Environment.IBL != nil {
		b.RtIrradiance = r.shared.envSpec
	}
	sources := r.sourceTable(p, c.Sources)
	result.LightSlots = r.referenceSlots(t, 32)
	if c.Adaptive > 0 {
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
	var preview ReferencePreview
	var noise referenceNoise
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
		if err := r.traceReferencePass(ctx, reader, p, c, b, result, pass, &noise, lightTags, lens, sources); err != nil {
			return nil, err
		}
		if c.DenoisePasses > 0 {
			if err := preview.Add(result); err != nil {
				return nil, err
			}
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

func (r *Renderer) traceReferencePass(ctx context.Context, reader gfx.BufferReader, p *gfx.FramePacket, c ReferenceSettings, b rtComputeBindings, result *ReferenceFrame, pass int, noise *referenceNoise, tags, lens, sources []byte) error {
	const header = referenceHeader
	width, height := result.Width, result.Height
	groups := r.limits.MaxComputeWorkgroupsPerDimension
	v, s := p.Views[0], &r.rt
	grid, err := r.referencePhotons(ctx, reader, p, c, b)
	if err != nil {
		return err
	}
	stride := c.referenceStride(len(grid) > 0)
	if len(s.coverage.data) > 0 && s.coverage.data[0]&1 != 0 {
		stride += 40
		if result.Glass == nil {
			result.Glass = make([]ReferenceGlass, len(result.Pixels))
		}
	}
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
	fixed := uint64(header + table + len(grid) + len(tags) + len(lens) + len(sources))
	if fixed+rowBytes > r.cullLimit() {
		return fmt.Errorf("render: reference tables and one scanline exceed device limits: %w", gfx.ErrUnsupported)
	}
	rows := int(min(uint64(height), 8*min(groups, 8), (r.cullLimit()-fixed)/rowBytes, max(1, most/work)))
	size := header + width*rows*stride
	volumes := len(r.plumes.drawn) > 0
	var pipe gfx.PipelineID
	if volumes {
		pipe, err = r.volumePipeline(true)
	} else {
		pipe, err = r.referencePipeline(s.native.active)
	}
	if err != nil {
		return err
	}
	buf, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "reference", Size: uint64(size + table + len(grid) + len(tags) + len(lens) + len(sources)), Usage: gfx.BufferStorage | gfx.BufferCopyDst | gfx.BufferCopySrc, Tag: gfx.MemRenderTarget})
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
		motion = r.previousSurfaces(c.Previous, result.Instances, v)
	}
	weight := 1 / float32(pass+1)
	raw := make([]byte, size)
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
			noise.worldRadius = c.Caustics.radius()
			noise.radius = c.Caustics.radius() * float32(v.Height) * mgl32.Abs(v.Proj[5]) * .5
		}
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
	for y := 0; y < height; y += rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(height-y, rows)
		for j, x := range []uint32{v.Width, v.Height, uint32(c.Samples), uint32(c.Bounces), uint32(c.FirstRow + y), uint32(n), c.Seed} {
			binary.LittleEndian.PutUint32(raw[j*4:], x)
		}
		if err = r.dev.WriteBuffer(buf, 0, raw[:header]); err != nil {
			return err
		}
		if err := r.dispatchReference(pipe, group, (v.Width+7)/8, (uint32(n)+7)/8, volumes); err != nil {
			return err
		}
		data := raw[header : header+width*n*stride]
		if err = reader.ReadBuffer(buf, header, data); err != nil {
			return err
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
				result.SampleCounts[y*width+i] += n
			}
			if c.Mattes {
				end -= c.Samples
				result.Coverage[pixel], err = r.referenceCoverage(c, result.Coverage[pixel], paths, word, end)
				if err != nil {
					return err
				}
			}
			end -= 3 * len(c.LightGroups)
			for g, layer := range result.LightLayers {
				a := layer.Pixels[pixel]
				layer.Pixels[pixel] = a.Add(triple(end + 3*g).Sub(a).Mul(weight))
			}
			if noise.paths != nil {
				noise.paths[y*width+i] = scalar(31)
				if noise.photons != nil {
					noise.photons[y*width+i] = photonEstimate{flux: triple(33), variance: scalar(32)}
					if id := word(36); id != 0 {
						noise.secondary[y*width+i] = photonGuide{receiver: id, depth: scalar(37), position: triple(38), normal: photonRGB(word(41)).Mul(2).Sub(mgl32.Vec3{1, 1, 1}), albedo: photonRGB(word(42))}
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
			if result.Glass != nil {
				base := end - 10
				if k := word(base); k > 0 {
					if int(k) > len(s.tlas.order) {
						return fmt.Errorf("render: invalid glass hit %d", k)
					}
					pos := triple(base + 1)
					front := &result.Glass[pixel]
					front.Object = uint32(s.instOrder[s.tlas.order[k-1]]) + 1
					front.Depth = -v.View.Mul4x1(pos.Vec4(1))[2]
					front.Normal = triple(base + 4)
					if motion != nil {
						front.Motion, _ = motion[front.Object-1].vector(pos, word(base+7), scalar(base+8), scalar(base+9), width, int(v.Height), (c.FirstRow+y)*width+i)
					}
				}
			}
			if k := word(19); k > 0 {
				if int(k) > len(s.tlas.order) {
					return fmt.Errorf("render: invalid reference hit %d", k)
				}
				dst.Object = uint32(s.instOrder[s.tlas.order[k-1]]) + 1
				if motion != nil {
					dst.Motion, dst.PreviousDepth = motion[dst.Object-1].vector(dst.Position, word(28), scalar(29), scalar(30), width, int(v.Height), (c.FirstRow+y)*width+i)
				}
			}
		}
	}
	return nil
}

// A reference hit identifies a point on a triangle. Interpolate the same
// corners after evaluating the previous pose, before perspective division.
type previousSurface struct {
	depth     mgl32.Vec2
	transform mgl32.Mat4
	corners   []uint32
	vertices  []mgl32.Vec4
}

func (r *Renderer) previousSurfaces(prev *gfx.FramePacket, current []gfx.Instance, v gfx.View) []previousSurface {
	if prev == nil || len(prev.Views) == 0 || v.Lens.Cut {
		return nil
	}
	vp := prev.Views[0].Proj.Mul4(prev.Views[0].View)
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
			if old.Palette == 0 || uint64(old.Palette) > uint64(len(prev.Palettes)) {
				continue
			}
			pal := prev.Palettes[old.Palette-1]
			if pal.Count < m.joints || uint64(pal.First)+uint64(pal.Count) > uint64(len(prev.Joints)) {
				continue
			}
			pose.joints = prev.Joints[pal.First:][:m.joints]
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
	if proj := prev.Views[0].Proj; proj[15] != 0 && proj[10] != 0 && proj != mgl32.Ident4() {
		for i := range out {
			out[i].depth = mgl32.Vec2{proj[14], proj[10]}
		}
	}
	return out
}

func (s previousSurface) vector(pos mgl32.Vec3, triangle uint32, u, v float32, width, height, index int) (mgl32.Vec2, float32) {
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
	depth := clip[3]
	if s.depth[1] != 0 {
		depth = (s.depth[0] - clip[2]) / s.depth[1]
	}
	return mgl32.Vec2{(clip[0]/clip[3]+1)*.5*float32(width) - float32(index%width) - .5, (1-clip[1]/clip[3])*.5*float32(height) - float32(index/width) - .5}, depth
}
