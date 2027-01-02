package scenerender

import (
	"cmp"
	"image"
	"math"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/resources/geometrypages"
	"github.com/trogonengine/trogon/graphics/render/resources/virtualtexture"
)

type streamedMesh struct {
	transfer  streamDemand
	stream    *geometrypages.Stream
	parts     []*streamedMesh
	unbounded bool
	packet    gfx.FramePacket
	instances []gfx.Instance
	radii     []float32
	borrowed  bool
}

// GeometryStats measures viewport detail transfers. Root creation is
// synchronous. The number of root bytes is not part of UploadedBytes.
type GeometryStats struct {
	render.Residency
	UploadedBytes int
}

func (p *Plugin) GeometryStats() GeometryStats { return p.geometryStats }

type streamedColor struct {
	fragments    *render.TileFeedback
	visibleTiles []virtualtexture.Page
	tileQuery    bool
	transfer     streamDemand
	binding      *virtualtexture.Binding
	cache        *virtualtexture.Cache
	guid         assets.GUID
	rev          uint32
	extent       int
	regions      []image.Rectangle
	uv1, bothUV  bool
	detail       detailKey
	queries      map[*uvBlock]*uvQuery
}

func (p *Plugin) refreshPolicy() bool {
	r, ok := p.r.(*render.Renderer)
	if !ok {
		return false
	}
	_, geo, vt := r.GraphicsFeatures()
	geo = geo && !p.geometryView.Original
	changed := geo != p.geometry || vt != p.virtual
	if geo && p.capture == nil && p.geometryStats.Denied > 0 {
		// Deferred device frees can make a rejected sibling group fit
		// even when neither the scene nor the camera moved.
		changed = changed || r.StreamingHeadroom()>>16 > p.geometryHeadroom
	}
	if geo != p.geometry {
		for _, e := range p.meshes {
			e.rev = 0
		}
		p.geometry = geo
	}
	if vt != p.virtual {
		for _, e := range p.materials {
			e.rev, e.fallback = 0, 0
		}
		p.virtual = vt
	}
	return changed
}

func (p *Plugin) pageMesh(id assets.GUID, data *gfx.MeshData) *streamedMesh {
	if !p.geometry {
		return nil
	}
	rule := p.cfg.GeometryRules.Resolve(id, p.geometrySource(id))
	if rule.Disabled || len(data.Indices)/3 < cmp.Or(rule.MinTriangles, 2048) {
		return nil
	}
	ranges := data.Submeshes
	if len(ranges) == 0 {
		ranges = []gfx.IndexRange{{Count: uint32(len(data.Indices))}}
	}
	r := p.r.(*render.Renderer)
	var root streamedMesh
	refined := false
	for _, sub := range ranges {
		part := *data
		part.Submeshes = []gfx.IndexRange{sub}
		h, err := geometrypages.Partition(&part, cmp.Or(rule.PageKiB, 64)<<10, nil)
		if err != nil {
			root.close()
			return nil
		}
		refined = refined || len(h.Pages) > h.Roots
		slots := len(h.Pages)
		if rule.DetailSlots > 0 {
			slots = h.Roots + min(rule.DetailSlots, slots-h.Roots)
		}
		cfg := h.Config(slots, cmp.Or(rule.PixelError, 1.5))
		cfg.GPURequests = r.Caps().Backend.DesktopCompute() && len(h.Pages) > h.Roots
		cfg.UploadTime = 2 * time.Millisecond
		cfg.MotionRadius = p.cfg.MotionRadius
		if len(data.Skin)+len(data.Morphs) == 0 {
			cfg.TransitionFrames = p.cfg.GeometryTransitionFrames
		}
		stream, err := geometrypages.New(r, cfg)
		if err != nil && cfg.GPURequests {
			cfg.GPURequests = false
			stream, err = geometrypages.New(r, cfg)
		}
		if err != nil {
			root.close()
			return nil
		}
		root.parts = append(root.parts, &streamedMesh{stream: stream})
	}
	if !refined {
		root.close()
		return nil
	}
	return &root
}

func (s *streamedMesh) close() {
	for _, part := range s.parts {
		_ = part.stream.Close()
	}
	if s.stream != nil {
		_ = s.stream.Close()
	}
}

func (p *Plugin) queueMesh(me *meshEntry, in gfx.Instance, motion displacement) {
	s := me.stream.parts[in.Submesh]
	s.unbounded = s.unbounded || motion.unknown
	if len(s.instances) == 0 {
		p.streams = append(p.streams, s)
		s.borrowed = len(me.use.captures) > 0
	}
	s.instances = append(s.instances, in)
	// A shared stream has the same skin and target list on every copy.
	// Keep the rigid and fixed-radius paths free of per-placement storage.
	if p.cfg.MotionRadius == 0 && (me.skinned || len(me.morphs.defaults) != 0) {
		s.radii = append(s.radii, motion.radius)
	}
	if len(s.instances) > 1 {
		return
	}
	for _, v := range p.packet.Views {
		if v.Width == 0 || v.Height == 0 {
			continue
		}
		// The shared cut must cover every active camera.
		if !geometrypages.SupportsView(&v) {
			s.unbounded = true
			return
		}
		s.packet.Views = append(s.packet.Views, v)
	}
}

func (p *Plugin) flushMeshes() {
	var pages render.Residency
	if r, ok := p.r.(*render.Renderer); ok && len(p.streams) > 0 {
		if finish := r.BeginStreamingProfile("Geometry streaming"); finish != nil {
			defer func() { finish(pages) }()
		}
	}
	remaining := p.cfg.GeometryUploadBytes
	if remaining == 0 {
		remaining = 1 << 20
	}
	uploaded := 0
	// Rotate transfer priority each frame so a busy first asset cannot
	// starve the others. Publication below retains stable instance order.
	for i := range p.streams {
		s := p.streams[(p.geometryTurn+i)%len(p.streams)]
		budget := min(remaining, 256<<10)
		if p.joint.active {
			budget = min(budget, s.transfer.allowance)
		}
		if p.capture == nil {
			_ = s.stream.SetUpcomingViews(p.upcoming...)
		} else {
			_ = s.stream.SetUpcomingViews()
		}
		var st geometrypages.Stats
		var err error
		s.stream.SetDebug(p.geometryView.Debug)
		if len(s.packet.Views) == 0 || s.unbounded {
			st, err = s.stream.AppendFullInstances(&s.packet, s.instances, budget)
		} else {
			st, err = s.stream.AppendBoundedInstances(&s.packet, s.instances, s.radii, budget)
		}
		s.transfer.errorPixels = st.PeakError
		s.transfer.pending = st.Pending
		s.transfer.known = true
		remaining -= st.UploadedBytes
		uploaded += st.UploadedBytes
		if err != nil {
			p.log.Warn("scenerender: streaming mesh", "err", err)
		}
		pages.Pending += st.Pending
		pages.Evicted += st.Evicted
		pages.Resident += st.Resident
		pages.Denied += st.Denied
		if st.Pending > 0 || st.FeedbackPending || st.Transitioning {
			p.pending++
			p.streaming = true
		}
	}
	if len(p.streams) > 0 {
		p.geometryTurn = (p.geometryTurn + 1) % len(p.streams)
	}
	for _, s := range p.streams {
		if p.capture == nil && !s.borrowed {
			idle := uint64(120)
			if pages.Denied > 0 {
				idle = 1
			}
			n, err := s.stream.TrimUnused(idle)
			if err != nil {
				p.log.Warn("scenerender: trimming geometry", "err", err)
			}
			pages.Resident -= n
			pages.Evicted += n
		}
		base := uint32(len(p.packet.Morphs))
		p.packet.Morphs = append(p.packet.Morphs, s.packet.Morphs...)
		for _, in := range s.packet.Instances {
			if len(s.packet.Morphs) > 0 && in.Morphs.Count > 0 {
				in.Morphs.First += base
			}
			p.appendInstance(in)
		}
		s.packet.Views = s.packet.Views[:0]
		s.packet.Instances = s.packet.Instances[:0]
		s.packet.Morphs = s.packet.Morphs[:0]
		s.instances = s.instances[:0]
		s.radii = s.radii[:0]
		s.unbounded = false
	}
	if p.capture == nil {
		p.geometryStats = GeometryStats{Residency: pages, UploadedBytes: uploaded}
		if pages.Denied > 0 {
			p.geometryHeadroom = p.r.(*render.Renderer).StreamingHeadroom() >> 16
			if pages.Evicted > 0 {
				p.pending++
				p.streaming = true
			}
		}
	}
	clear(p.streams)
	p.streams = p.streams[:0]
}

func (p *Plugin) freeMesh(e *meshEntry) {
	if e.stream != nil {
		e.stream.close()
		e.stream = nil
	}
	if e.id != 0 {
		_ = p.r.DestroyMesh(e.id)
	}
}
func (p *Plugin) freeMaterial(e *materialEntry) {
	if e.pages != nil {
		if e.pages.fragments != nil {
			_ = e.pages.fragments.Close()
		}
		for _, q := range e.pages.queries {
			q.close()
		}
		_ = e.pages.binding.Close()
		e.pages = nil
	} else if e.id != 0 {
		_ = p.r.DestroyMaterial(e.id)
	}
}

func (p *Plugin) virtualBase(m *assets.Material) (gfx.TextureData, uint32) {
	g := m.Textures[assets.SlotBaseColor].Texture
	if !p.virtual || g.IsZero() || m.Shader != assets.ShaderPBR {
		return gfx.TextureData{}, 0
	}
	p.desc = m.MaterialDesc(nil)
	if !virtualtexture.Pageable(&p.desc) {
		return gfx.TextureData{}, 0
	}
	e := p.requestTexture(g)
	if e.h != 0 && p.reg.Status(e.h).State == assets.StateReady {
		if t, ok := p.reg.Texture(e.h); ok {
			d := t.TextureData()
			if uint64(d.Width)*uint64(d.Height) >= 1024*1024 && virtualtexture.Extent(d.Width, d.Height, 128) > 0 && d.Format.IsSRGB() {
				return d, p.reg.Status(e.h).Revision
			}
		}
	}
	return gfx.TextureData{}, 0
}

func (p *Plugin) bindColor(g assets.GUID, data *gfx.TextureData, rev uint32) (*streamedColor, error) {
	return p.bindMaps(g, data, rev, detailMaps{})
}
func (p *Plugin) bindMaps(g assets.GUID, data *gfx.TextureData, rev uint32, detail detailMaps) (*streamedColor, error) {
	r := p.r.(*render.Renderer)
	if err := r.RegisterVirtualTextures(); err != nil {
		return nil, err
	}
	// Keep small sources below the cost of an ordinary upload, including
	// on devices that sample compressed blocks directly.
	extent := virtualtexture.Extent(data.Width, data.Height, 128)
	width := int(math.Sqrt(float64(data.Width) * float64(data.Height)))
	side := min(9, width/256)
	if data.Format == gfx.FormatBC1RGBAUnormSRGB {
		side = min(side, width/384)
	}
	// Reserve the atlas and page table as a pair. A smaller atlas
	// coarsens the desired mip while keeping the root available.
	free := r.StreamingHeadroom()
	cost := func() uint64 {
		b := atlasBytes(side, extent/128)
		if detail.key != (detailKey{}) {
			b += atlasBytes(side, 0)
		}
		return b
	}
	for side > 2 && cost() > free {
		side--
	}
	if cost() > free {
		return nil, virtualtexture.ErrAtlasBudget
	}
	c, err := virtualtexture.FromMaterial(data, detail.data[0], detail.data[1], 128, side, true)
	if err != nil {
		return nil, err
	}
	c.SetFiltering(p.cfg.VirtualAnisotropy, p.cfg.VirtualFadeFrames)
	b, err := c.BindPBR(r, p.desc)
	if err != nil {
		return nil, err
	}
	var feedback *render.TileFeedback
	if p.cfg.VirtualFeedback && p.capture == nil {
		feedback, err = r.NewTileFeedback(b.Material(), extent/128)
		if err != nil {
			feedback = nil
		}
	}
	s := &streamedColor{fragments: feedback, binding: b, detail: detail.key, cache: c, guid: g, rev: rev, extent: extent, uv1: p.desc.Textures.UV1&gfx.TexBaseColor != 0}
	for i, flag := range [...]gfx.TextureSet{gfx.TexNormal, gfx.TexMetallicRoughness} {
		s.bothUV = s.bothUV || detail.data[i] != nil && s.uv1 != (p.desc.Textures.UV1&flag != 0)
	}
	return s, nil
}

// Resolve once per material after all instances and views have contributed.
// A frame with no visible triangles leaves the previous residency intact.
func (p *Plugin) flushColors() {
	defer func() { p.joint.active = false }()
	var pages render.Residency
	if r, ok := p.r.(*render.Renderer); ok && p.virtual {
		if finish := r.BeginStreamingProfile("Texture streaming"); finish != nil {
			defer func() { finish(pages) }()
		}
	}
	if !p.virtual {
		return
	}
	for _, e := range p.materials {
		s := e.pages
		if s != nil && !p.joint.active {
			p.resolveUV(s)
		}
		if s == nil || len(s.regions)+len(s.visibleTiles) == 0 {
			continue
		}
		regions := s.regions
		s.regions = s.regions[:0]
		if e.retry.wait(e.rev) {
			continue
		}
		budget := 4
		if p.joint.active {
			budget = s.transfer.allowance / s.cache.TileBytes()
		}
		st, err := s.cache.UpdateFeedback(s.visibleTiles, regions, budget)
		s.transfer.pending = st.Pending
		p.joint.tiles += st.Loaded * s.cache.TileBytes()
		if err == nil {
			err = s.binding.Sync()
		}
		if err != nil {
			if e.retry.fail() {
				p.log.Warn("scenerender: paging texture", "err", err)
			}
			// Rebuild as an ordinary material on the next refresh.
			e.fallback = s.rev
		} else {
			e.retry = uploadRetry{}
		}
		pages.Pending += st.Pending
		pages.Evicted += st.Evicted
		pages.Resident += st.Resident
		if err != nil || st.Pending > 0 || st.Fading > 0 {
			p.pending++
			p.streaming = true
		}
	}
}

func atlasBytes(side, tiles int) uint64 {
	width := uint64(side) * 130
	return 4 * (width*width + uint64(tiles)*uint64(tiles))
}

type detailKey struct {
	guid [2]assets.GUID
	rev  [2]uint32
}
type detailMaps struct {
	pending bool
	key     detailKey
	data    [2]*gfx.TextureData
}

func (s *streamedColor) owns(slot assets.TextureSlot, g assets.GUID) bool {
	switch slot {
	case assets.SlotNormal:
		return s.detail.guid[0] == g
	case assets.SlotMetallicRoughness:
		return s.detail.guid[1] == g
	case assets.SlotBaseColor:
		return s.guid == g
	}
	return false
}

// Each detail map covers the pages of the base with its own size and UV set.
// One with more texels than the pages would lose detail, so it stays whole.
func (p *Plugin) virtualDetail(m *assets.Material, extent int) (d detailMaps, ok bool) {
	for i, slot := range []assets.TextureSlot{assets.SlotNormal, assets.SlotMetallicRoughness} {
		ref := m.Textures[slot]
		if ref.Texture.IsZero() {
			continue
		}
		if m.Surface != nil && m.Surface.Detail > 0 {
			return d, false // it repeats the whole normal map
		}
		e := p.requestTexture(ref.Texture)
		if e.h == 0 {
			return d, false
		}
		st := p.reg.Status(e.h)
		if st.State == assets.StatePending {
			d.pending = true
			continue
		}
		if st.State != assets.StateReady {
			d.pending = false
			return d, false
		}
		src, found := p.reg.Texture(e.h)
		if !found {
			return d, false
		}
		t := src.TextureData()
		if min(t.Width, t.Height) == 0 || int(max(t.Width, t.Height)) > extent || t.Format.IsSRGB() {
			return d, false
		}
		d.key.guid[i], d.key.rev[i], d.data[i] = ref.Texture, st.Revision, &t
	}
	return d, !d.pending
}
