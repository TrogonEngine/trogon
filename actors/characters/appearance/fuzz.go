package appearance

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// FuzzRegion changes the down around a place on the face. It fades out
// towards its radius. Later regions work on what earlier ones left.
type FuzzRegion struct {
	Center          vec
	Radius          float32
	Density, Length float32 // factors at the centre: 0 for bare lips, 2 for thick cheeks
}

// FuzzStyle describes the short fine hair on skin. The zero value gets the
// defaults in the comments.
type FuzzStyle struct {
	CastShadows bool    // include tapered strands in the light's shadow map
	Density     float32 // hairs per cm², 90
	Length      float32 // metres, .0015
	Radius      float32 // of a hair at its root in metres, .00001
	Lift        float32 // from 0 flat on the skin to 1 upright, .45
	Flow        vec     // the way the hair lies, down
	Color       vec     // linear, a fair brown
	Regions     []FuzzRegion
	// Map scales the density with red and the length with green, by the
	// face's first UVs. It is linear RGBA8 of one mip level or more.
	Map  *gfx.TextureData
	Seed uint64
}

// maxFuzz bounds the hairs of one mesh, at six vertices each.
const maxFuzz = 250_000

const fuzzRings = 2 // points along a hair after its root

// Fuzz grows peach fuzz on a face: a mesh of hairs that follows the skin and
// the expressions of the face, as it copies their joints and morph targets.
// Draw it with the face's transform, palette and weights. It has coarser
// levels with fewer hairs, which the renderer picks.
func Fuzz(face *gfx.MeshData, style FuzzStyle) (*gfx.MeshData, gfx.MaterialDesc, error) {
	fail := func(what string) (*gfx.MeshData, gfx.MaterialDesc, error) {
		return nil, gfx.MaterialDesc{}, fmt.Errorf("appearance: fuzz: %s", what)
	}
	orElse := func(v *float32, d float32) {
		if *v == 0 {
			*v = d
		}
	}
	orElse(&style.Density, 90)
	orElse(&style.Length, .0015)
	orElse(&style.Radius, .00001)
	orElse(&style.Lift, .45)
	if style.Flow == (vec{}) {
		style.Flow = vec{0, -1, 0}
	}
	if style.Color == (vec{}) {
		style.Color = vec{.42, .29, .18}
	}
	if !(style.Density > 0 && style.Density <= 2000) || !(style.Length > 0 && style.Length <= .05) || !(style.Radius > 0 && style.Radius <= .001) ||
		!(style.Lift > 0 && style.Lift <= 1) || !bounded(style.Flow) || !(style.Flow.Len() > 1e-6) {
		return fail("invalid style")
	}
	for _, c := range style.Color {
		if !(c >= 0 && c <= 1) {
			return fail("invalid colour")
		}
	}
	for _, g := range style.Regions {
		if !bounded(g.Center) || !(g.Radius > 0 && g.Radius < 1e4) || !(g.Density >= 0 && g.Density <= 100) || !(g.Length >= 0 && g.Length <= 10) {
			return fail("invalid region")
		}
	}
	if m := style.Map; m != nil && (face == nil || face.Format == gfx.MeshPosNormal || m.Format != gfx.FormatRGBA8Unorm || m.Width == 0 || m.Height == 0 || len(m.Mips) == 0 || uint64(len(m.Mips[0])) != 4*uint64(m.Width)*uint64(m.Height)) {
		return fail("the map must be linear RGBA8, on a face with UVs")
	}
	stride := 0
	if face != nil {
		stride = face.Format.Floats()
	}
	if face == nil || len(face.Vertices) == 0 || len(face.Vertices)%stride != 0 || len(face.Indices)%3 != 0 || len(face.Skin) != 0 && len(face.Skin) != len(face.Vertices)/stride {
		return fail("invalid face")
	}
	corners := uint32(len(face.Vertices) / stride)
	for _, i := range face.Indices {
		if i >= corners {
			return fail("invalid face")
		}
	}
	at := func(i uint32, k int) vec { return vec(face.Vertices[int(i)*stride+k:][:3]) }
	hairs, err := style.roots(face, stride, at)
	if err != nil {
		return nil, gfx.MaterialDesc{}, err
	}
	if len(hairs) == 0 {
		return fail("no hair grows on this face")
	}
	mat := fuzzMaterial(style.Color)
	mat.NoCastShadows = !style.CastShadows
	return growFuzz(face, hairs, &style, stride, at), mat, nil
}

func fuzzMaterial(color vec) gfx.MaterialDesc {
	return gfx.MaterialDesc{Label: "fuzz", Shader: gfx.ShaderFuzz, Alpha: gfx.AlphaBlend, DoubleSided: true, NoCastShadows: true,
		Params: gfx.MaterialParams{BaseColor: color.Vec4(1), Roughness: .62}}
}

type fuzzHair struct {
	corner [3]uint32
	share  vec
	length float32
	rank   float32 // the higher, the sooner it is left out
	twist  vec
}

// roots scatters hairs evenly over the skin and keeps the share that the
// regions and the map want.
func (s *FuzzStyle) roots(face *gfx.MeshData, stride int, at func(uint32, int) vec) ([]fuzzHair, error) {
	most := float32(1)
	for _, g := range s.Regions {
		most *= max(1, g.Density)
	}
	per := float64(s.Density) * 1e4 * float64(most)
	var hairs []fuzzHair
	state := s.Seed ^ 0x9e3779b97f4a7c15
	random := func() float32 { // splitmix64
		state += 0x9e3779b97f4a7c15
		z := state
		z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
		z = (z ^ z>>27) * 0x94d049bb133111eb
		return float32((z^z>>31)>>40) / (1 << 24)
	}
	var due float64
	for i := 0; i < len(face.Indices); i += 3 {
		c := [3]uint32(face.Indices[i:])
		a, b, d := at(c[0], 0), at(c[1], 0), at(c[2], 0)
		area := float64(b.Sub(a).Cross(d.Sub(a)).Len()) / 2
		if !(area >= 0 && area < 1e6) {
			return nil, fmt.Errorf("appearance: fuzz: invalid face")
		}
		// The rest of small triangles adds up.
		due += area * per
		if due > 1<<26 {
			return nil, fmt.Errorf("appearance: fuzz: too many hairs")
		}
		for ; due >= 1; due-- {
			u, v := random(), random()
			if u+v > 1 {
				u, v = 1-u, 1-v
			}
			h := fuzzHair{corner: c, share: vec{1 - u - v, u, v}, rank: random(), twist: vec{random() - .5, random() - .5, random() - .5}}
			chance := random() * most
			density, length := s.grown(face, stride, &h, a.Mul(h.share[0]).Add(b.Mul(u)).Add(d.Mul(v)))
			h.length = length * s.Length * (.65 + .7*random())
			if chance >= density || h.length < s.Length*.05 {
				continue
			}
			if hairs = append(hairs, h); len(hairs) > maxFuzz {
				return nil, fmt.Errorf("appearance: fuzz: more than %d hairs", maxFuzz)
			}
		}
	}
	slices.SortStableFunc(hairs, func(a, b fuzzHair) int { return cmp.Compare(a.rank, b.rank) })
	return hairs, nil
}

func (s *FuzzStyle) grown(face *gfx.MeshData, stride int, h *fuzzHair, p vec) (density, length float32) {
	density, length = 1, 1
	for _, g := range s.Regions {
		t := p.Sub(g.Center).Len() / g.Radius
		if t >= 1 {
			continue
		}
		w := min(1, 2-2*t) // whole up to half of the radius
		w = w * w * (3 - 2*w)
		density *= 1 + (g.Density-1)*w
		length *= 1 + (g.Length-1)*w
	}
	if m := s.Map; m != nil {
		var uv mgl32.Vec2
		for k, c := range h.corner {
			uv = uv.Add(mgl32.Vec2(face.Vertices[int(c)*stride+6:][:2]).Mul(h.share[k]))
		}
		texel := func(v float32, n uint32) int {
			f := float64(v) - math.Floor(float64(v))
			return min(int(n)-1, int(f*float64(n)))
		}
		px := m.Mips[0][4*(texel(uv[1], m.Height)*int(m.Width)+texel(uv[0], m.Width)):]
		density *= float32(px[0]) / 255
		length *= float32(px[1]) / 255
	}
	return density, length
}

func growFuzz(face *gfx.MeshData, hairs []fuzzHair, s *FuzzStyle, stride int, at func(uint32, int) vec) *gfx.MeshData {
	const points = 2 * (fuzzRings + 1)
	out := &gfx.MeshData{Label: "fuzz", Format: gfx.MeshPosNormalUVTangent}
	flow := s.Flow.Normalize()
	for i := range hairs {
		h := &hairs[i]
		var p, n vec
		for k, c := range h.corner {
			p, n = p.Add(at(c, 0).Mul(h.share[k])), n.Add(at(c, 3).Mul(h.share[k]))
		}
		if n.LenSqr() < 1e-12 {
			n = vec{0, 1, 0}
		}
		n = n.Normalize()
		lie := flow.Add(h.twist.Mul(.8))
		lie = lie.Sub(n.Mul(lie.Dot(n)))
		if lie.LenSqr() < 1e-6 {
			lie = n.Cross(vec{1, 0, .3})
		}
		way := n.Mul(s.Lift * (1.6 + h.twist[1])).Add(lie.Normalize().Mul(1.05 - s.Lift)).Normalize()
		first := uint32(len(out.Vertices) / 12)
		for k := range fuzzRings + 1 {
			t := float32(k) / fuzzRings
			for _, side := range [2]float32{1, -1} {
				out.Vertices = append(out.Vertices, p[0], p[1], p[2], n[0], n[1], n[2], t, side*s.Radius, way[0], way[1], way[2], h.rank)
			}
			if k > 0 {
				a := first + uint32(2*k)
				out.Indices = append(out.Indices, a-2, a-1, a+1, a-2, a+1, a)
			}
			p = p.Add(way.Mul(h.length / fuzzRings))
			way = way.Add(lie.Normalize().Mul(.28)).Normalize() // it bends over
		}
		if len(face.Skin) != 0 {
			w := blendInfluences(face.Skin, h)
			for range points {
				out.Skin = append(out.Skin, w)
			}
		}
	}
	// A level holds the hairs that ShaderFuzz can still show where a pixel
	// has the size of its error. They come first.
	for _, share := range []float32{.25, .0625} {
		n := 0
		for n < len(hairs) && hairs[n].rank < share {
			n++
		}
		if n == 0 || len(hairs) < 2000 {
			break
		}
		out.LODs = append(out.LODs, gfx.MeshLOD{Indices: out.Indices[:n*fuzzRings*6], Error: gfx.FuzzPixel * 1.2 / share})
	}
	for _, m := range face.Morphs {
		out.Morphs = append(out.Morphs, fuzzMorph(&m, hairs, points))
	}
	return out
}

// blendInfluences is what a point inside a triangle follows.
func blendInfluences(skin []gfx.Influence, h *fuzzHair) gfx.Influence {
	type part struct {
		joint  uint16
		weight float32
	}
	var parts []part
	for k, c := range h.corner {
		in := &skin[c]
	next:
		for j, w := range in.Weights {
			if w *= h.share[k]; w <= 0 {
				continue
			}
			for i := range parts {
				if parts[i].joint == in.Joints[j] {
					parts[i].weight += w
					continue next
				}
			}
			parts = append(parts, part{in.Joints[j], w})
		}
	}
	slices.SortStableFunc(parts, func(a, b part) int { return cmp.Compare(b.weight, a.weight) })
	parts = parts[:min(4, len(parts))]
	var sum float32
	for _, p := range parts {
		sum += p.weight
	}
	var out gfx.Influence
	for i, p := range parts {
		out.Joints[i], out.Weights[i] = p.joint, p.weight/sum
	}
	return out
}

// fuzzMorph moves whole hairs with the skin under them.
func fuzzMorph(m *gfx.MorphTarget, hairs []fuzzHair, points int) gfx.MorphTarget {
	index := make(map[uint32]int, len(m.Vertices))
	for i, v := range m.Vertices {
		index[v] = i
	}
	var out gfx.MorphTarget
	mix := func(from [][3]float32, h *fuzzHair) (sum vec) {
		for k, c := range h.corner {
			if i, ok := index[c]; ok && len(from) != 0 {
				sum = sum.Add(vec(from[i]).Mul(h.share[k]))
			}
		}
		return sum
	}
	for i := range hairs {
		p, n := mix(m.Position, &hairs[i]), mix(m.Normal, &hairs[i])
		if p == (vec{}) && n == (vec{}) {
			continue
		}
		for k := range points {
			out.Vertices = append(out.Vertices, uint32(i*points+k))
			out.Position = append(out.Position, p)
			if len(m.Normal) != 0 {
				out.Normal = append(out.Normal, n)
			}
		}
	}
	return out
}
