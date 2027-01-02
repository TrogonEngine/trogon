package render

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/lighting/dynamicgi"
)

// GIConfig controls automatic probe updates in Render. Quality selects the
// grid density. Zero settings use 64 rays, 3 hits, 32 sweeps and 32 probes/frame.
type GIConfig struct {
	Enabled                    bool
	Quality                    string
	Rays, Bounces, ProbeBudget int
	Specular                   bool
	// Sweeps sets visits per probe for a settled scene, from 1 to 32.
	// Even counts complete pairs of complementary ray sets.
	Sweeps int
	// DisableSky excludes environment light from escaped probe paths.
	DisableSky bool
	// AutoProxies simplifies dense rigid meshes and wind cutouts for bounce light
	// when a frame does not already supply an authored proxy model.
	AutoProxies bool
	// BurstProbeBudget temporarily raises the probe budget for a sweep
	// after a major lighting change. Zero keeps the usual fixed budget.
	BurstProbeBudget int
	// ProxyBatchFrames combines the regular budgets for up to four frames
	// of authored, rigid GI proxies. Zero or one schedules every frame.
	// New volumes and lighting bursts always submit immediately.
	ProxyBatchFrames int
	// Cascades includes the near grid and up to three wider outdoor grids.
	// Zero uses just the near grid. Authored room bounds take precedence.
	Cascades int
	// RefineWalls inserts a denser grid around the nearest thin partition.
	RefineWalls bool
	// AdaptiveRays trades samples between noisy and quiet neighbours in the queue.
	AdaptiveRays bool
	// Quadratic keeps five extra directional coefficients per channel.
	Quadratic bool
	// Media includes fog and cloud transport in indirect light.
	Media bool
	// SelectiveUpdates skips untouched probes after settled material edits.
	SelectiveUpdates bool
}

func (c GIConfig) normalized() (GIConfig, error) {
	if c.Quality == "" {
		c.Quality = "medium"
	}
	switch c.Quality {
	case "low", "medium", "high":
	default:
		return c, fmt.Errorf("render: invalid GI quality %q", c.Quality)
	}
	if c.Cascades < 0 || c.Cascades > 4 {
		return c, fmt.Errorf("render: GI requires 0–4 cascades")
	}
	if c.Rays == 0 {
		c.Rays = 64
	}
	if c.Bounces == 0 {
		c.Bounces = 3
	}
	if c.Sweeps == 0 {
		c.Sweeps = dynamicgi.DefaultSweeps
	}
	if c.Sweeps < 1 || c.Sweeps > dynamicgi.MaxSweeps {
		return c, fmt.Errorf("render: GI requires 1–%d sweeps", dynamicgi.MaxSweeps)
	}
	if c.ProxyBatchFrames < 0 || c.ProxyBatchFrames > 4 {
		return c, fmt.Errorf("render: GI proxy batching requires 0–4 frames")
	}
	if c.ProbeBudget == 0 {
		c.ProbeBudget = 32
	}
	if c.Rays < 8 || c.Rays > 4096 || c.Bounces < 1 || c.Bounces > 8 || c.ProbeBudget < 1 || c.ProbeBudget > 4096 {
		return c, fmt.Errorf("render: GI requires 8–4096 rays, 1–8 bounces and a probe budget of 1–4096")
	}
	if c.BurstProbeBudget != 0 && (c.BurstProbeBudget < c.ProbeBudget || c.BurstProbeBudget > 4096) {
		return c, fmt.Errorf("render: GI burst budget must be at least the normal budget and at most 4096")
	}
	return c, nil
}

type automaticGI struct {
	regions, plan   []dynamicgi.Region
	emissionScale   map[gfx.TextureID]float32 // normalized CPU proxies for HDR neural maps
	lighting        giLighting
	proxies         giProxyCache
	work            GIWork
	src             dynamicgi.Sources
	scene           *dynamicgi.Scene
	remaining       int
	deferredProbes  int
	warned, active  bool
	seed            *gfx.IrradianceVolume
	poseRevision    uint64
	hostDeformation bool
	lights          []gfx.Light // the packet's, and the moon
	sun, moon       mgl32.Vec3  // the light of both through the air
	live            map[gfx.MeshID]*liveGeometry
	// The packet's instances and weights with the plays as weights.
	played  []gfx.Instance
	weights []gfx.MorphWeight
	// The centres of the last frame's camera grids.
	centers, nextCenters []mgl32.Vec3
	// The grids and volume whose light the probe buffer still holds.
	movedRegions []dynamicgi.Region
	movedFrom    *gfx.IrradianceVolume
}

func (g *automaticGI) init() {
	if g.src.Meshes != nil {
		return
	}
	g.src.SkipStale = true
	g.src.Deform = true
	g.src.Meshes = make(map[gfx.MeshID]*gfx.MeshData)
	g.src.Materials = make(map[gfx.MaterialID]*gfx.MaterialDesc)
	g.src.Textures = make(map[gfx.TextureID]*gfx.TextureData)
}

func (g *automaticGI) stop() error {
	if g.scene != nil {
		if err := g.scene.Close(); err != nil {
			return err
		}
		g.scene = nil
	}
	g.deferredProbes = 0
	g.remaining, g.active = 0, false
	g.movedFrom, g.centers = nil, g.centers[:0]
	g.lighting, g.work = giLighting{}, GIWork{}
	clear(g.proxies.selected)
	return nil
}

// SetDynamicGI changes probe settings between frames. Set RetainGISources
// at startup if the game lets a player turn GI on after loading the scene.
func (r *Renderer) SetDynamicGI(config GIConfig) error {
	if r.closed {
		return gfx.ErrClosed
	}
	if r.inFrame {
		return fmt.Errorf("render: change dynamic GI between frames")
	}
	c, err := config.normalized()
	if err != nil {
		return err
	}
	old := r.cfg.DynamicGI
	if old.ProbeBudget != c.ProbeBudget {
		r.autoGI.deferredProbes = 0
	}
	old.ProbeBudget = c.ProbeBudget
	old.BurstProbeBudget = c.BurstProbeBudget
	if c != old {
		if c.Enabled && r.autoGI.src.Meshes == nil {
			if r.meshes.Len() != 0 || r.materials.Len() != 0 || len(r.textures) != 0 {
				return fmt.Errorf("render: enable RetainGISources before asset upload")
			}
			r.autoGI.init()
		}
		if err := r.autoGI.stop(); err != nil {
			return err
		}
		r.autoGI.warned = false
	}
	r.cfg.DynamicGI = c
	return nil
}

// DynamicGI reports the requested settings, including resolved defaults.
func (r *Renderer) DynamicGI() GIConfig { return r.cfg.DynamicGI }

// automaticGI reports whether a frame with instances updates its indirect light.
func (r *Renderer) automaticGI() bool {
	return r.cfg.DynamicGI.Enabled && r.builtins && !r.low() && r.dev.Caps().Backend.DesktopCompute()
}

// GIProgress reports pending probes and whether automatic GI is active.
func (r *Renderer) GIProgress() (int, bool) {
	if !r.autoGI.active || r.low() {
		return 0, false
	}
	return r.autoGI.remaining, true
}

func (g *automaticGI) mesh(id gfx.MeshID, m *gfx.MeshData) {
	if g.src.Meshes == nil {
		return
	}
	// Callers may recycle every upload slice immediately upon return.
	d := &gfx.MeshData{Label: m.Label, Format: m.Format, Vertices: slices.Clone(m.Vertices), Indices: slices.Clone(m.Indices), Skin: slices.Clone(m.Skin), Submeshes: slices.Clone(m.Submeshes), Morphs: slices.Clone(m.Morphs)}
	for i := range d.Morphs {
		t := &d.Morphs[i]
		t.Vertices = slices.Clone(t.Vertices)
		t.Position = slices.Clone(t.Position)
		t.Normal = slices.Clone(t.Normal)
		t.Tangent = slices.Clone(t.Tangent)
	}
	if m.Baked != nil {
		d.Morphs = bakedTargets(m)
	}
	g.src.Meshes[id] = d
	g.proxies.retain(id, m, d)
}

func (g *automaticGI) material(id gfx.MaterialID, d *gfx.MaterialDesc) {
	if g.src.Materials == nil {
		return
	}
	m := &gfx.MaterialDesc{Alpha: d.Alpha, Params: d.Params, Textures: d.Textures, NoCastShadows: d.NoCastShadows, DoubleSided: d.DoubleSided, Wind: d.Wind}
	if scale := g.emissionScale[d.Textures.Emissive]; scale > 0 {
		m.Params.Emissive = m.Params.Emissive.Mul(scale)
	}
	if waterShader(d.Shader) {
		// The ocean shader stores wind parameters in BaseColor. Use its
		// deep-water body color when tracing indirect light.
		m.Params.BaseColor = mgl32.Vec4{.0015, .023, .062, 1}
	}
	if d.VirtualTile != 0 {
		// The page table is not a map, and other pages of the atlas come and
		// go. Keep the first page, which shows the whole image.
		delete(g.src.Textures, d.Textures.MetallicRoughness)
		m.Textures.MetallicRoughness = 0
		g.firstPage(d.Textures.BaseColor, int(d.VirtualTile))
		if d.VirtualDetail {
			m.Textures.MetallicRoughness = d.Textures.Normal
			if page := g.firstPage(d.Textures.Normal, int(d.VirtualTile)); page != nil {
				for i := 0; i+3 < len(page); i += 4 {
					page[i+1], page[i+2] = page[i+2], page[i+3]
				}
			}
		}
	}
	// Custom formats may have no CPU sampler. Use the material factors.
	for _, tex := range []*gfx.TextureID{&m.Textures.BaseColor, &m.Textures.Emissive, &m.Textures.MetallicRoughness} {
		if g.src.Textures[*tex] == nil {
			*tex = 0
		}
	}
	g.src.Materials[id] = m
}

func (g *automaticGI) texture(id gfx.TextureID, f gfx.TextureFormat, w, h uint32, levels [][]byte) {
	if g.src.Textures == nil {
		return
	}
	// Prefer a small resident mip to bound indirect-light storage.
	for len(levels) > 1 && max(w, h) > 256 {
		levels = levels[1:]
		w, h = max(1, w/2), max(1, h/2)
	}
	t, err := GITextureData(&gfx.TextureData{Width: w, Height: h, Format: f, Mips: levels})
	if err != nil {
		return
	}
	if !f.IsCompressed() {
		t.Mips[0] = slices.Clone(t.Mips[0])
	}
	g.src.Textures[id] = t
}

// firstPage replaces an atlas with its first page, without the border, and
// returns the new pixels. It returns nil when the page is already there.
func (g *automaticGI) firstPage(id gfx.TextureID, tile int) []byte {
	t := g.src.Textures[id]
	if t == nil || int(t.Width) < tile+2 || int(t.Height) < tile+2 {
		return nil
	}
	page := make([]byte, 0, 4*tile*tile)
	for y := range tile {
		at := 4 * ((y+1)*int(t.Width) + 1)
		page = append(page, t.Mips[0][at:at+4*tile]...)
	}
	g.src.Textures[id] = &gfx.TextureData{Width: uint32(tile), Height: uint32(tile), Format: t.Format, Mips: [][]byte{page}}
	return page
}

// giSpan is the width in metres of the grid around a camera, twice its height.
const giSpan = 24

func giCells(quality string) int {
	switch quality {
	case "low":
		return 6
	case "high":
		return 16
	}
	return 10
}

// giCenter snaps the camera to some 8 metres, so that motion within a cell
// does not reset the sweep. The steps are whole probe distances: the probes
// of two neighbouring grids share their places. Each axis keeps the value of
// the closest held centre until the camera is a little way past the middle,
// or a head bobbing there would move the grid with every step.
func giCenter(p *gfx.FramePacket, quality string, held []mgl32.Vec3) (center mgl32.Vec3) {
	if p.Environment.Irradiance != nil || len(p.Views) == 0 || p.Views[0].View.Det() == 0 {
		return center
	}
	eye := p.Views[0].View.Inv().Col(3).Vec3()
	cell := float64(giSpan) / float64(giCells(quality))
	step := cell * math.Round(8/cell)
	closest := float32(math.MaxFloat32)
	var last mgl32.Vec3
	for _, c := range held {
		if d := c.Sub(eye).LenSqr(); d < closest {
			closest, last = d, c
		}
	}
	for i, x := range eye {
		center[i] = float32(math.Round(float64(x)/step) * step)
		if len(held) > 0 && math.Abs(float64(x)-float64(last[i])) <= step/2+.25 {
			center[i] = last[i]
		}
	}
	return center
}

// Follow authored rooms exactly. Scenes without a volume use the camera's
// neighborhood around center.
func giGrid(p *gfx.FramePacket, quality string, center mgl32.Vec3) gfx.IrradianceVolume {
	var v gfx.IrradianceVolume
	if room := p.Environment.Irradiance; room != nil {
		v.Min, v.Max = room.Min, room.Max
	} else {
		size := mgl32.Vec3{giSpan / 2, giSpan / 4, giSpan / 2}
		v.Min, v.Max = center.Sub(size), center.Add(size)
	}
	cells := giCells(quality)
	extent := v.Max.Sub(v.Min)
	longest := max(extent[0], extent[1], extent[2], 1e-6)
	for i, span := range extent {
		v.Res[i] = 1 + max(0, int(math.Round(float64(span/longest)*float64(cells))))
		if span > 0 {
			v.Res[i] = max(2, v.Res[i])
		}
	}
	return v
}

// litOnly replaces lamps of negative light, which a fade may pass through, by
// dark ones. The probes cannot take light away.
func (g *automaticGI) litOnly(p *gfx.FramePacket) {
	dark := func(l *gfx.Light) bool { return min(l.Intensity, l.Color[0], l.Color[1], l.Color[2]) < 0 }
	for i := range p.Lights {
		if !dark(&p.Lights[i]) {
			continue
		}
		g.lights = append(g.lights[:0], p.Lights...)
		for i := range g.lights {
			if l := &g.lights[i]; dark(l) {
				l.Intensity = 0
				for c := range l.Color {
					l.Color[c] = max(0, l.Color[c])
				}
			}
		}
		p.Lights = g.lights
		return
	}
}

// holdAir keeps the light that comes through the air until it changes enough
// to be seen. It is a little different at every height, and each change would
// start the probes anew. The air's sky is held in the same way (airStamp).
func (g *automaticGI) holdAir(p *gfx.FramePacket) {
	hold := func(held, now *mgl32.Vec3) {
		if now.Sub(*held).Len() > .01*max(now.Len(), held.Len()) {
			*held = *now
		}
		*now = *held
	}
	hold(&g.sun, &p.Sun.Color)
	hold(&g.moon, &p.Moon.Color)
}

func (r *Renderer) updateAutomaticGI(p *gfx.FramePacket) error {
	c, g := r.cfg.DynamicGI, &r.autoGI
	g.plan = r.giRegions(p, c, g.plan)
	if g.scene != nil && !slices.Equal(g.regions, g.plan) {
		// A second move before an upload still starts from the light on the GPU.
		if g.movedFrom == nil {
			g.movedFrom = g.scene.Volume()
			g.movedRegions = append(g.movedRegions[:0], g.regions...)
		}
		if err := g.scene.Move(g.plan); err != nil {
			return err
		}
		g.regions = append(g.regions[:0], g.plan...)
	}
	if g.scene == nil {
		s, err := dynamicgi.NewRegionScene(g.plan, c.Rays, c.Bounces)
		if err != nil {
			return err
		}
		g.scene = s
		g.regions = append(g.regions[:0], g.plan...)
		g.src.Specular = c.Specular
		g.src.Sky = !c.DisableSky
		g.src.Sweeps = c.Sweeps
		g.src.Media = c.Media
		g.src.SelectiveUpdates = c.SelectiveUpdates
		g.src.AdaptiveRays, g.src.Quadratic = c.AdaptiveRays, c.Quadratic
	}
	g.seed = p.Environment.Irradiance
	defer func() { g.seed = nil }()
	a, src := &r.animation, g.src
	given := p.Lights
	sun, moon := p.Sun, p.Moon
	defer func() { p.Lights, p.Sun, p.Moon = given, sun, moon }()
	g.litOnly(p)
	if r.air.on {
		g.holdAir(p)
	}
	// Before the moon joins the lamps: it would outshine any change of theirs.
	budget := g.lighting.schedule(c, p, len(g.scene.Volume().SH))
	if moonLit(p) {
		// To the probes the moon is a lamp far outside the scene.
		away := float32(1000)
		v := g.scene.Volume()
		at := v.Min.Add(v.Max).Mul(.5).Sub(p.Moon.Direction.Normalize().Mul(away))
		g.lights = append(append(g.lights[:0], p.Lights...), gfx.Light{Position: at, Color: p.Moon.Color, Intensity: away * away, Range: 1e6, Shadows: true, Channels: p.Moon.Channels})
		p.Lights = g.lights
	}
	g.work = GIWork{ProbeBudget: budget, Regions: len(g.regions), Probes: len(g.scene.Volume().SH)}
	if len(p.GIProxies) != 0 {
		q, err := indirectPacket(p)
		if err != nil {
			return err
		}
		// The raster animation and live vertex streams are independent of
		// these rigid meshes. Never bind their palettes or rebuild their BVH.
		src.Positions, src.Skin, src.Deform = nil, nil, false
		g.work.Authored = len(q.Instances)
		vol := g.scene.Volume()
		reuse := r.gi.filtered && r.gi.vol == vol && r.gi.version == vol.Version && !g.warned
		budget = g.proxyBudget(c, budget, len(vol.SH), reuse)
		g.work.ProbeBudget = budget
		if budget == 0 {
			p.Environment.Irradiance = vol
			g.active = true
			return nil
		}
		left, err := r.UpdateSceneGI(&q, g.scene, src, budget)
		if err != nil {
			return err
		}
		p.Environment.Irradiance = q.Environment.Irradiance
		g.remaining, g.active, g.warned = left, true, false
		return nil
	}
	g.deferredProbes = 0
	instances, weights := p.Instances, p.Morphs
	r.giPlays(p)
	defer func() { p.Instances, p.Morphs = instances, weights }()
	if a.gpu && !a.giFailed && !g.hostDeformation {
		skin, err := a.giSkin(r, p, g)
		if err != nil {
			if errors.Is(err, gfx.ErrDeviceLost) {
				return err
			}
			a.giFailed = true
		} else {
			src.Skin = skin
		}
	}
	original, before := p.Joints, a.before
	update := func() (int, error) {
		if a.gpu && (a.giFailed || g.hostDeformation) {
			p.Joints = a.giJoints(p, g)
		}
		instances := p.Instances
		if g.hostDeformation {
			src.Deform = false
			src.Positions = nil
			src.Skin = nil
			g.hostPositions(p)
		}
		if c.AutoProxies {
			src.Meshes = g.proxies.selectMeshes(r, p, &g.work)
		}
		left, err := r.UpdateSceneGI(p, g.scene, src, budget)
		p.Instances = instances
		p.Joints = original
		if err != nil {
			// A discarded GI command list cannot provide the raster palette.
			a.before = before
			a.stats.Dispatches, a.stats.GITriangles, a.stats.GIPoseDispatches = 0, 0, 0
		}
		return left, err
	}
	left, err := update()
	if !g.hostDeformation && errors.Is(err, gfx.ErrUnsupported) {
		// The builder or descriptor buffer exceeded this device's limits.
		g.hostDeformation, src.Skin = true, nil
		left, err = update()
	}
	if err != nil {
		return err
	}
	g.remaining, g.active, g.warned = left, true, false
	return nil
}

// Use authored light until the first visit to each cell. Keep it out of
// the solver's baseline so lights baked into the room aren't counted twice.
func seedProbe(v, seed *gfx.IrradianceVolume, i int) [4][3]float32 {
	if seed == nil {
		return v.SH[i]
	}
	src, stride := 0, 1
	for axis, n := range v.Res {
		r := seed.Res[axis]
		if r < 1 || r > gfx.MaxIrradianceProbes/stride {
			return v.SH[i]
		}
		k := r / 2
		if n > 1 {
			k = ((i%n)*(r-1) + (n-1)/2) / (n - 1)
		}
		src += k * stride
		stride *= r
		i /= n
	}
	if stride != len(seed.SH) {
		return [4][3]float32{}
	}
	return seed.SH[src]
}

// SetGIAbsorption sets per-world-unit RGB absorption for a glass material.
// Enable specular paths to include transmission. Zero clears the coefficient.
func (r *Renderer) SetGIAbsorption(id gfx.MaterialID, coefficient mgl32.Vec3) error {
	if r.closed {
		return gfx.ErrClosed
	}
	if r.inFrame {
		return fmt.Errorf("render: change absorption between frames")
	}
	src := &r.autoGI.src
	m := src.Materials[id]
	if m == nil {
		return fmt.Errorf("render: expected a retained glass material, got %d", id)
	}
	if m.Alpha != gfx.AlphaBlend || m.Params.GlassIOR < 1 || m.Params.GlassIOR > 3 {
		return fmt.Errorf("render: material %d is not transmissive glass", id)
	}
	for _, x := range coefficient {
		if !(x >= 0 && x <= math.MaxFloat32) {
			return fmt.Errorf("render: invalid glass absorption")
		}
	}
	r.invalidateResident()
	if coefficient == (mgl32.Vec3{}) {
		delete(src.Absorption, id)
		return nil
	}
	if src.Absorption == nil {
		src.Absorption = make(map[gfx.MaterialID]mgl32.Vec3)
	}
	src.Absorption[id] = coefficient
	return nil
}

// positions binds the same storage that raster and native ray jobs consume.
func (g *automaticGI) positions(id gfx.MeshID, buffer gfx.BufferID, live *liveGeometry, ignoreTint bool) {
	if g.src.Meshes == nil {
		return
	}
	if g.src.Positions == nil {
		g.src.Positions = make(map[gfx.MeshID]dynamicgi.PositionStream)
		g.live = make(map[gfx.MeshID]*liveGeometry)
	}
	g.src.Positions[id] = dynamicgi.PositionStream{Buffer: buffer, Stride: meshVertexStride, Revision: live.revision, IgnoreTint: ignoreTint}
	g.live[id] = live
}

// A host tree needs a new mesh identity only for a referenced stream whose
// geometry changed. The original packet is restored before rasterization.
func (g *automaticGI) hostPositions(p *gfx.FramePacket) {
	if len(g.live) == 0 {
		return
	}
	copied := false
	for i, in := range p.Instances {
		id := in.Mesh
		live := g.live[id]
		if live == nil {
			continue
		}
		if g.src.Positions[id].IgnoreTint {
			if !copied {
				p.Instances = slices.Clone(p.Instances)
				copied = true
			}
			p.Instances[i].Color = mgl32.Vec4{1, 1, 1, 1}
		}
		if live.giRevision == live.revision {
			continue
		}
		data := live.host()
		m := *g.src.Meshes[id]
		m.Vertices = make([]float32, len(data)/4)
		for j := range m.Vertices {
			m.Vertices[j] = readStreamFloat(data[j*4:])
		}
		g.src.Meshes[id] = &m
		live.giRevision = live.revision
	}
}

func indirectPacket(p *gfx.FramePacket) (gfx.FramePacket, error) {
	q := *p
	q.Instances, q.GIProxies = p.GIProxies, nil
	q.Joints, q.Palettes, q.Morphs, q.Plays = nil, nil, nil, nil
	for i := range q.Instances {
		proxy := &q.Instances[i]
		if proxy.Palette != 0 || proxy.Morphs.Count != 0 || proxy.Play != 0 {
			return gfx.FramePacket{}, fmt.Errorf("render: GI proxy %d must be rigid", i)
		}
	}
	return q, nil
}
