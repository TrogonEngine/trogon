package render

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// The grid stores the refracted directions and spatial phases once. Only
// phases, packet origins and the wind attenuation vary between submissions.
// The GPU also evaluates wakes. Go callbacks remain on the host.
const swellBytes = 16 * (1 + 2*waveCount)
const maxSwellHulls = 8
const swellFrameBytes = swellBytes + 16*(1+3*maxWakes+4*maxSwellHulls)

type swellPass struct {
	layout      gfx.BindGroupLayoutID
	pipe        gfx.PipelineID
	group       gfx.BindGroupID
	grid, frame gfx.BufferID
	cmd         gfx.CommandList
	params      [swellFrameBytes / 4]float32
	field       *WaveRefraction
	center, min mgl32.Vec2
	failed      bool
	resident    bool
	revision    uint64
	samples     []float32
}

func (g *swellPass) free(r *Renderer) {
	if g == nil {
		return
	}
	r.Defer(g.group.Resource())
	r.Defer(g.grid.Resource())
	r.Defer(g.frame.Resource())
	r.Defer(g.pipe.Resource())
	r.Defer(g.layout.Resource())
	*g = swellPass{}
}

func (g *swellPass) init(r *Renderer, m *mesh, size uint64) (err error) {
	desc := layoutSwellCompute()
	if g.layout, err = r.dev.CreateBindGroupLayout(&desc); err != nil {
		return err
	}
	if err = r.computePipelines("swell_compute.wgsl", "ocean.swell", []gfx.BindGroupLayoutID{g.layout}, map[string]*gfx.PipelineID{"cs_swell": &g.pipe}); err != nil {
		return err
	}
	for _, b := range []struct {
		id *gfx.BufferID
		n  uint64
	}{{&g.grid, size}, {&g.frame, swellFrameBytes}} {
		if *b.id, err = r.dev.CreateBuffer(&gfx.BufferDesc{Label: "ocean.swell", Size: b.n, Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemMesh}); err != nil {
			return err
		}
	}
	b := swellComputeBindings{SwellGrid: g.grid, SwellFrame: g.frame, SwellMesh: m.vbuf}
	g.group, err = r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "ocean.swell", Layout: g.layout, Entries: b.entries()})
	return err
}

// Require a stable cached refraction grid. A moving centre, CPU geometry
// consumers or a device without writable vertex buffers use the host path.
func (o *Ocean) prepareSwell(m *mesh, f OceanFrame) bool {
	g, r, b := m.swell, o.r, &o.refraction
	if !b.ready || (g != nil && g.failed) || f.Water != nil || len(f.Channel) != 0 || !m.storage || !r.dev.Caps().Backend.DesktopCompute() ||
		r.rt.streams[o.mesh] != nil {
		return false
	}
	n := len(b.bends)
	if g == nil {
		size := uint64(n) * swellBytes
		if n < 4096 || size > r.cullLimit() || r.limits.MaxStorageBuffersPerShaderStage < 3 || uint64(n+63)/64 > r.limits.MaxComputeWorkgroupsPerDimension || r.checkWorkgroup("swell", 64, 1) != nil {
			return false
		}
		g = new(swellPass)
		m.swell = g
		if err := g.init(r, m, size); err != nil {
			g.free(r)
			g.failed = true
			return false
		}
	}
	// The fourth grid component is unused by the phase tables. Bake
	// elevations there and keep a matching immutable slice for HeightAt.
	resident := (f.Bed == nil || f.BedRevision != 0) && (f.Waterline == nil || len(f.Hulls) > 0)
	var revision uint64
	if resident && f.Bed != nil {
		revision = f.BedRevision
	}
	if g.field != b.field || g.min != b.min || g.center != b.center || revision != g.revision {
		var samples []float32
		if revision != 0 {
			samples = make([]float32, n)
		}
		data := make([]float32, n*swellBytes/4)
		for j, z := range o.axis {
			for i, x := range o.axis {
				index := j*len(o.axis) + i
				v := data[index*(swellBytes/4):]
				r2 := float64(x*x + z*z)
				v[0], v[1], v[2] = x, z, float32(max(0, 1-r2/110000))
				if samples != nil {
					v[3] = f.Bed(f.Center[0]+x, f.Center[2]+z)
					samples[index] = v[3]
				}
				for l, w := range o.waves {
					a := &b.bends[index][l]
					sn, cs := math.Sincos((float64(x)*w.x + float64(z)*w.z) * w.k)
					k := 4 + 8*l
					if o.shoreBreak {
						v[k+6], v[k+7] = w.packetUV(x, z, a.delay)
					}
					v[k], v[k+1] = float32(sn*a.cos+cs*a.sin), float32(cs*a.cos-sn*a.sin)
					v[k+2], v[k+3] = float32(a.x), float32(a.z)
					v[k+4], v[k+5] = float32(a.k), float32(a.gain*max(0, 1-r2*a.k*a.k/6300))
				}
			}
		}
		g.field = nil
		if err := r.dev.WriteBuffer(g.grid, 0, uploadBytes(data)); err != nil {
			return false
		}
		g.field, g.min, g.center = b.field, b.min, b.center
		g.samples, g.revision = samples, revision
	}
	g.resident = resident
	g.params[0], g.params[1] = float32(n), float32(o.chop)
	for i, w := range o.waves {
		sn, cs := math.Sincos(o.phase(w, f))
		k := 4 * (i + 1)
		g.params[k], g.params[k+1], g.params[k+2] = float32(sn), float32(cs), float32(w.at(f.Calm))
		if o.shoreBreak {
			w.placePacket(f)
			// A positive 23-bit key fits exactly in the spare float lane.
			g.params[k+3] = float32(w.key) + 1
			g.params[k+4*waveCount+2], g.params[k+4*waveCount+3] = w.along, w.across
		}
		k += 4 * waveCount
		g.params[k], g.params[k+1] = float32(w.lagCos), float32(w.lagSin)
	}
	if !o.shoreBreak {
		g.params[7] = 0
	}
	g.params[2], g.params[3] = float32(len(f.Wakes)), 0
	if f.Bed != nil {
		g.params[3] = 1
	}
	k := swellBytes / 4
	copy(g.params[k:], f.Center[:])
	// A negative count denotes a host-supplied contact lane. Zero is
	// resident open water and must overwrite the previous frame's foam.
	g.params[k+3] = -1
	if resident {
		g.params[k+3] = float32(len(f.Hulls))
	}
	k += 4
	for _, w := range f.Wakes {
		copy(g.params[k:], w.Position[:])
		copy(g.params[k+2:], w.Velocity[:])
		g.params[k+4], g.params[k+5], g.params[k+6], g.params[k+7] = w.Radius, w.Age, w.Velocity.Len(), w.Amplitude
		g.params[k+8] = wakeExtent(w)
		k += 12
	}
	if resident {
		for i := range f.Hulls {
			h := &f.Hulls[i]
			copy(g.params[k:], h.Center[:])
			copy(g.params[k+2:], h.Along[:])
			g.params[k+4], g.params[k+5], g.params[k+6], g.params[k+7] = h.HalfLength, h.DistanceScale, h.HalfBeam, h.Clip
			copy(g.params[k+8:], h.Stern[:])
			copy(g.params[k+12:], h.Bow[:])
			k += 16
		}
	}
	return r.dev.WriteBuffer(g.frame, 0, uploadBytes(g.params[:k])) == nil
}

func (g *swellPass) encode(cmd *gfx.CommandList) {
	cmd.BeginCompute()
	cmd.SetPipeline(g.pipe)
	cmd.SetBindGroup(groupSwellCompute, g.group)
	cmd.Dispatch((uint32(g.params[0])+63)/64, 1, 1)
	cmd.EndPass()
}
func (g *swellPass) dispatch(r *Renderer) error {
	g.cmd.Reset()
	g.encode(&g.cmd)
	idx, err := r.dev.Submit(&g.cmd)
	if err == nil {
		r.last = idx
	}
	return err
}

func (o *Ocean) phase(w swell, f OceanFrame) float64 {
	c := f.Center
	return math.Remainder(((float64(c[0])+f.Origin[0])*w.x+(float64(c[2])+f.Origin[1])*w.z)*w.k+w.phase-f.Seconds*w.speed, math.Pi*2)
}

func (w swell) at(calm float32) float64 {
	return w.height * (1 - float64(calm)*min(.85, max(0, (w.k-.38)*1.25)))
}

// Snapshot only the host inputs needed for exact floating point queries.
// This keeps HeightAt independent of the GPU queue and the caller's slices.
type swellSurface struct {
	field    *WaveRefraction
	bends    [][waveCount]waveBend
	columns  [][waveCount]wavePhase
	waves    [waveCount]swell
	wakes    []Wake
	center   mgl32.Vec3
	bed      bool
	samples  []float32
	resident bool
	hulls    waterlineHulls
}

func (h *swellSurface) bedAt(index int, data []byte) float32 {
	if h.samples != nil {
		return h.samples[index]
	}
	return readStreamFloat(data[24:])
}

func (h *swellSurface) set(o *Ocean, f OceanFrame) {
	h.samples, h.hulls, h.resident = nil, h.hulls[:0], false
	h.center, h.bed, h.field = f.Center, f.Bed != nil, f.Refraction
	h.wakes = append(h.wakes[:0], f.Wakes...)
	h.columns = append(h.columns[:0], o.columns...)
	h.bends, h.waves = o.refraction.bends, o.waves
	for i, w := range o.waves {
		h.waves[i].height = w.at(f.Calm)
		if o.shoreBreak {
			h.waves[i].placePacket(f)
		}
	}
}

// The bed and hull are arbitrary Go functions. Only vertices within
// reach of a hull require the horizontal shift before the GPU pass.
func (o *Ocean) swellInputs(f OceanFrame) {
	h := &o.pending
	h.set(o, f)
	// In sufficiently deep water the horizontal displacement is full
	// strength even in the deepest possible wake trough.
	deep := f.Center[1] - 2
	for _, w := range f.Wakes {
		deep -= mgl32.Abs(w.Amplitude)
	}
	k := 0
	for _, z := range o.axis {
		for _, x := range o.axis {
			px, pz := f.Center[0]+x, f.Center[2]+z
			bed, edge := float32(0), float32(3)
			if f.Bed != nil {
				bed = f.Bed(px, pz)
			}
			if f.Waterline != nil && (o.shiftBound >= .999 || f.Waterline(px, pz) <= math.MaxFloat32) {
				d := h.displacement(o, k/meshVertexStride, bed, !h.bed || bed < deep)
				edge = min(edge, max(-3, f.Waterline(px+d[0], pz+d[2])))
			}
			putFloats(o.scratch[k+24:], []float32{bed})
			putFloats(o.scratch[k+44:], []float32{edge})
			k += meshVertexStride
		}
	}
}

func (h *swellSurface) displacement(o *Ocean, index int, bed float32, horizontalOnly bool) mgl32.Vec3 {
	i, j := index%len(o.axis), index/len(o.axis)
	x, z := o.axis[i], o.axis[j]
	level := h.center[1]
	if !horizontalOnly && len(h.wakes) != 0 {
		f := OceanFrame{Center: h.center, Wakes: h.wakes}
		level = f.Surface(h.center[0]+x, h.center[2]+z)
	}
	depth := float32(60)
	if h.bed {
		depth = level - bed
	}
	r2 := float64(x*x + z*z)
	amount, sharp := o.shoreProfile(depth)
	amount *= max(0, 1-r2/110000)
	var dx, y, dz float64
	for l, w := range h.waves {
		a, v := h.columns[i][l], &h.bends[index][l]
		sn, cs := o.rowPhases[j][l].sin, o.rowPhases[j][l].cos
		s, c := a.sin*cs+a.cos*sn, a.cos*cs-a.sin*sn
		s, c = s*v.cos+c*v.sin, c*v.cos-s*v.sin
		amp := 1.0
		if o.shoreBreak {
			s, c, amp = w.packet(x, z, v.delay, s, c)
		}
		height := w.height * (v.gain * amp) * amount * max(0, 1-r2*v.k*v.k/6300)
		dx += v.x * height * c * o.chop
		dz += v.z * height * c * o.chop
		shape, _ := shoreShape(s, c, sharp)
		y += height * shape
	}
	if !horizontalOnly && y < 0 && depth < 12 {
		q := y / o.troughLimit(depth)
		y *= 1 / math.Sqrt(1+q*q)
	}
	return mgl32.Vec3{float32(dx), float32(y + float64(level-h.center[1])), float32(dz)}
}

// A portable GI fallback can request a full host mesh even if the
// original render plan used GPU positions. Reuse the published samples.
func (o *Ocean) restoreSwell() {
	host := *o
	host.scratch = o.data
	host.columns = o.surface.columns
	host.waves = o.surface.waves
	host.refraction.bends = o.surface.bends
	host.refraction.ready = true
	f := OceanFrame{Center: o.center, Refraction: o.surface.field, Wakes: o.surface.wakes}
	if len(o.surface.hulls) > 0 {
		f.Waterline = o.surface.hulls.edge
	}
	host.fillRows(f, 0, len(host.axis), true)
	o.surface.bends = nil
}
