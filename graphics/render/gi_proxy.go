package render

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Proxies share retained, immutable vertices. Only the GI triangle indices
// change. This keeps UVs, material bindings and moving instance transforms.
type giProxyCache struct {
	cache, foliage, selected map[gfx.MeshID]*gfx.MeshData
}

func (c *giProxyCache) retain(id gfx.MeshID, upload, base *gfx.MeshData) {
	if len(upload.LODs) == 0 || len(upload.Morphs)+len(upload.Skin) > 0 || upload.Baked != nil {
		return
	}
	idx := upload.LODs[len(upload.LODs)-1].Indices
	if len(idx) >= len(base.Indices) {
		return
	}
	if c.cache == nil {
		c.cache = make(map[gfx.MeshID]*gfx.MeshData)
	}
	proxy := *base
	proxy.Indices, proxy.Submeshes = slices.Clone(idx), nil
	c.cache[id] = &proxy
}

// A mesh can serve several materials. Keep its original geometry for all
// instances when any one needs an unsupported deformation or blending.
// For wind cutouts, only the UV-preserving reduction is eligible.
func (c *giProxyCache) selectMeshes(r *Renderer, p *gfx.FramePacket, work *GIWork) map[gfx.MeshID]*gfx.MeshData {
	src := &r.autoGI.src
	if c.selected == nil {
		c.selected = make(map[gfx.MeshID]*gfx.MeshData)
	}
	if c.cache == nil {
		c.cache = make(map[gfx.MeshID]*gfx.MeshData)
	}
	clear(c.selected)
	for i := range p.Instances {
		in := &p.Instances[i]
		base := src.Meshes[in.Mesh]
		if base == nil {
			continue
		}
		mat := src.Materials[in.Material]
		cutout := mat != nil && mat.Alpha == gfx.AlphaMask && mat.Wind != (gfx.WindBend{}) && mat.Textures.BaseColor != 0 &&
			mat.Textures.UV1&gfx.TexBaseColor == 0 // the reduction keeps the first UV set
		if mat != nil && !cutout && (mat.Alpha != gfx.AlphaOpaque || mat.Wind != (gfx.WindBend{})) {
			c.selected[in.Mesh] = base
			continue
		}
		if prior := c.selected[in.Mesh]; prior != nil && (!cutout || prior == base) {
			continue
		}
		if m, ok := r.meshes.Get(meshHandle(in.Mesh)); !ok || m.dynamic || m.joints != 0 || m.morphs != nil || src.Positions[in.Mesh].Buffer != 0 {
			c.selected[in.Mesh] = base
			continue
		}
		if cutout {
			if c.foliage == nil {
				c.foliage = make(map[gfx.MeshID]*gfx.MeshData)
			}
			if c.foliage[in.Mesh] == nil {
				c.foliage[in.Mesh] = clusterGIChart(base, true)
			}
			c.selected[in.Mesh] = c.foliage[in.Mesh]
			continue
		}
		if c.cache[in.Mesh] == nil {
			c.cache[in.Mesh] = clusterGI(base)
		}
		c.selected[in.Mesh] = c.cache[in.Mesh]
	}
	work.Simplified, work.TrianglesSaved = 0, 0
	for i := range p.Instances {
		id := p.Instances[i].Mesh
		if proxy := c.selected[id]; proxy != nil && proxy != src.Meshes[id] {
			work.Simplified++
			work.TrianglesSaved += (len(src.Meshes[id].Indices) - len(proxy.Indices)) / 3
		}
	}
	return c.selected
}

// Cluster connected interior edges within the same object-space voxel.
// Pin open edges (including split UV seams) so neighbours still meet.
// Reject folded faces, substantial area loss or negligible savings.
func clusterGI(m *gfx.MeshData) *gfx.MeshData { return clusterGIChart(m, false) }

// A pinned boundary and consistent UV winding preserve the chart. Limit
// world area per UV area on both sides of the reduction so even a small
// opaque island in the alpha texture keeps its share of the canopy.
func clusterGIChart(m *gfx.MeshData, cutout bool) *gfx.MeshData {
	if cutout && m.Format != gfx.MeshPosNormalUVTangent && m.Format != gfx.MeshPosNormalUVTangentUV1Color {
		return m
	}
	if len(m.Indices) < 3*256 || len(m.Submeshes) > 1 || len(m.Submeshes) == 1 &&
		(m.Submeshes[0].First != 0 || int(m.Submeshes[0].Count) != len(m.Indices)) {
		return m
	}
	center, half, radius := meshBounds(m)
	if !(radius > 0 && radius < 1e20) {
		return m
	}
	stride := m.Format.Floats()
	n := len(m.Vertices) / stride
	pos := func(i uint32) mgl32.Vec3 {
		v := m.Vertices[int(i)*stride:]
		return mgl32.Vec3{v[0], v[1], v[2]}
	}
	type edge [2]uint32
	edges := make(map[edge]uint8)
	for i := 0; i < len(m.Indices); i += 3 {
		for j := range 3 {
			a, b := m.Indices[i+j], m.Indices[i+(j+1)%3]
			e := edge{min(a, b), max(a, b)}
			edges[e] = min(3, edges[e]+1)
		}
	}
	fixed := make([]bool, n)
	for e, count := range edges {
		if count != 2 {
			fixed[e[0]], fixed[e[1]] = true, true
		}
	}
	parents := make([]uint32, n)
	voxel := make([][3]int, n)
	for i := range parents {
		parents[i] = uint32(i)
		v := pos(uint32(i)).Sub(center).Add(half)
		for j := range 3 {
			if half[j] > 0 {
				voxel[i][j] = int(6*v[j]/half[j] + .5)
			}
		}
	}
	find := func(x uint32) uint32 {
		for x != parents[x] {
			parents[x] = parents[parents[x]]
			x = parents[x]
		}
		return x
	}
	for e := range edges {
		a, b := e[0], e[1]
		if fixed[a] || fixed[b] || voxel[a] != voxel[b] {
			continue
		}
		a, b = find(a), find(b)
		// The minimum input index wins regardless of map traversal.
		parents[max(a, b)] = min(a, b)
	}
	normal := func(a, b, c uint32) mgl32.Vec3 {
		p := pos(a)
		return pos(b).Sub(p).Cross(pos(c).Sub(p))
	}
	out := make([]uint32, 0, len(m.Indices)/2)
	var before, after float64
	var density float32
	checkUV := func(a, b, c uint32, area float32) bool {
		uv := func(i uint32) mgl32.Vec2 { j := int(i)*stride + 6; return mgl32.Vec2{m.Vertices[j], m.Vertices[j+1]} }
		ab, ac := uv(b).Sub(uv(a)), uv(c).Sub(uv(a))
		signed := ab[0]*ac[1] - ab[1]*ac[0]
		if abs32(signed) < 1e-12 || area <= 0 {
			return false
		}
		ratio := area / signed
		if density == 0 {
			density = ratio
		}
		return abs32(ratio/density-1) < .02
	}
	for i := 0; i < len(m.Indices); i += 3 {
		a, b, c := m.Indices[i], m.Indices[i+1], m.Indices[i+2]
		old := normal(a, b, c)
		if cutout && !checkUV(a, b, c, old.Len()) {
			return m
		}
		before += float64(old.Len())
		a, b, c = find(a), find(b), find(c)
		if a == b || b == c || a == c {
			continue
		}
		newNormal := normal(a, b, c)
		if old.Dot(newNormal) < 0 || cutout && !checkUV(a, b, c, newNormal.Len()) {
			return m
		}
		after += float64(newNormal.Len())
		out = append(out, a, b, c)
	}
	if len(out) < 3 || len(out)*5 > len(m.Indices)*4 || !(before > 0 && after >= .85*before && after <= 1.15*before) {
		return m
	}
	proxy := *m
	proxy.Indices, proxy.Submeshes = slices.Clone(out), nil
	return &proxy
}
