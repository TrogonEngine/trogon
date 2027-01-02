package render

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// OceanConfig controls the camera-centred ocean mesh. Grid is the number
// of intervals along each axis, rounded up to even. Defaults are 128
// intervals, a 2500 metre radius and wave amplitude 1.
type OceanConfig struct {
	// ShoreBreak selects short coastal swells, crest sharpening and clear
	// water over a shallow bed. Applies to camera-centred swell grids.
	ShoreBreak bool
	// ShoreSeed changes the coastal spectrum and traveling wave packets.
	// Supply the same seed for reproducible captures and replay.
	ShoreSeed uint64
	// Workers allows concurrent evaluation of independent rows. Values
	// above one require thread-safe Bed and Waterline callbacks. All GPU
	// operations run on the calling thread.
	Workers int
	// ReflectionSize enables planar reflections of instances marked ReflectInWater.
	// Width in pixels, 64 to 4096. Zero keeps the sky-only reflection.
	ReflectionSize uint32
	RayTracing     bool // include the moving wave surface in ray queries
	// CellSize selects a uniformly spaced local mesh, in metres, instead
	// of the camera-centred ocean. Leave Radius zero. Amplitude zero
	// keeps its vertices on the simulated surface without wind swell.
	CellSize                     float32
	Grid                         int
	Radius, Amplitude, WindAngle float32 // wind angle in radians in XZ
	// Sea replaces the eight swells with a whole spectrum of waves, computed
	// on the GPU, that follows a wind speed and fetch. Amplitude scales its
	// waves and WindAngle turns them. It needs Vulkan, DX12 or Metal:
	// elsewhere NewOcean returns gfx.ErrUnsupported.
	Sea *SeaConfig
}

// OceanFrame positions the surface in packet space. Origin is the absolute
// XZ coordinate of the packet origin, keeping swells stable across rebases.
// Bed returns terrain Y at packet coordinates x,z. Nil means deep water.
type OceanFrame struct {
	// Refraction bends the eight swells over a baked depth field.
	Refraction *WaveRefraction
	// Water uses simulated bed and surface samples inside a local patch.
	// Hold it immutable through Append, including worker reads.
	Water *Catchment
	// Impacts are one-shot visual disturbances on an enabled ripple patch.
	Impacts []WaterImpact
	// Calm attenuates locally wind-driven waves and capillary detail from
	// zero (normal wind) to one (sheltered). Swell and wakes keep their phase.
	Calm    float32
	Channel []WaterNode
	Wakes   []Wake
	Center  mgl32.Vec3
	Origin  [2]float64
	Seconds float64
	Bed     func(x, z float32) float32
	// Waterline is the signed distance in metres to a hull or piling,
	// positive on the water side. Unlike Bed it does not attenuate the
	// swell or change the height sampled by a floating object.
	// Returning +Inf certifies that the distance is at least three
	// throughout a one-metre neighbourhood, allowing GPU displacement.
	Waterline func(x, z float32) float32
	// BedRevision permits caching Bed samples at a fixed grid position.
	// Change it whenever Bed changes. Zero preserves per-frame sampling.
	BedRevision uint64
	// Hulls replaces Waterline for up to eight moving hulls. With a
	// stable refracted grid and static bed, compute evaluates contact
	// directly on displaced vertices. Append copies any retained inputs.
	Hulls []WaterlineHull
}

const waveCount = 8

type wavePhase struct{ sin, cos float64 }
type swell struct {
	x, z, k, speed, height, phase, lagSin, lagCos float64
	shorePacket
}

// Ocean owns a reusable raster mesh and material. Update it once per frame
// on the render thread, before Render. RayTracing opts into refitting the wave mesh.
type Ocean struct {
	workers          int
	r                *Renderer
	mesh             gfx.MeshID
	mat              gfx.MaterialID
	detail           gfx.TextureID
	wind             [2]float64
	chop             float64
	axis             []float32
	center           mgl32.Vec3
	uploaded         bool
	data, scratch    []byte
	live             liveGeometry
	waves            [waveCount]swell
	columns          [][waveCount]wavePhase
	rowPhases        [][waveCount]wavePhase
	refraction       refractionGrid
	surface, pending swellSurface
	points           *swellPoints
	gpuSwell         bool
	shoreBreak       bool
	shoreSeed        uint64
	shiftBound       float32

	sea     *oceanSea  // nil without OceanConfig.Sea
	place   [2]float64 // absolute centre of the last Append
	seconds float64
	calm    float32
}

const oceanShader = "trogon.ocean"

func (r *Renderer) NewOcean(cfg OceanConfig) (*Ocean, error) {
	if r.closed {
		return nil, gfx.ErrClosed
	}
	if cfg.Grid == 0 {
		cfg.Grid = 128
	}
	if cfg.CellSize != 0 && (!(cfg.CellSize >= .1 && cfg.CellSize <= 1000) || cfg.Radius != 0) {
		return nil, fmt.Errorf("render: local water needs CellSize in [0.1,1000] and no Radius")
	}
	if cfg.Radius == 0 {
		cfg.Radius = 2500
	}
	if cfg.Amplitude == 0 && (cfg.CellSize == 0 || cfg.Sea != nil) {
		cfg.Amplitude = 1
	}
	if cfg.ReflectionSize != 0 && (cfg.ReflectionSize < 64 || cfg.ReflectionSize > 4096) {
		return nil, fmt.Errorf("render: invalid ocean reflection size")
	}
	if cfg.Grid < 16 || cfg.Grid > 512 || !(cfg.Radius >= 64 && cfg.Radius <= 100000 && cfg.Amplitude >= 0 && cfg.Amplitude <= 10 && math.Abs(float64(cfg.WindAngle)) < 1e6) {
		return nil, fmt.Errorf("render: invalid ocean grid or wave parameters")
	}
	if !r.oceanRegistered {
		source, ok := builtinFile("ocean.wgsl")
		if !ok {
			return nil, fmt.Errorf("render: missing ocean shader")
		}
		if err := r.RegisterShader(r.MaterialProgram(oceanShader, source, "MIRROR_RECEIVER")); err != nil {
			return nil, err
		}
		r.oceanRegistered = true
	}
	var sea *Sea
	if cfg.Sea != nil {
		var err error
		if sea, err = newSea(*cfg.Sea, cfg.WindAngle, cfg.Amplitude); err != nil {
			return nil, err
		}
	}
	n := (cfg.Grid + 1) / 2
	width := n*2 + 1
	o := &Ocean{r: r, workers: max(1, min(cfg.Workers, runtime.GOMAXPROCS(0), width/8)), axis: make([]float32, width), columns: make([][waveCount]wavePhase, width), data: make([]byte, width*width*meshVertexStride)}
	o.wind = [2]float64{math.Cos(float64(cfg.WindAngle)), math.Sin(float64(cfg.WindAngle))}
	// Cap the sum of horizontal steepness to keep even storm settings
	// from folding the surface over itself.
	var steepness float64
	type bandSpec struct{ length, angle, height, phase float64 }
	bands := [waveCount]bandSpec{
		{37, .16, .61, 1.42}, {22, -.27, .46, -.52}, {14, .04, .32, 1.67},
		{11, .78, .145, 3.7}, {8.4, -.48, .161, .62}, {6.1, .28, .10, 2.81},
		{4.3, -1.04, .062, 4.11}, {3.1, .57, .039, 1.5},
	}
	o.shoreBreak = cfg.ShoreBreak && sea == nil && cfg.CellSize == 0
	if o.shoreBreak {
		o.shoreSeed = cfg.ShoreSeed
		// Directional carriers for independently traveling wave packets.
		bands = [waveCount]bandSpec{
			{25.4, .14, .50, 1.42}, {18.1, .31, .431, -.52}, {13.8, -.24, .318, 1.67},
			{10.6, .59, .238, 3.7}, {8.9, .18, .187, .62}, {6.58, -.55, .151, 2.81},
			{5.27, .81, .108, 4.11}, {4.05, -.13, .078, 1.5},
		}
	}
	for j, band := range bands {
		key := packetHash(uint32(cfg.ShoreSeed) ^ packetHash(uint32(cfg.ShoreSeed>>32)) ^ uint32(j+1)*0x9e3779b9)
		if o.shoreBreak && cfg.ShoreSeed != 0 {
			unit := func(i uint32) float64 { return float64(packetHash(key+i)) / 4294967296 }
			band.angle += (unit(1) - .5) * .24
			band.length *= .92 + .16*unit(2)
			band.phase += 2 * math.Pi * unit(3)
		}
		a := float64(cfg.WindAngle) + band.angle
		k := 2 * math.Pi / band.length
		speed := math.Sqrt(9.81 * k)
		h := float64(cfg.Amplitude) * band.height
		ls, lc := math.Sincos(.58 * speed)
		o.waves[j] = swell{math.Cos(a), math.Sin(a), k, speed, h, band.phase, ls, lc, shorePacket{key: key & 0x7fffff}}
		steepness += k * h
	}
	if sea != nil {
		o.waves = [waveCount]swell{}
	} else if steepness > 0 {
		if o.shoreBreak {
			steepness *= packetBound * 1.22
		}
		o.chop = min(1.15, .93/steepness)
	}
	for _, w := range o.waves {
		o.shiftBound += float32(w.height * o.chop)
	}
	if o.shoreBreak {
		o.shiftBound *= packetBound * 1.22 * 1.88
	}
	// Power spacing concentrates samples around the camera. Keep the same
	// topology, buffer capacity and draw call throughout the flight.
	for i := range o.axis {
		if cfg.CellSize > 0 {
			o.axis[i] = float32(i-n) * cfg.CellSize
			continue
		}
		x := float64(i-n) / float64(n)
		o.axis[i] = float32(x * (44 + .17*(float64(cfg.Radius)-44)*math.Pow(x, 6) + .83*(float64(cfg.Radius)-44)*math.Pow(x, 30)))
	}
	// Unlike the column phase the local Z term never depends on time.
	o.rowPhases = make([][waveCount]wavePhase, width)
	for j, z := range o.axis {
		for i, w := range o.waves {
			a := &o.rowPhases[j][i]
			a.sin, a.cos = math.Sincos(float64(z) * w.z * w.k)
		}
	}
	m := gfx.MeshData{Label: "ocean", Format: gfx.MeshPosNormalUVTangent, Vertices: make([]float32, width*width*12), Indices: make([]uint32, 0, 24*n*n)}
	for j, z := range o.axis {
		for i, x := range o.axis {
			k := j*width + i
			m.Vertices[k*12], m.Vertices[k*12+1], m.Vertices[k*12+2], m.Vertices[k*12+4] = x, 0, z, 1
			if i > 0 && j > 0 {
				a, b := uint32(k-width-1), uint32(k)
				m.Indices = append(m.Indices, a, b-1, b, a, b, a+1)
			}
		}
	}
	var err error
	o.mesh, err = r.createMesh(&m, false)
	if err != nil {
		return nil, err
	}
	if cfg.RayTracing && r.builtins && !r.cfg.DisableRayTracing {
		r.rt.registerStream(o.mesh, &m, &o.live, r)
	}
	o.detail, err = r.UploadTexture(oceanDetail())
	if err != nil {
		return nil, errors.Join(err, r.DestroyMesh(o.mesh))
	}
	var mirror *oceanMirror
	var target gfx.TextureID
	var planar float32
	if cfg.ReflectionSize > 0 {
		mirror, err = r.newOceanMirror(cfg.ReflectionSize)
		if err != nil {
			return nil, errors.Join(err, r.DestroyMesh(o.mesh), r.DestroyTexture(o.detail))
		}
		target, planar = mirror.color, mirrorScale
	}
	program, features := oceanShader, []string(nil)
	if sea != nil {
		msh, _ := r.meshes.Get(meshHandle(o.mesh))
		rim := o.axis[width-1]
		if cfg.CellSize > 0 {
			rim = math.MaxFloat32 // it meets a shore there, not the sky
		}
		if o.sea, err = r.newOceanSea(sea, msh, width, rim); err != nil {
			if mirror != nil {
				mirror.free(r)
			}
			return nil, errors.Join(err, r.DestroyMesh(o.mesh), r.DestroyTexture(o.detail))
		}
		msh.sea = o.sea
		program, features = seaShader, []string{"TROGON_SEA"}
	}
	// Ocean packs wind, wave amplitude and the planar projection scale
	// in the four base-colour channels of its custom material.
	// Shallow swells transmit the real bed in the forward blend pass.
	// Spectral seas and local simulation patches retain their own shading.
	alpha := gfx.AlphaOpaque
	if o.shoreBreak {
		alpha = gfx.AlphaBlend
	}
	o.mat, err = r.CreateMaterial(&gfx.MaterialDesc{
		Alpha:  alpha,
		Shader: program, Features: features, Label: "ocean", NoCastShadows: true,
		Textures: gfx.MaterialTextures{Normal: o.detail, BaseColor: target},
		Params:   gfx.MaterialParams{BaseColor: mgl32.Vec4{float32(o.wind[0]), float32(o.wind[1]), min(cfg.Amplitude, 2), planar}, Roughness: 1},
	})
	if err != nil {
		if mirror != nil {
			mirror.free(r)
		}
		return nil, errors.Join(err, r.DestroyMesh(o.mesh), r.DestroyTexture(o.detail))
	}
	mat, _ := r.material(o.mat)
	mat.mirror = mirror
	if r.canTileMirror(mat) {
		r.cache.Request(mirrorReceiverKey())
	}
	if o.sea != nil {
		mat.extra = o.sea.surfaceGroup
	}
	return o, nil
}

func (o *Ocean) Append(p *gfx.FramePacket, f OceanFrame) error {
	if o.r == nil || o.r.closed {
		return gfx.ErrClosed
	}
	m, ok := o.r.meshes.Get(meshHandle(o.mesh))
	if !ok {
		return gfx.ErrInvalidHandle
	}
	if err := f.validate(); err != nil {
		return err
	}
	if len(f.Hulls) > 0 {
		if f.Waterline != nil || len(f.Hulls) > maxSwellHulls {
			return errors.New("render: use either Waterline or up to eight hulls")
		}
		for i := range f.Hulls {
			if !f.Hulls[i].valid() {
				return fmt.Errorf("render: invalid waterline hull %d", i)
			}
		}
		f.Waterline = waterlineHulls(f.Hulls).edge
	}
	if b := f.Refraction; b != nil && (o.sea != nil || b.wind != o.wind || b.shoreBreak != o.shoreBreak || b.shoreSeed != o.shoreSeed || b.n < 2 || !finite(b.Min[:]...)) {
		return errors.New("render: incompatible swell refraction field")
	}
	if err := m.ripples.validate(f); err != nil {
		return err
	}
	c := f.Center
	if mat, ok := o.r.material(o.mat); ok && mat.mirror != nil {
		if err := mat.mirror.levels(o.r, mat, f, p.Views); err != nil {
			return err
		}
	}
	// Separate wave phase into X and Z components. The grid needs
	// only two sin/cos evaluations per axis sample per wave.
	for i, w := range o.waves {
		if o.sea != nil {
			break
		}
		phase := o.phase(w, f)
		for col, x := range o.axis {
			a := &o.columns[col][i]
			a.sin, a.cos = math.Sincos(float64(x)*w.x*w.k + phase)
		}
	}
	place, seconds, calm := o.place, o.seconds, o.calm
	o.place, o.seconds, o.calm = [2]float64{float64(c[0]) + f.Origin[0], float64(c[2]) + f.Origin[1]}, f.Seconds, f.Calm
	uploaded := false
	defer func() {
		if !uploaded {
			o.place, o.seconds, o.calm = place, seconds, calm // still the surface that HeightAt reads
		}
	}()
	// Preserve the last successful upload for readers if the next write
	// fails. A raster-only surface needs no separate published copy.
	if o.scratch == nil {
		o.scratch = o.data
		if o.r.autoGI.src.Meshes != nil || o.r.rt.streams[o.mesh] != nil {
			o.scratch = make([]byte, len(o.data))
		}
	}
	// If a new placement replaces an unpublished one, the last
	// successful GPU surface can still own the previous backing array.
	if len(o.surface.bends) != 0 && !o.refraction.ready && cap(o.refraction.bends) > 0 {
		o.refraction.bends = nil
	}
	o.refraction.prepare(f, len(o.axis))
	o.gpuSwell = o.prepareSwell(m, f)
	if o.gpuSwell && &o.scratch[0] == &o.data[0] {
		o.scratch = make([]byte, len(o.data))
	}
	resident := o.gpuSwell && m.swell.resident
	if resident {
		o.pending.set(o, f)
		o.pending.samples = m.swell.samples
		o.pending.resident = true
		o.pending.hulls = append(o.pending.hulls, f.Hulls...)
	} else if o.gpuSwell {
		o.swellInputs(f)
	} else if o.workers <= 1 {
		o.rows(f, 0, len(o.axis))
	} else {
		var group sync.WaitGroup
		for n := 1; n < o.workers; n++ {
			group.Go(func() { o.rows(f, n*len(o.axis)/o.workers, (n+1)*len(o.axis)/o.workers) })
		}
		o.rows(f, 0, len(o.axis)/o.workers)
		group.Wait()
	}
	o.refraction.ready = len(o.refraction.bends) > 0
	if !resident {
		if err := o.r.dev.WriteBuffer(m.vbuf, 0, o.scratch); err != nil {
			return err
		}
	}
	if o.sea != nil {
		if err := o.sea.raise(o.r, f, uint32(len(o.axis)*len(o.axis))); err != nil {
			return err
		}
		o.sea.host(o)
	}
	var pass *swellPass
	if o.gpuSwell {
		pass = m.swell
	}
	if m.ripples != nil {
		if err := m.ripples.advance(o.r, f, pass); err != nil {
			return err
		}
	} else if pass != nil {
		if err := pass.dispatch(o.r); err != nil {
			return err
		}
	}
	o.data, o.scratch = o.scratch, o.data
	o.center, o.uploaded, uploaded = c, true, true
	o.live.ocean = nil
	if o.gpuSwell {
		o.live.ocean = o
		o.surface, o.pending = o.pending, o.surface
		o.resetPoints()
	} else {
		o.surface.bends = nil
	}
	o.live.data = o.data
	o.live.publish(o.r, o.mesh, m.vbuf, true)
	// Project the absolute centre in double precision. The detail layers
	// repeat every 256 metres and seconds, keeping fragment UVs small.
	cx, cz := float64(c[0])+f.Origin[0], float64(c[2])+f.Origin[1]
	wrap := func(v float64) float32 { return float32(math.Remainder(v, 256)) }
	color := mgl32.Vec4{wrap(cx*o.wind[0] + cz*o.wind[1]), wrap(cz*o.wind[0] - cx*o.wind[1]), wrap(f.Seconds), 1 - .76*f.Calm}
	p.Instances = append(p.Instances, gfx.Instance{Mesh: o.mesh, Material: o.mat, Transform: mgl32.Translate3D(c[0], c[1], c[2]), Color: color})
	return nil
}

// Keep the five water samples for a normal together. An impact affects
// a ring, a moving hull affects a wedge with a finite length. The sum of
// the wedge length and half-width bounds either axis for every heading.
const surfaceStep = .05

func wakeExtent(w Wake) float32 {
	reach := 1.4 * w.Age
	if speed := w.Velocity.Len(); speed > .1 {
		reach = 1.35 * (speed*w.Age + 2*w.Radius)
	}
	return reach + 4*w.Radius + surfaceStep
}

type wakeRow struct {
	items       [maxWakes]Wake
	count       int
	left, right float32
}

func (row *wakeRow) selectWakes(wakes []Wake, extents *[maxWakes]float32, z float32) {
	row.count, row.left, row.right = 0, math.MaxFloat32, -math.MaxFloat32
	for i, w := range wakes {
		r := extents[i]
		if mgl32.Abs(w.Position[1]-z) > r || w.Amplitude == 0 {
			continue
		}
		row.left = min(row.left, w.Position[0]-r)
		row.right = max(row.right, w.Position[0]+r)
		row.items[row.count] = w
		row.count++
	}
}

// Preserve enough energy for run-up. Shoaling steepens each crest
// through its second harmonic before the swash dissipates on dry land.
// This profile is shared with buoyancy and mirrored in swell_compute.
func (o *Ocean) shoreProfile(depth float32) (float64, float64) {
	if !o.shoreBreak {
		return float64(min(1, max(.025, .14+depth*.53))), 0
	}
	smooth := func(v float32) float32 { v = max(0, min(1, v)); return v * v * (3 - 2*v) }
	u := smooth((depth + .17) / .17)
	// The incoming swell builds over the outer bar, then loses energy in the surf.
	amount := u * (.422 + .798*smooth(depth/.39) - .22*smooth((depth-.39)/.88))
	return float64(amount), float64(.175 * (1 - smooth(depth/1.68)))
}

func (o *Ocean) rows(f OceanFrame, start, end int) {
	o.fillRows(f, start, end, false)
}
func (o *Ocean) fillRows(f OceanFrame, start, end int, restore bool) {
	c := f.Center
	k := start * len(o.axis) * meshVertexStride
	// Workers keep private scratch. Preserve input order where wakes
	// overlap so floating-point results are independent of worker count.
	var extents [maxWakes]float32
	for i, w := range f.Wakes {
		extents[i] = wakeExtent(w)
	}
	var active wakeRow
	var transient [waveCount]waveBend
	local := f
	waves := o.waves
	for i := range waves {
		if o.shoreBreak && !restore {
			waves[i].placePacket(f)
		}
		waves[i].height = waves[i].at(f.Calm)
	}
	for j, z := range o.axis[start:end] {
		active.selectWakes(f.Wakes, &extents, c[2]+z)
		row := &o.rowPhases[start+j]
		for col, x := range o.axis {
			px, pz := c[0]+x, c[2]+z
			level, churn := c[1], float32(0)
			local.Wakes = nil
			if px >= active.left && px <= active.right {
				local.Wakes = active.items[:active.count]
			}
			if local.Water != nil || len(local.Wakes)+len(local.Channel) > 0 {
				level, churn = local.surface(px, pz)
			}
			depth := float32(60)
			if restore && o.surface.bed {
				depth = level - o.surface.bedAt(k/meshVertexStride, o.data[k:])
			}
			if f.Bed != nil {
				depth = level - f.Bed(px, pz)
			}
			if f.Water != nil {
				if top, d, _, ok := f.Water.Sample(px, pz); ok {
					depth = level - top + d
				}
			}
			var y, dx, dz, sx, sz, xx, zz, xz, trail float64
			r2 := float64(x*x + z*z)
			amount, sharp := o.shoreProfile(depth)
			amount *= max(0, 1-r2/110000)
			if amount > 0 && o.sea == nil {
				var bends *[waveCount]waveBend
				if f.Refraction != nil {
					bends = &transient
					if len(o.refraction.bends) != 0 {
						bends = &o.refraction.bends[k/meshVertexStride]
					}
					if !o.refraction.ready {
						f.Refraction.bendsAt(px, pz, &waves, bends)
					}
				}
				for i := range waves {
					w := &waves[i]
					a, b := o.columns[col][i], row[i]
					s, co := a.sin*b.cos+a.cos*b.sin, a.cos*b.cos-a.sin*b.sin
					wx, wz, wk := w.x, w.z, w.k
					gain, delay := 1.0, 0.0
					if bends != nil {
						v := &bends[i]
						s, co = s*v.cos+co*v.sin, co*v.cos-s*v.sin
						wx, wz, wk = v.x, v.z, v.k
						gain, delay = v.gain, v.delay
					}
					if o.shoreBreak {
						var amp float64
						s, co, amp = w.packet(x, z, delay, s, co)
						gain *= amp
					}
					h := w.height * gain * amount * max(0, 1-r2*wk*wk/6300)
					shape, derivative := shoreShape(s, co, sharp)
					y += h * shape
					dx += wx * h * co * o.chop
					dz += wz * h * co * o.chop
					grad := h * wk
					sx += wx * grad * derivative
					sz += wz * grad * derivative
					compression := grad * s * o.chop
					xx += compression * wx * wx
					zz += compression * wz * wz
					xz += compression * wx * wz
					trail += grad * (s*w.lagCos + co*w.lagSin) * o.chop
				}
			}
			// Compress troughs smoothly in shallow water. Keep the
			// derivative with the height so the normal flattens too.
			if y < 0 && depth < 12 {
				limit := o.troughLimit(depth)
				q := y / limit
				factor := 1 / math.Sqrt(1+q*q)
				y *= factor
				sx *= factor * factor * factor
				sz *= factor * factor * factor
			}
			if local.Water != nil || len(local.Wakes)+len(local.Channel) > 0 {
				y += float64(level - c[1])
				sx += float64((local.Surface(px+surfaceStep, pz) - local.Surface(px-surfaceStep, pz)) / (2 * surfaceStep))
				sz += float64((local.Surface(px, pz+surfaceStep) - local.Surface(px, pz-surfaceStep)) / (2 * surfaceStep))
				depth -= level - c[1]
				// Combine independent wakes by energy, then limit the
				// contribution so overlapping pulses leave gaps in the foam.
				trail += min(.31, 2.4*math.Sqrt(float64(churn)))
			}
			// Cross the displaced surface tangents. Their XZ determinant
			// measures local compression, including intersecting crests.
			det := (1-xx)*(1-zz) - xz*xz
			nx, nz := -(1-zz)*sx-xz*sz, -(1-xx)*sz-xz*sx
			// Evaluate contact after horizontal displacement so the wash
			// stays against the hull as individual wave crests pass it.
			edge := float32(3)
			if restore && !o.surface.resident {
				edge = readStreamFloat(o.data[k+44:])
			}
			if f.Waterline != nil {
				if o.sea != nil {
					// Vertices far from the hull keep the open sea's value.
					if e := f.Waterline(px, pz); e > 3+2*float32(o.sea.height) {
						dx, dz = 0, 0
					} else {
						d := o.sea.shift(o, x, z, depth+level-c[1])
						dx, dz = float64(d[0]), float64(d[2])
					}
				}
				edge = min(edge, max(-3, f.Waterline(px+float32(dx), pz+float32(dz))))
				if o.sea != nil {
					dx, dz = 0, 0 // the GPU moves the vertex
				}
			}
			v := [12]float32{x + float32(dx), float32(y), z + float32(dz), float32(nx), float32(det), float32(nz), depth, level - c[1], float32(trail), x, z, edge}
			putFloats(o.scratch[k:], v[:])
			k += meshVertexStride
		}
	}
}

// Nearby hull probes revisit the same displaced corners. Keep a bounded
// table for the published GPU surface only. A collision replaces a point,
// never the identity check. Append owns publication exclusively.
type swellPoints struct {
	mu   sync.Mutex
	keys [2048]int // vertex index + 1, zero is empty
	xyz  [2048]mgl32.Vec3
}

func (o *Ocean) resetPoints() {
	if o.points == nil {
		o.points = new(swellPoints)
	} else {
		clear(o.points.keys[:])
	}
}

// HeightAt samples the last CPU ocean in packet space. Floating objects
// follow shoaling, channels and wakes. Optional GPU ripple detail is visual.
// Returns false outside the mesh or before the first Append. A wind sea
// answers from the CPU's copy of its waves without those shorter than a metre.
func (o *Ocean) HeightAt(x, z float32) (float32, bool) {
	if !o.uploaded || o.r == nil || o.r.closed {
		return 0, false
	}
	x, z = x-o.center[0], z-o.center[2]
	if o.sea != nil {
		y, ok := o.seaHeight(x, z)
		return o.center[1] + y, ok
	}
	// Horizontal displacement is bounded by the sum of wave amplitudes.
	bound := o.shiftBound
	cells := func(p float32) (int, int) {
		lo, _ := slices.BinarySearch(o.axis, p-bound)
		hi, exact := slices.BinarySearch(o.axis, p+bound)
		if exact {
			hi++
		}
		return max(0, lo-1), min(len(o.axis)-1, hi)
	}
	w := len(o.axis)
	// Readers may sample the same frame concurrently. A busy cache
	// simply leaves the caller on the independent evaluation path.
	points := o.points
	if points != nil && points.mu.TryLock() {
		defer points.mu.Unlock()
	} else {
		points = nil
	}
	point := func(i int) mgl32.Vec3 {
		data := o.data[i*meshVertexStride:]
		if len(o.surface.bends) == 0 {
			return readStreamVec(data)
		}
		slot := i & (len(points.keys) - 1)
		if points != nil && points.keys[slot] == i+1 {
			return points.xyz[slot]
		}
		d := o.surface.displacement(o, i, o.surface.bedAt(i, data), false)
		pos := mgl32.Vec3{o.axis[i%w] + d[0], d[1], o.axis[i/w] + d[2]}
		if points != nil {
			points.keys[slot], points.xyz[slot] = i+1, pos
		}
		return pos
	}
	triangle := func(a, b, c mgl32.Vec3) (float32, bool) {
		ab, ac := b.Sub(a), c.Sub(a)
		px, pz := x-a[0], z-a[2]
		det := ab[2]*ac[0] - ab[0]*ac[2]
		u, v := pz*ac[0]-px*ac[2], px*ab[2]-pz*ab[0]
		if !(det > 0 && u >= 0 && v >= 0 && u+v <= det) {
			return 0, false
		}
		return o.center[1] + a[1] + (u*ab[1]+v*ac[1])/det, true
	}
	x0, x1 := cells(x)
	z0, z1 := cells(z)
	for j := z0; j < z1; j++ {
		for i := x0; i < x1; i++ {
			k := j*w + i
			a, c := point(k), point(k+w+1)
			if y, ok := triangle(a, point(k+w), c); ok {
				return y, true
			}
			if y, ok := triangle(a, c, point(k+1)); ok {
				return y, true
			}
		}
	}
	return 0, false
}

func (o *Ocean) Close() error {
	if o.r == nil || o.r.closed {
		return nil
	}
	r := o.r
	o.r = nil
	o.refraction = refractionGrid{}
	o.surface, o.pending = swellSurface{}, swellSurface{}
	o.points = nil
	return errors.Join(r.DestroyMesh(o.mesh), r.DestroyMaterial(o.mat), r.DestroyTexture(o.detail))
}
