package render

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// PoseClip is an immutable sampled or procedural loop of skinning matrices.
// All actors share the sample buffer and may play it at different rates.
type PoseClip struct {
	procedural, program, timed         bool
	samples                            []mgl32.Mat4
	joints, frames                     int
	translation, displacement, stretch float32
}

// Sample writes the matrices of a track at tick zero, one per joint. A packet
// can take them when SetPosePlayback cannot play the clip.
func (c *PoseClip) Sample(t PoseTrack, out []mgl32.Mat4) {
	c.sampleActor(&gfx.FramePacket{}, t, out[:c.joints])
}

// NewPoseClip copies frame-major palette matrices, including inverse bind.
// Bake dense samples for nonlinear motion. Playback linearly interpolates
// final matrices, including the last sample back to the first.
func NewPoseClip(joints int, samples []mgl32.Mat4) (*PoseClip, error) {
	if joints <= 0 || joints > gfx.MaxPaletteJoints || len(samples) == 0 || len(samples)%joints != 0 || len(samples)/joints > 1<<24 {
		return nil, fmt.Errorf("render: invalid clip with %d samples and %d joints", len(samples), joints)
	}
	c := &PoseClip{joints: joints, frames: len(samples) / joints}
	for i := range samples {
		m := &samples[i]
		if !affineShadow(m) || !finite(m[:]...) {
			return nil, fmt.Errorf("render: non-affine pose matrix %d", i)
		}
		c.translation = max(c.translation, m.Col(3).Vec3().Len())
		c.stretch = max(c.stretch, poseNorm(m, 0))
		c.displacement = max(c.displacement, poseNorm(m, 1))
	}
	if !finite(c.translation, c.stretch, c.displacement) {
		return nil, errors.New("render: clip bounds overflow")
	}
	c.samples = slices.Clone(samples)
	return c, nil
}

// Bound the spectral norm of A or A-I with sqrt(||A||_1 ||A||_infinity).
// A convex blend of any two samples obeys the same upper bound.
func poseNorm(m *mgl32.Mat4, diagonal float32) float32 {
	var rows, cols [3]float32
	for i := range 3 {
		for j := range 3 {
			v := m[4*i+j]
			if i == j {
				v -= diagonal
			}
			rows[j] += abs32(v)
			cols[i] += abs32(v)
		}
	}
	return float32(math.Sqrt(float64(slices.Max(rows[:])) * float64(slices.Max(cols[:]))))
}

// PoseTrack selects the frame at tick zero and the signed playback rate.
// Zero FramesPerTick holds a fixed pose. Negative values run backwards.
type PoseTrack struct {
	Frame, FramesPerTick float32
	Controls             PoseControls // program inputs, zero for ordinary clips
	// Packet leaves this palette to the packet's joints, for an actor whose
	// pose is not in the clip at the moment. Only for clips of NewPoseClip.
	Packet bool
}

// SetPosePlayback replaces packet joint evaluation with clip sampling. Supply
// one track for each contiguous AddPalette allocation, in palette order,
// all with the clip's joint count. The caller can leave the matrices unwritten.
// With a clip of NewPoseClip, the palettes after the last track keep the
// packet's joints and can have any size.
// Pass nil, nil to resume packet joints. A new tick or alpha automatically
// wakes RenderIfChanged even if the scene revision stays the same.
//
// Vulkan, DX12 and Metal can sample into the skinning buffer for temporal
// motion history and supported native ray builds. Other devices upload
// CPU-sampled matrices. The GPU probe builder skins animated triangles
// before tracing. Host tree builders and portable ray traversal mirror
// only the palettes they need on the CPU.
func (r *Renderer) SetPosePlayback(c *PoseClip, tracks []PoseTrack) error {
	if err := r.optionAllowed("pose playback"); err != nil {
		return err
	}
	a := &r.animation
	moving, fast := false, false
	if c == nil {
		if len(tracks) != 0 {
			return errors.New("render: tracks require a pose clip")
		}
	} else {
		if c.joints == 0 || len(tracks) == 0 || len(tracks) > gfx.MaxFrameJoints/c.joints {
			return errors.New("render: invalid pose playback size")
		}
		for i, t := range tracks {
			if t.Packet && !c.sampled() || !t.Controls.valid() || (!c.program && t.Controls != (PoseControls{})) || !finite(t.Frame, t.FramesPerTick) || abs32(t.FramesPerTick) > math.MaxFloat32/(posePeriod*2) {
				return fmt.Errorf("render: invalid pose track %d", i)
			}
			moving = moving || t.FramesPerTick != 0 && !t.Packet
			fast = fast || !t.Packet && t.fastPlayback()
		}
	}
	if c == a.clip && slices.Equal(tracks, a.tracks) {
		return nil
	}
	a.remember()
	if c != nil && c == a.clip && c.program && len(tracks) == len(a.tracks) && slices.EqualFunc(tracks, a.tracks, func(l, r PoseTrack) bool { return l.Frame == r.Frame && l.FramesPerTick == r.FramesPerTick }) {
		for i, t := range tracks {
			a.updateInputs(i, t.Controls)
		}
		r.viewCache.valid = false
		return nil
	}
	if c != nil && c == a.clip && !c.program && len(tracks) == len(a.tracks) && slices.EqualFunc(tracks, a.tracks, func(l, r PoseTrack) bool { return l.Packet == r.Packet }) {
		// The clip's bounds hold at any time, so the scene can stay.
		for i, t := range tracks {
			if t != a.tracks[i] {
				a.tracks[i] = t
				a.pendingInputs = append(a.pendingInputs, i)
			}
		}
		a.fast = fast
		a.playing = moving && (c.timed || c.frames > 1)
		r.viewCache.valid = false
		return nil
	}
	if c != a.clip || len(tracks) != len(a.tracks) {
		// The old palettes go with the buffers. Other tracks of the same
		// clip leave them in place as the previous pose.
		past := a.past
		if c != nil && c == a.clip {
			a.resize(r)
		} else {
			a.free(r)
		}
		a.past = past
		r.motion.finish(false)
	}
	a.clip = c
	a.tracks = append(a.tracks[:0], tracks...)
	a.fast = fast
	a.playing = c != nil && moving && (c.timed || !c.program && c.frames > 1)
	a.valid = false
	r.invalidateResident()
	r.shadowCache.enabled = false
	r.shadowCache.invalidate()
	return nil
}

// GPUAnimationStats reports playback work on the most recent rendered frame.
// ClipBytes and ControlBytes count successful input transfers in bytes.
type GPUAnimationStats struct {
	GPU                        bool
	Actors, Joints, Dispatches uint32 // raster playback, including motion-history dispatches
	ClipBytes, ControlBytes    uint64
	RayJoints                  uint32 // matrices sampled for portable ray geometry
	Gathered                   uint32 // packet palettes reconstructed from shared samples
	Packet                     uint32 // palettes with the packet's joints next to played ones
	PacketBytes                uint64 // transferred for them
	GIJoints                   uint32 // matrices sampled for the CPU probe-scene update
	GITriangles                uint32 // triangles skinned on the GPU before a probe update
	GIPoseDispatches           uint32 // separate palette evaluations to preserve temporal history
}

// GPUAnimationStats reports the last playback update.
func (r *Renderer) GPUAnimationStats() GPUAnimationStats { return r.animation.stats }

// posePast is what posed the last frame drawn before the tracks changed.
type posePast struct {
	clip   *PoseClip // nil: the packet's joints
	tracks []PoseTrack
	tick   uint64
	alpha  float32
	drawn  bool // false: nothing changed since the first frame
}

func (a *posePlayback) remember() {
	if a.drawn {
		a.past = posePast{a.clip, append(a.past.tracks[:0], a.tracks...), a.drawnTick, a.drawnAlpha, true}
		a.drawn = false
	}
}

// posed returns the clip and tracks of an earlier packet, or false if they
// are no longer known. Without a clip, the packet holds the joints.
func (a *posePlayback) posed(p *gfx.FramePacket) (*PoseClip, []PoseTrack, bool) {
	old := &a.past
	if !old.drawn || p.Tick > old.tick || p.Tick == old.tick && p.Alpha > old.alpha {
		return a.clip, a.tracks, true
	}
	return old.clip, old.tracks, p.Tick == old.tick && p.Alpha == old.alpha
}

type posePlayback struct {
	clip                                 *PoseClip
	past                                 posePast
	drawn                                bool // with the current tracks, at the time below
	drawnTick                            uint64
	drawnAlpha                           float32
	pendingInputs, changedInputs         []int
	allChanged, timeChanged              bool
	tracks                               []PoseTrack
	playing, valid, gpu, changed, failed bool
	fast                                 bool // at least one track needs a fresh phase on every clock change
	tick                                 uint64
	alpha                                float32
	epoch                                uint64
	before                               gfx.SubmissionIndex
	original, scratch                    []mgl32.Mat4
	controls                             []byte
	layout                               gfx.BindGroupLayoutID
	pipe                                 gfx.PipelineID
	group                                gfx.BindGroupID
	samples, input, output               gfx.BufferID
	stats                                GPUAnimationStats
	bank                                 paletteBank
	giScratch                            []mgl32.Mat4
	packets                              packetPoses
	joints                               int // in the last packet
	rayPoses, giPose, giGPUPose          []rayClipPose
	giGroup                              gfx.BindGroupID
	giOutput                             gfx.BufferID
	giFailed                             bool
	previous, current                    gfx.PipelineID
	history                              gfx.BindGroupID
	historyOutput                        gfx.BufferID
}

func (a *posePlayback) free(r *Renderer) {
	a.releaseCompute(r)
	// A later playback must not repeat a version that a ray pose has seen.
	*a = posePlayback{packets: packetPoses{serial: a.packets.serial}}
}

// resize prepares for another number of tracks. The clip stays on the GPU.
func (a *posePlayback) resize(r *Renderer) {
	a.releaseTracks(r)
	a.pendingInputs, a.changedInputs = a.pendingInputs[:0], a.changedInputs[:0]
	a.forgetPalettes()
}

// forgetPalettes drops what is kept for each palette on the CPU.
func (a *posePlayback) forgetPalettes() {
	a.rayPoses, a.giPose, a.giGPUPose = nil, nil, nil
	a.valid = false
}

func (a *posePlayback) releaseCompute(r *Renderer) {
	a.releaseTracks(r)
	r.Defer(a.previous.Resource())
	r.Defer(a.current.Resource())
	r.Defer(a.pipe.Resource())
	r.Defer(a.layout.Resource())
	r.Defer(a.samples.Resource())
	a.previous, a.current, a.layout, a.pipe, a.samples = 0, 0, 0, 0, 0
	a.bank.uploaded = 0
}

// releaseTracks frees what depends on the number of tracks.
func (a *posePlayback) releaseTracks(r *Renderer) {
	a.releaseGI(r)
	r.Defer(a.history.Resource())
	r.Defer(a.group.Resource())
	r.Defer(a.input.Resource())
	a.history, a.historyOutput, a.group, a.input, a.output = 0, 0, 0, 0, 0
	a.controls = nil
}

func (a *posePlayback) releaseGI(r *Renderer) {
	r.Defer(a.giGroup.Resource())
	r.Defer(a.giOutput.Resource())
	a.giGroup, a.giOutput = 0, 0
}

func (a *posePlayback) advanced(p *gfx.FramePacket) bool {
	return !a.valid || len(a.pendingInputs) > 0 || a.playing && (a.tick != p.Tick || a.alpha != p.Alpha)
}

func (a *posePlayback) observe(r *Renderer, p *gfx.FramePacket) {
	if a.clip != nil && p != nil && a.advanced(p) {
		r.viewCache.valid = false
	}
}

// pose_compute.wgsl processes 64 lanes per group. The hierarchical program
// packs whole actors into a shared array of 128 matrices. History copies
// and ordinary clips use one lane per matrix.
const (
	poseLanes = 64
	poseChain = 128
)

func (r *Renderer) poseFits(joints, groups uint32) bool {
	return r.dev.Caps().Backend.DesktopCompute() &&
		r.limits.MaxStorageBuffersPerShaderStage >= 3 &&
		r.limits.MaxBindingsPerBindGroup >= 3 &&
		uint64(joints)*jointStride <= r.cullLimit() &&
		uint64(groups) <= r.limits.MaxComputeWorkgroupsPerDimension &&
		r.checkWorkgroup("pose sampling", poseLanes, 1) == nil
}

func (a *posePlayback) canCompute(r *Renderer, p *gfx.FramePacket, n int) bool {
	limit := r.cullLimit()
	if a.failed || n > gfx.MaxFrameJoints || !r.motionPoseFits(n, len(p.Instances)) ||
		uint64(len(a.clip.samples)+len(a.packets.joints))*jointStride > limit || uint64(a.controlSize()) > limit ||
		a.clip.program && r.limits.MaxComputeWorkgroupStorageSize < poseChain*jointStride {
		return false
	}
	groups := a.groupsFor(uint32(len(a.tracks)), uint32(n))
	if r.objectMotion() {
		groups = max(groups, jointGroups(uint32(n)))
	}
	return r.poseFits(uint32(n), groups)
}

func (a *posePlayback) prepare(r *Renderer, p *gfx.FramePacket) error {
	a.stats = GPUAnimationStats{}
	if p != nil {
		a.drawn, a.drawnTick, a.drawnAlpha = true, p.Tick, p.Alpha
	}
	c := a.clip
	if c == nil {
		return nil
	}
	n, err := a.checkLayout(p)
	if err != nil {
		return err
	}
	if a.joints != 0 && n != a.joints {
		// The previous poses no longer fit the buffers of this frame.
		a.releaseGI(r)
		a.forgetPalettes()
		r.motion.finish(false)
	}
	a.joints = n
	a.takePacket(p)
	gpu := a.canCompute(r, p, n)
	if gpu {
		if err := r.ensureJointBuffer(uint32(n)); err != nil {
			return err
		}
		a.makeRoom(r)
		if err := a.ensure(r); err != nil {
			a.releaseCompute(r)
			if errors.Is(err, gfx.ErrDeviceLost) {
				return err
			}
			r.log.Warn("render: falling back to CPU clip sampling", "err", err)
			a.failed = true
			gpu = false
		}
	}
	if gpu != a.gpu {
		r.motion.finish(false)
		r.invalidateResident()
		r.shadowCache.enabled = false
		r.shadowCache.invalidate()
		a.valid = false
	}
	// A failed submission leaves the previous joint buffer unchanged.
	a.allChanged = !a.valid || gpu && a.before == r.last
	a.timeChanged = a.tick != p.Tick || a.alpha != p.Alpha
	a.changed = a.advanced(p) || a.allChanged || a.packets.changed()
	slices.Sort(a.pendingInputs)
	a.changedInputs, a.pendingInputs = slices.Compact(a.pendingInputs), a.changedInputs[:0]
	a.stats.GPU, a.stats.Actors, a.stats.Joints = gpu, uint32(len(a.tracks)), uint32(n)
	a.stats.Packet = a.packets.count()
	a.gpu = gpu
	if gpu {
		r.jointData = r.jointData[:0]
		if a.packets.changed() {
			r.resident.invalidate() // the bounds follow these joints
		}
		if a.changed {
			if err := a.upload(r, p); err != nil {
				a.valid = false
				return err
			}
		}
	} else {
		if a.changed {
			s := r.scenes.source
			if s != nil && !a.packets.on && r.scenes.patchable && !s.full && !s.regroup && s.tail == 0 && r.resident.revision != 0 && !a.allChanged && len(a.scratch) == n {
				// CPU fallback has the same palette dependencies as compute.
				// Route only changed actors through the scene's reverse index.
				for actor, t := range a.tracks {
					if !a.changedPalette(p, uint32(actor+1)) {
						continue
					}
					start := actor * a.clip.joints
					a.clip.sampleActor(p, t, a.scratch[start:])
					for j := range a.clip.joints {
						s.joints = append(s.joints, start+j)
					}
				}
			} else {
				a.sample(p)
				r.resident.invalidate()
			}
		}
		a.original, p.Joints = p.Joints, a.scratch
	}
	a.tick, a.alpha, a.valid = p.Tick, p.Alpha, true
	return nil
}

func (a *posePlayback) restore(p *gfx.FramePacket) {
	if a.original != nil {
		p.Joints, a.original = a.original, nil
	}
}

// Rebase playback periodically so interpolated frame fractions survive
// long sessions. Between rebases only a 16-byte header changes per tick.
const posePeriod = 256

// Beyond 2^23 elapsed frames a float32 no longer keeps subframe
// precision, and the rounded quotient can even produce a negative index.
func (t PoseTrack) fastPlayback() bool {
	return abs32(t.FramesPerTick) >= (1<<23)/posePeriod
}

func (c *PoseClip) phase(t PoseTrack, epoch uint64, p *gfx.FramePacket) (float32, float32) {
	// Whole loops can be omitted for the integer epoch, but keep the
	// full rate for the fractional alpha at the end of a tick.
	frames := float64(c.frames)
	rate := math.Mod(float64(t.FramesPerTick), frames)
	initial := math.Mod(float64(t.Frame), frames)
	playback := t.FramesPerTick
	if t.fastPlayback() {
		// Reduce the integer and fractional offsets separately. Send this
		// exact phase with zero velocity so the GPU samples the same frame.
		epoch = p.Tick
		initial += math.Mod(float64(p.Alpha)*float64(playback), frames)
		playback = 0
	}
	phase := math.Mod(initial+math.Mod(float64(epoch)*rate, frames), frames)
	if phase < 0 {
		phase += float64(c.frames)
	}
	return float32(phase), playback
}

// Portable traversal needs CPU triangles. Keep the GPU palette live for
// raster, shadows, GI and motion. Mirror only referenced tracks when their
// clock or their actor controls differ from the last CPU evaluation.
func (a *posePlayback) sampleRayPalettes(p *gfx.FramePacket, indices []int) {
	if len(a.rayPoses) != len(p.Palettes) {
		a.rayPoses = make([]rayClipPose, len(p.Palettes))
		a.scratch = slices.Grow(a.scratch[:0], len(p.Joints))[:len(p.Joints)]
	}
	visit := func(i int) {
		pal := p.Instances[i].Palette
		if pal == 0 || uint64(pal) > uint64(len(p.Palettes)) {
			return
		}
		pose := a.rayPose(pal)
		j := pal - 1
		if pose == a.rayPoses[j] {
			return
		}
		a.samplePalette(p, int(j), a.scratch[p.Palettes[j].First:])
		a.rayPoses[j] = pose
		a.stats.RayJoints += p.Palettes[j].Count
	}
	if indices == nil {
		for i := range p.Instances {
			visit(i)
		}
	} else {
		for _, i := range indices {
			visit(i)
		}
	}
}

func (a *posePlayback) sample(p *gfx.FramePacket) {
	clear(a.rayPoses)
	c := a.clip
	n := c.joints * len(a.tracks)
	for i := len(a.tracks); i < len(a.packets.first); i++ {
		n += int(p.Palettes[i].Count)
	}
	a.scratch = slices.Grow(a.scratch[:0], n)[:n]
	for actor := range a.tracks {
		a.samplePalette(p, actor, a.scratch[actor*c.joints:])
	}
	for i := len(a.tracks); i < len(a.packets.first); i++ {
		a.samplePalette(p, i, a.scratch[p.Palettes[i].First:])
	}
}

func (c *PoseClip) sampleActor(p *gfx.FramePacket, t PoseTrack, out []mgl32.Mat4) {
	epoch := p.Tick / posePeriod * posePeriod
	elapsed := float32(p.Tick-epoch) + p.Alpha
	phase, rate := c.phase(t, epoch, p)
	time := phase + elapsed*rate
	frame := time - float32(math.Floor(float64(time/float32(c.frames))))*float32(c.frames)
	if frame < 0 || frame >= float32(c.frames) {
		// Rounding close to the loop boundary must never index outside it.
		frame = 0
	}
	if c.program {
		c.evaluate(frame/float32(c.frames), t.Controls, out)
		return
	}
	if c.procedural {
		c.oscillate(frame/float32(c.frames), out)
		return
	}
	i := int(frame) % c.frames
	j := (i + 1) % c.frames
	f := frame - float32(math.Floor(float64(frame)))
	for k := range c.joints {
		l, r := c.samples[i*c.joints+k], c.samples[j*c.joints+k]
		dst := &out[k]
		for q := range dst {
			dst[q] = l[q]*(1-f) + r[q]*f
		}
	}
}

func (a *posePlayback) ensure(r *Renderer) error {
	if a.group != 0 && a.output == r.shared.joints && (a.clip == nil || !r.objectMotion() || a.previous != 0) {
		return nil
	}
	if a.layout == 0 {
		d := layoutPoseCompute()
		var err error
		if a.layout, err = r.dev.CreateBindGroupLayout(&d); err != nil {
			return err
		}
		entry := "cs_pose"
		if a.clip == nil {
			entry = "cs_gather"
		} else if a.clip.program {
			entry = "cs_program"
		} else if a.clip.procedural {
			entry = "cs_oscillate"
		} else if a.packets.on {
			entry = "cs_mixed"
		}
		if err = r.computePipelines("pose_compute.wgsl", "trogon.pose", []gfx.BindGroupLayoutID{a.layout}, map[string]*gfx.PipelineID{entry: &a.pipe}); err != nil {
			return err
		}
	}
	if a.clip != nil && r.objectMotion() && a.previous == 0 {
		if err := r.computePipelines("pose_compute.wgsl", "trogon.pose.motion", []gfx.BindGroupLayoutID{a.layout}, map[string]*gfx.PipelineID{"cs_previous": &a.previous, "cs_current": &a.current}); err != nil {
			return err
		}
	}
	if a.samples == 0 {
		var err error
		size := uint64(a.bank.capacity)
		if a.clip != nil {
			size = uint64(len(a.clip.samples)+a.packets.capacity) * jointStride
		}
		if a.samples, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "pose.samples", Size: size, Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemInstance}); err != nil {
			return err
		}
		if a.clip != nil {
			if err = r.dev.WriteBuffer(a.samples, 0, uploadBytes(a.clip.samples)); err != nil {
				return err
			}
			a.stats.ClipBytes = uint64(len(a.clip.samples)) * jointStride
		}
	}
	if a.input == 0 {
		if a.clip != nil {
			a.controls = make([]byte, a.controlSize())
		}
		var err error
		if a.input, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "pose.input", Size: uint64(cap(a.controls)), Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemInstance}); err != nil {
			return err
		}
	}
	r.Defer(a.group.Resource())
	r.Defer(a.history.Resource())
	a.history = 0
	a.output = r.shared.joints
	entries := poseComputeBindings{PoseInput: a.input, PoseSamples: a.samples, PoseOutput: a.output}
	var err error
	a.group, err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "pose.compute", Layout: a.layout, Entries: entries.entries()})
	return err
}

func (a *posePlayback) controlSize() int {
	n := 16 * (len(a.tracks) + 1)
	if a.clip.program {
		n += 32 * len(a.tracks)
	}
	if a.packets.on {
		n += 16
	}
	return n
}

func (a *posePlayback) upload(r *Renderer, p *gfx.FramePacket) error {
	epoch := p.Tick / posePeriod * posePeriod
	h := [4]float32{float32(a.clip.frames), float32(a.clip.joints), float32(p.Tick-epoch) + p.Alpha, float32(a.stats.Joints)}
	putFloats(a.controls, h[:])
	data := a.controls[:16]
	if !a.valid || a.epoch != epoch || a.fast && a.timeChanged || !a.clip.program && len(a.changedInputs) > 0 {
		data = a.controls[:16*(len(a.tracks)+1)]
		for i, t := range a.tracks {
			phase, rate := a.clip.phase(t, epoch, p)
			v := [2]float32{phase, rate}
			putFloats(a.controls[(1+i)*16:], v[:])
		}
		if a.packets.on {
			data = a.controls
			a.putPacket()
		}
	}
	if a.clip.program {
		var spans instanceUploads
		off := 16 * (1 + len(a.tracks))
		if !a.valid {
			data = a.controls
			for i, t := range a.tracks {
				putFloats(a.controls[off+32*i:], t.Controls[:])
			}
		} else {
			for _, i := range a.changedInputs {
				start := off + 32*i
				putFloats(a.controls[start:], a.tracks[i].Controls[:])
				spans.split(start, start+32)
			}
			if err := spans.write(r.dev, a.input, a.controls); err != nil {
				return err
			}
			for _, s := range spans.spans[:spans.count] {
				a.stats.ControlBytes += uint64(s.end - s.start)
			}
		}
	}
	if err := r.dev.WriteBuffer(a.input, 0, data); err != nil {
		return err
	}
	if err := a.uploadPacket(r); err != nil {
		return err
	}
	a.epoch = epoch
	a.stats.ControlBytes += uint64(len(data))
	return nil
}

func (a *posePlayback) dispatch(r *Renderer) {
	a.dispatchInto(r, &r.cmds)
}

func (a *posePlayback) dispatchInto(r *Renderer, c *gfx.CommandList) {
	if a.stats.Dispatches != 0 {
		return
	}
	if a.stats.Gathered != 0 {
		a.compute(c, a.pipe, a.group)
		return
	}
	if !a.gpu {
		return
	}
	history := r.objectMotion() && r.motion.joints.prefix != 0
	if history {
		a.compute(c, a.previous, a.history)
	}
	if a.changed {
		a.compute(c, a.pipe, a.group)
		a.before = r.last
	}
	if history {
		a.compute(c, a.current, a.history)
	}
}

func jointGroups(n uint32) uint32 { return (n + poseLanes - 1) / poseLanes }

func (a *posePlayback) groupsFor(actors, joints uint32) uint32 {
	if a.clip != nil && a.clip.program {
		perGroup := poseChain / uint32(a.clip.joints)
		return (actors + perGroup - 1) / perGroup
	}
	return jointGroups(joints)
}

func (a *posePlayback) poseGroups() uint32 {
	return a.groupsFor(a.stats.Actors, a.stats.Joints)
}

func (a *posePlayback) compute(c *gfx.CommandList, pipe gfx.PipelineID, group gfx.BindGroupID) {
	c.BeginCompute()
	c.SetPipeline(pipe)
	c.SetBindGroup(0, group)
	groups := jointGroups(a.stats.Joints)
	if pipe == a.pipe {
		groups = a.poseGroups()
	}
	c.Dispatch(groups, 1, 1)
	c.EndPass()
	a.stats.Dispatches++
}

func (a *posePlayback) bounds(m *mesh, palette uint32, joints []mgl32.Mat4, bind, radius, stretch float32) (float32, float32) {
	if a.gpu && !a.packetPalette(palette) {
		c := a.clip
		return max(radius, c.translation+c.displacement*m.center.Len()+c.stretch*bind), max(stretch, c.stretch)
	}
	for j := range joints {
		cx, cy, cz, scale := instanceBounds(&joints[j], m.center)
		dx, dy, dz := cx-m.center[0], cy-m.center[1], cz-m.center[2]
		// Match the rounding of Vec3.Len and the separate radius product
		// in the full joint transform, including on FMA targets.
		distance := float32(math.Sqrt(float64(dx*dx + float32(dy*dy) + dz*dz)))
		stretch = max(stretch, scale)
		radius = max(radius, distance+float32(bind*scale))
	}
	return radius, stretch
}
