package render

import (
	"encoding/binary"
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/media/bc"
)

// Keep only nontrivial alpha, independent of the lifetime of upload data.
type rayAlpha struct {
	width, height uint32
	pixels        []byte
}

func (r *Renderer) rememberAlpha(id gfx.TextureID, f gfx.TextureFormat, w, h uint32, src []byte) {
	if r.cfg.DisableRayTracing {
		return
	}
	var pixels []byte
	switch f {
	case gfx.FormatRGBA8Unorm, gfx.FormatRGBA8UnormSRGB, gfx.FormatBGRA8Unorm, gfx.FormatBGRA8UnormSRGB:
		for i := 3; i < len(src); i += 4 {
			if src[i] == 255 {
				continue
			}
			pixels = make([]byte, (len(src)/4+3)&^3)
			for j := 0; j < len(src)/4; j++ {
				pixels[j] = src[j*4+3]
			}
			break
		}
	case gfx.FormatBC1RGBAUnorm, gfx.FormatBC1RGBAUnormSRGB, gfx.FormatBC3RGBAUnorm, gfx.FormatBC3RGBAUnormSRGB, gfx.FormatBC7RGBAUnorm, gfx.FormatBC7RGBAUnormSRGB,
		gfx.FormatETC2RGBA8Unorm, gfx.FormatETC2RGBA8UnormSRGB, gfx.FormatASTC4x4Unorm, gfx.FormatASTC4x4UnormSRGB,
		gfx.FormatASTC6x6Unorm, gfx.FormatASTC6x6UnormSRGB, gfx.FormatASTC8x8Unorm, gfx.FormatASTC8x8UnormSRGB:
		var err error
		pixels, err = bc.AlphaPlane(f, w, h, src)
		if err != nil {
			r.log.Warn("render: ignoring unsupported ray alpha texture", "err", err)
			return
		}
	}
	r.setRayAlpha(id, w, h, pixels)
}

func (r *Renderer) setRayAlpha(id gfx.TextureID, w, h uint32, pixels []byte) {
	if len(pixels) == 0 {
		delete(r.rt.alpha, id)
		return
	}
	if r.rt.alpha == nil {
		r.rt.alpha = make(map[gfx.TextureID]rayAlpha)
	}
	r.rt.alpha[id] = rayAlpha{w, h, pixels}
}

// Glass follows the 12-word coverage header only for dielectrics. Keep
// the instance stride and storage binding count the same on every GPU.
type rayGlass struct {
	words  [7]float32
	packed bool
}

func newRayGlass(p gfx.MaterialParams) *rayGlass {
	thickness := p.Thickness
	if p.Optics.SolidGlass {
		thickness = -1 // use the actual distance between mesh intersections
	}
	return &rayGlass{words: [7]float32{p.GlassIOR, glassSpread(p), thickness, orOne(p.Optics.Transmission),
		p.Absorption[0], p.Absorption[1], p.Absorption[2]}, packed: p.Optics.PackedGlass}
}

// Only authored curves consume storage. Snapshot the caller's data so
// editing a source array cannot change a live ray material.
type raySpectrum struct {
	flags  uint32
	curves []gfx.Spectrum
}

func newRaySpectrum(o gfx.MaterialOptics) *raySpectrum {
	var s *raySpectrum
	for i, v := range []*gfx.Spectrum{o.ReflectanceSpectrum, o.EmissionSpectrum, o.AbsorptionSpectrum, o.IORSpectrum} {
		if v == nil {
			continue
		}
		if s == nil {
			s = &raySpectrum{}
		}
		s.flags |= 1 << (24 + i)
		s.curves = append(s.curves, *v)
	}
	if o.Conductor != nil {
		if s == nil {
			s = &raySpectrum{}
		}
		s.flags |= 1 << 18
		s.curves = append(s.curves, o.Conductor.N, o.Conductor.K)
	}
	return s
}

// How a surface takes surface decals: not at all, all of them, or those that
// are not for the receivers of the decal filter only.
const (
	rayDecalsAll = 1 + iota
	rayDecalsUnrestricted
)

// root copies the alpha of the first page of an atlas, without its border.
// That page is always resident, so rays can test a paged cutout against it.
func (a rayAlpha) root(n uint32) *rayAlpha {
	if len(a.pixels) == 0 || n == 0 || n+2 > a.width || n+2 > a.height {
		return nil
	}
	pixels := make([]byte, (n*n+3)&^3)
	for y := range n {
		copy(pixels[y*n:(y+1)*n], a.pixels[(y+1)*a.width+1:])
	}
	return &rayAlpha{n, n, pixels}
}

type coverageImage struct {
	id   gfx.TextureID
	root *rayAlpha
}

func (k coverageKey) image(alpha map[gfx.TextureID]rayAlpha) (coverageImage, rayAlpha) {
	key := coverageImage{k.texture, k.rootAlpha}
	if k.rootAlpha != nil {
		return key, *k.rootAlpha
	}
	return key, alpha[k.texture]
}

type coverageKey struct {
	decals                uint8
	rootAlpha             *rayAlpha
	detail                bool // normal and metallic/roughness share a paged atlas
	cloud                 raySource
	film                  [3]float32
	filmTile, opacityTile *rayFilm
	glints                [6]float32
	tissue                [4]float32
	spectrum              *raySpectrum
	part                  *rtPart
	glass                 *rayGlass
	texture               gfx.TextureID
	threshold             float32
	maps                  [5]gfx.TextureID // base, emission, metallic/roughness, normal, occlusion
	uv1                   gfx.TextureSet
	root                  gfx.BufferID
	clampBase             bool
	shadowless            bool // only while traced light asks
}

// The first word's low bit enables layered traversal. The remaining
// bits point to optional projector data. Each material header points
// to UVs in BLAS primitive order and a shared packed R8 alpha plane.
// Instance opacity stays in the instance buffer so fading and animated
// poses never force a texture upload.
type rayCoverage struct {
	decals                     []rayProjection // those in the buffer
	decalAt                    uint32          // their word offset, 0 for none
	splats                     raySplatTree
	tiles                      rayTiles
	warned                     bool
	buffer                     gfx.BufferID
	headers                    map[coverageKey]uint32
	active                     map[coverageKey]uint32
	keys                       []coverageKey
	data                       []byte
	lightAt                    uint64
	rowRevision, texelRevision uint64
	retry                      bool
}

// Append projector maps and image frames after the ray texture tiles.
// This keeps tracing within eight storage bindings. Omit the raster LTC
// and ground tables. The ray shader remaps both offsets in lighting_row.
func (c *rayCoverage) lightTables(r *Renderer, reset bool) error {
	if c.lightAt == 0 {
		return nil
	}
	at := c.lightAt
	if reset && len(r.shared.rayProjectors) > 0 {
		if err := r.dev.WriteBuffer(c.buffer, at, r.shared.rayProjectors); err != nil {
			return err
		}
	}
	at += uint64(len(r.shared.rayProjectors))
	images := &r.shared.images
	if len(images.table) > 0 && (reset || images.rowRevision != c.rowRevision) {
		if err := r.dev.WriteBuffer(c.buffer, at, images.table); err != nil {
			return err
		}
		c.rowRevision = images.rowRevision
	}
	at += uint64(len(images.table))
	if len(images.data) > 0 && (reset || images.texelRevision != c.texelRevision) {
		if err := r.dev.WriteBuffer(c.buffer, at, images.data); err != nil {
			return err
		}
		c.texelRevision = images.texelRevision
	}
	return nil
}

// Non-mesh ray textures share one header per texture. Slot three
// selects an ordinary repeating map with no virtual root.
func (r *Renderer) rayImage(id gfx.TextureID) coverageKey {
	var key coverageKey
	if _, ok := r.textures[id]; ok && id != 0 {
		key.maps[3] = id
	}
	return key
}

func (r *Renderer) rayCloud(id gfx.TextureID) coverageKey {
	size := r.splatSort.clouds[id]
	return coverageKey{cloud: raySource{texture: id, words: size.words, revision: size.revision}}
}

// Check sparse reuse or register textures outside the mesh table. A surface
// decal finds its maps through a header as well.
func (r *Renderer) rayImages(p *gfx.FramePacket, register bool) bool {
	c := &r.rt.coverage
	dirty := c.splats.changed(p) || !slices.Equal(r.decals.surface.rays, c.decals)
	add := func(key coverageKey) {
		if key.maps == ([5]gfx.TextureID{}) && key.cloud.words == 0 {
			return
		}
		dirty = dirty || c.headers[key] == 0
		if !register {
			return
		}
		if c.active == nil {
			c.active = make(map[coverageKey]uint32)
		}
		if _, seen := c.active[key]; !seen {
			c.active[key] = c.headers[key]
			c.keys = append(c.keys, key)
		}
	}
	for i := range p.Portals {
		if p.Portals[i].Distortion > 0 {
			add(r.rayImage(p.Portals[i].Normal))
		}
	}
	for i := range p.Looks {
		if p.Looks[i].Blend != gfx.ParticleUnseen {
			add(r.rayImage(p.Looks[i].Texture))
		}
	}
	for i := range r.decals.surface.rays {
		add(coverageKey{maps: r.decals.surface.rays[i].maps})
	}
	if len(r.splatSort.clouds) > 0 {
		var last gfx.TextureID
		for i := range p.Billboards {
			id := p.Billboards[i].PackedCloud
			if id != 0 && id != last {
				add(r.rayCloud(id))
				last = id
			}
		}
	}
	return dirty
}

func (r *Renderer) uploadCoverage(p *gfx.FramePacket) error {
	s := &r.rt
	c := &s.coverage
	clear(c.active)
	clear(c.keys)
	c.keys = c.keys[:0]
	dirty := c.buffer == 0 || c.retry
	decals := &r.decals.surface
	restricted := decals.restrictsRays()
	for i, k := range s.tlas.order {
		in := &p.Instances[s.instOrder[k]]
		m, ok := r.material(in.Material)
		key := coverageKey{}
		if ok {
			part := &s.meshes[in.Mesh].parts[in.Submesh]
			key.spectrum = m.spectrum
			key.film = m.film
			key.filmTile = m.filmTile
			key.opacityTile = m.opacityTile
			key.glints = m.glints
			key.tissue = m.tissue
			if len(decals.rays) > 0 && !m.blend && decals.receives(m) {
				key.decals = rayDecalsAll
				if restricted && !r.decals.filter.Receiver(0, *in) {
					key.decals = rayDecalsUnrestricted
				}
			}
			if m.mask || m.blend {
				key.threshold = max(0, m.cutoff)
				if m.blend {
					key.threshold = -1
					key.glass = m.glass
				}
				key.texture = m.maps.BaseColorTex
				if m.opacity == impostorSuffix && m.rayMaps.BaseColor != 0 {
					key.texture = m.rayMaps.BaseColor
				}
				s.inst[i].Offsets[2] = math.Float32bits(m.base[3] * in.Color[3])
			}
			key.maps = [5]gfx.TextureID{m.rayMaps.BaseColor, m.rayMaps.Emissive, m.rayMaps.MetallicRoughness, m.rayMaps.Normal, m.rayMaps.Occlusion}
			if m.virtualBase {
				key.root, key.clampBase = m.uniform, m.clampBase
				key.rootAlpha, key.detail = m.rootAlpha, m.virtualDetail
			}
			key.shadowless = m.shadowless && s.shadowless
			if len(part.extra) > 0 {
				key.uv1 = m.rayMaps.UV1
				key.part = part
			}
			if len(part.uv) > 0 && (key.maps != ([5]gfx.TextureID{}) || key.filmTile != nil || key.opacityTile != nil || key.glints[4] > 0) {
				key.part = part
			}
		}
		if key != (coverageKey{}) {
			if c.active == nil {
				c.active = make(map[coverageKey]uint32)
			}
			c.active[key] = c.headers[key]
			dirty = dirty || c.active[key] == 0
		}
		c.keys = append(c.keys, key)
	}
	// Append non-mesh texture headers after the TLAS slots. These use
	// the same filtered tiles and neural models as normal-mapped meshes.
	instances := len(c.keys)
	dirty = r.rayImages(p, true) || dirty
	if dirty || len(c.active) != len(c.headers) {
		if !c.pack(s.alpha, r.cullLimit()) || !c.packNeural(r.neural.resident) || !c.splats.pack(c, r, p) || !c.packDecals(decals.rays, r.cullLimit()) {
			c.retry = true
			if !c.warned {
				r.log.Warn("render: ray coverage exceeds storage buffer limit, using rasterization")
				c.warned = true
			}
			s.on = false
			s.native.active = false
			return nil
		}
		c.tiles.prepare(uint64(len(c.data)), uint64(r.dev.Caps().Limits.MinStorageBufferOffsetAlignment), min(r.cullLimit(), uint64(math.MaxUint32)), c.keys, c.active, c.data)
		end := c.tiles.end
		c.lightAt = 0
		lights := uint64(len(r.shared.rayProjectors) + r.shared.images.bytes())
		if lights > 0 && end+lights <= min(r.cullLimit(), uint64(math.MaxUint32)) {
			c.lightAt = end
			// Bit zero still reports alpha testing and shadowless surfaces.
			putU32(c.data, binary.LittleEndian.Uint32(c.data)|uint32(end/4)<<1)
			end += lights
		}
		c.retry = true
		if err := r.rtEnsure(4, &c.buffer, "rt.coverage", end); err != nil {
			return err
		}
		if err := r.dev.WriteBuffer(c.buffer, 0, c.data); err != nil {
			return err
		}
		if err := c.lightTables(r, true); err != nil {
			return err
		}
		if err := c.tiles.follow(r, c.buffer); err != nil {
			return err
		}
		c.retry = false
		c.headers, c.active = c.active, c.headers
		clear(c.active)
	}
	for i, key := range c.keys[:instances] {
		s.inst[i].Offsets[3] = c.headers[key]
	}
	return nil
}

func (c *rayCoverage) pack(alpha map[gfx.TextureID]rayAlpha, limit uint64) bool {
	// Preflight before allocating. Count each texture and UV stream once,
	// even when materials have different thresholds or share a submesh.
	size := uint64(4) + uint64(len(c.active))*48
	images := make(map[coverageImage]uint32)
	coords := make(map[*rtPart]uint32)
	for k := range c.active {
		c.active[k] = 0
		if k.glass != nil {
			size += uint64(len(k.glass.words)) * 4
		}
		if k.spectrum != nil {
			size += uint64(len(k.spectrum.curves)) * 16 * 4
		}
		if k.film[0] > 0 {
			size += 12
		}
		if k.filmTile != nil {
			size += 4
		}
		if k.glints[0] > 0 {
			size += uint64(len(k.glints)) * 4
		}
		if k.tissue != ([4]float32{}) {
			size += uint64(len(k.tissue)) * 4
		}
		img, a := k.image(alpha)
		if images[img] == 0 {
			size += uint64(len(a.pixels))
			images[img] = 1
		}
		if k.part != nil && coords[k.part] == 0 {
			size += uint64(len(k.part.uv)) + uint64(len(k.part.extra))
			coords[k.part] = 1
		}
	}
	if size > min(limit, uint64(math.MaxUint32), uint64(math.MaxInt)) {
		return false
	}
	clear(images)
	clear(coords)
	c.data = slices.Grow(c.data[:0], int(size))

	c.data = binary.LittleEndian.AppendUint32(c.data[:0], 0)

	for _, k := range c.keys {
		if off, ok := c.active[k]; !ok || off != 0 {
			continue
		}
		// Repack in draw order, once per distinct header.
		img, a := k.image(alpha)
		if k.part != nil && coords[k.part] == 0 {
			coords[k.part] = uint32(len(c.data) / 4)
			c.data = append(c.data, k.part.uv...)
			c.data = append(c.data, k.part.extra...)
		}
		if len(a.pixels) != 0 && images[img] == 0 {
			images[img] = uint32(len(c.data) / 4)
			c.data = append(c.data, a.pixels...)
		}
		if k.texture != 0 || k.shadowless || k.threshold != 0 {
			putU32(c.data, 1)
		}
		var extra uint32
		if k.part != nil && len(k.part.extra) > 0 {
			extra = coords[k.part] + uint32(len(k.part.uv)/4)
		}
		c.active[k] = uint32(len(c.data) / 4)
		flags := uint32(k.uv1) | uint32(k.decals)<<8
		if k.detail {
			flags |= 1 << 10
		}
		if k.glints[0] > 0 {
			flags |= 1 << 20
		}
		if k.tissue != ([4]float32{}) {
			flags |= 1 << 19
		}
		if k.film[0] > 0 {
			flags |= 1 << 23
		}
		if k.filmTile != nil {
			flags |= 1 << 22
			if k.filmTile.second {
				flags |= 1 << 21
			}
		}
		if k.part != nil && k.part.up {
			flags |= 1 << 17
		}
		if k.spectrum != nil {
			flags |= k.spectrum.flags
		}
		if k.clampBase {
			flags |= 1 << 31
		}
		if k.shadowless {
			flags |= 1 << 28
		}
		if k.glass != nil {
			flags |= 1 << 30
			if k.glass.packed {
				flags |= 1 << 29
			}
		}
		for _, v := range [...]uint32{math.Float32bits(k.threshold), coords[k.part], images[img], a.width, a.height, extra, flags, 0, 0, 0, 0, 0} {
			c.data = binary.LittleEndian.AppendUint32(c.data, v)
		}
		if k.glass != nil {
			for _, v := range k.glass.words {
				c.data = binary.LittleEndian.AppendUint32(c.data, math.Float32bits(v))
			}
		}
		if k.spectrum != nil {
			for _, curve := range k.spectrum.curves {
				for _, v := range curve {
					c.data = binary.LittleEndian.AppendUint32(c.data, math.Float32bits(v))
				}
			}
		}
		if k.film[0] > 0 {
			for _, v := range k.film {
				c.data = binary.LittleEndian.AppendUint32(c.data, math.Float32bits(v))
			}
		}
		if k.filmTile != nil {
			c.data = binary.LittleEndian.AppendUint32(c.data, 0)
		}
		if k.glints[0] > 0 {
			for _, v := range k.glints {
				c.data = binary.LittleEndian.AppendUint32(c.data, math.Float32bits(v))
			}
		}
		if k.tissue != ([4]float32{}) {
			for _, v := range k.tissue {
				c.data = binary.LittleEndian.AppendUint32(c.data, math.Float32bits(v))
			}
		}
	}
	return true
}

// A high-bit offset names compressed model words instead of an RGBA tile
// or an alpha plane. Multiple submeshes and cutouts share the same words.
func (c *rayCoverage) packNeural(maps map[gfx.TextureID]residentNeural) bool {
	if len(maps) == 0 {
		return true
	}
	for k, h := range c.active {
		for j, id := range k.maps {
			m, ok := maps[id]
			if !ok {
				continue
			}
			if len(m.words) == 0 {
				return false
			}
			at := m.base | 1<<31
			header := c.data[h*4:]
			putU32(header[(7+j)*4:], at)
			if j == 0 && k.texture == id && m.alpha {
				putU32(header[8:], at)
				copy(header[12:20], m.words[4:12])
			}
		}
	}
	return true
}

// packDecals appends the number of boxes and, for each, the offset of its
// maps' header and a SurfaceBox. rt_surface.wgsl reads them.
func (c *rayCoverage) packDecals(boxes []rayProjection, limit uint64) bool {
	c.decalAt, c.decals = 0, append(c.decals[:0], boxes...)
	if len(boxes) == 0 {
		return true
	}
	if uint64(len(c.data)+4+len(boxes)*(4+gpuSurfaceBoxSize)) > min(limit, uint64(math.MaxUint32)) {
		return false
	}
	c.decalAt = uint32(len(c.data) / 4)
	c.data = binary.LittleEndian.AppendUint32(c.data, uint32(len(boxes)))
	for i := range boxes {
		c.data = binary.LittleEndian.AppendUint32(c.data, c.active[coverageKey{maps: boxes[i].maps}])
		at := len(c.data)
		c.data = append(c.data, make([]byte, gpuSurfaceBoxSize)...)
		boxes[i].box.Encode(c.data[at:])
	}
	return true
}
