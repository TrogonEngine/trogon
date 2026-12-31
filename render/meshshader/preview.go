// Package meshshader draws offscreen rigid scenes using VK_EXT_mesh_shader.
// On Linux, -tags trogon_meshshader enables a persistent Vulkan helper.
// Unsupported builds and devices report gfx.ErrUnsupported.
package meshshader

import (
	"fmt"
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

//go:generate glslc --target-env=vulkan1.3 -O preview.mesh -o mesh.spv
//go:generate glslc --target-env=vulkan1.3 -O preview.frag -o frag.spv

// NativeBuild reports whether this executable includes the Vulkan backend.
// Draw also checks the selected physical device at runtime.
const NativeBuild = available

// View uses Trogon's reverse-Z clip transform. Light points towards the
// light in model space. A zero light disables shading. Tint defaults to white.
type View struct {
	Width, Height int
	Transform     mgl32.Mat4
	Light         mgl32.Vec3
	Tint          mgl32.Vec4
}

// Draw renders an isolated mesh, with vertex colours and a transparent
// background, on a dedicated Vulkan device. This synchronous path is
// intended for tools. It does not depend on the scene renderer's device.
func Draw(m *gfx.MeshData, v View) (*image.NRGBA, error) {
	if v.Width < 1 || v.Height < 1 || v.Width > 8192 || v.Height > 8192 || !finite(v.Transform[:]) || !finite(v.Tint[:]) || !finite(v.Light[:]) {
		return nil, fmt.Errorf("meshshader: invalid view")
	}
	if !available {
		return nil, gfx.ErrUnsupported
	}
	scene, err := NewScene(v.Width, v.Height, map[gfx.MeshID]*gfx.MeshData{1: m})
	if err != nil {
		return nil, err
	}
	if v.Transform == (mgl32.Mat4{}) {
		v.Transform = mgl32.Ident4()
	}
	if v.Tint == (mgl32.Vec4{}) {
		v.Tint = mgl32.Vec4{1, 1, 1, 1}
	}
	defer scene.Close()
	for _, part := range scene.meshes[1] {
		if err := scene.appendDraw(part, v.Transform, mgl32.Ident4(), v.Tint, v.Light); err != nil {
			return nil, err
		}
	}
	out := image.NewNRGBA(image.Rect(0, 0, v.Width, v.Height))
	if err := scene.native.submit(scene.draws, out.Pix); err != nil {
		return nil, err
	}
	return out, nil
}

func finite(v []float32) bool {
	for _, f := range v {
		if !(f >= -math.MaxFloat32 && f <= math.MaxFloat32) {
			return false
		}
	}
	return true
}

// Two counts, 64 vertex references, 64 packed triangles and a bounding sphere.
const clusterWords = 134

type meshPart struct{ vertices, clusters, groups uint32 }

// Pack the vertex array once. Each submesh gets its own meshlet range,
// keeping the submesh numbering used by gfx.Instance.
func pack(words []uint32, m *gfx.MeshData) ([]uint32, []meshPart, error) {
	if m == nil || m.Format > gfx.MeshPosNormalUVTangentUV1Color || len(m.Skin) != 0 || m.Baked != nil || len(m.Morphs) != 0 || len(m.Indices) == 0 || len(m.Indices)%3 != 0 || !finite(m.Vertices) {
		return nil, nil, fmt.Errorf("meshshader: expected rigid triangles")
	}
	stride := m.Format.Floats()
	count := len(m.Vertices) / stride
	if count == 0 || len(m.Vertices)%stride != 0 || count > 1<<21 || len(m.Indices) > 3<<22 {
		return nil, nil, fmt.Errorf("meshshader: invalid mesh size")
	}
	for _, id := range m.Indices {
		if uint64(id) >= uint64(count) {
			return nil, nil, fmt.Errorf("meshshader: index %d out of range", id)
		}
	}
	base := len(words)
	if base+10*count > 1<<28 {
		return nil, nil, fmt.Errorf("meshshader: scene exceeds 1 GiB")
	}
	words = append(words, make([]uint32, 10*count)...)
	for i := range count {
		v := m.Vertices[i*stride:]
		for j := range 10 {
			f := float32(1)
			if j < 6 {
				f = v[j]
			} else if m.Format == gfx.MeshPosNormalUVTangentUV1Color {
				f = v[j+8]
			}
			words[base+10*i+j] = math.Float32bits(f)
		}
	}
	ranges := m.Submeshes
	if len(ranges) == 0 {
		ranges = []gfx.IndexRange{{Count: uint32(len(m.Indices))}}
	}
	parts := make([]meshPart, 0, len(ranges))
	local := make([]uint8, count) // 1-based local vertex index, reused across groups
	var total uint64
	for _, part := range ranges {
		end := uint64(part.First) + uint64(part.Count)
		total += uint64(part.Count)
		if end > uint64(len(m.Indices)) || part.Count == 0 || part.Count%3 != 0 || total > 3<<22 {
			return nil, nil, fmt.Errorf("meshshader: invalid submesh range")
		}
		start := len(words)
		indices := m.Indices[part.First:end]
		var groups uint32
		for len(indices) != 0 {
			if groups == 65535 {
				return nil, nil, fmt.Errorf("meshshader: more than 65535 workgroups in a submesh")
			}
			if len(words) > (1<<28)-clusterWords {
				return nil, nil, fmt.Errorf("meshshader: scene exceeds 1 GiB")
			}
			n := len(words)
			words = append(words, make([]uint32, clusterWords)...)
			record := words[n:]
			consumed := packCluster(record, local, indices)
			clusterBounds(record, m.Vertices, stride)
			indices = indices[consumed:]
			groups++
		}
		parts = append(parts, meshPart{uint32(base), uint32(start), groups})
	}
	return words, parts, nil
}

// Preserve the index order supplied by the asset baker. The mesh shader
// accepts up to 64 vertices and 64 triangles, even for meshes baked with
// larger clusters. A triangle that doesn't fit starts the next group.
func packCluster(record []uint32, local []uint8, indices []uint32) int {
	var vertices, triangles int
group:
	for triangles < 64 && 3*triangles < len(indices) {
		before := vertices
		var tri uint32
		for j, id := range indices[3*triangles:][:3] {
			if local[id] == 0 {
				if vertices == 64 {
					// Undo the unfinished triangle, including its new IDs.
					for _, v := range record[2+before : 2+vertices] {
						local[v] = 0
					}
					vertices = before
					break group
				}
				record[2+vertices] = id
				vertices++
				local[id] = uint8(vertices)
			}
			tri |= uint32(local[id]-1) << uint(8*j)
		}
		record[66+triangles] = tri
		triangles++
	}
	for _, id := range record[2 : 2+vertices] {
		local[id] = 0
	}
	record[0], record[1] = uint32(vertices), uint32(triangles)
	return 3 * triangles
}

// Compute a conservative sphere around the float32 centre the shader
// actually reads. Large coordinates must not overflow intermediate sums.
func clusterBounds(record []uint32, vertices []float32, stride int) {
	ids := record[2 : 2+record[0]]
	start := int(ids[0]) * stride
	lo := [3]float32(vertices[start : start+3])
	hi := lo
	for _, id := range ids[1:] {
		v := vertices[int(id)*stride:]
		for k := range 3 {
			lo[k] = min(lo[k], v[k])
			hi[k] = max(hi[k], v[k])
		}
	}
	var center [3]float64
	for k := range center {
		c := float32((float64(lo[k]) + float64(hi[k])) * .5)
		center[k] = float64(c)
		record[130+k] = math.Float32bits(c)
	}
	var r2 float64
	for _, id := range ids {
		v := vertices[int(id)*stride:]
		x, y, z := float64(v[0])-center[0], float64(v[1])-center[1], float64(v[2])-center[2]
		r2 = max(r2, x*x+y*y+z*z)
	}
	r := math.Sqrt(r2)
	radius := float32(r)
	if float64(radius) < r {
		radius = math.Nextafter32(radius, float32(math.Inf(1)))
	}
	record[133] = math.Float32bits(radius)
}
