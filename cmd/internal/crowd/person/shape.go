package person

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/content/assets/bake/meshopt"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// shape is a mesh in the making: vertices with a place in a texture, bound
// to joints, and the targets they move towards.
type shape struct {
	name    string
	at      []vec
	normal  []vec
	uv      [][2]float32
	bind    []assets.Influence
	faces   [][3]uint32
	targets []target
}

// target moves every vertex by its delta.
type target struct {
	name string
	move []vec
}

// add appends a surface at one place of a texture. Weights of a vertex come
// from bind.
func (s *shape) add(f surface, uv [2]float32, bind func(vec) assets.Influence) {
	base := uint32(len(s.at))
	for i, p := range f.at {
		s.at, s.normal, s.uv, s.bind = append(s.at, p), append(s.normal, f.normal[i]), append(s.uv, uv), append(s.bind, bind(p))
	}
	for _, t := range f.faces {
		s.faces = append(s.faces, [3]uint32{t[0] + base, t[1] + base, t[2] + base})
	}
}

type influence = assets.Influence

// two shares a vertex between two joints, w for the second.
func two(a, b int, w float64) influence {
	switch {
	case w <= 0.001:
		return influence{Joints: [4]uint16{uint16(a)}, Weights: [4]float32{1}}
	case w >= 0.999:
		return influence{Joints: [4]uint16{uint16(b)}, Weights: [4]float32{1}}
	}
	return influence{Joints: [4]uint16{uint16(a), uint16(b)}, Weights: [4]float32{float32(1 - w), float32(w)}}
}

// only binds everything to one joint.
func only(j int) func(vec) assets.Influence {
	return func(vec) assets.Influence {
		return assets.Influence{Joints: [4]uint16{uint16(j)}, Weights: [4]float32{1}}
	}
}

// limb is a joint with the line and the thickness of what it carries.
type limb struct {
	joint  int
	a, b   vec
	radius float64
}

// among shares a vertex out between the limbs it is on, over about soft
// metres where they meet.
func among(soft float64, limbs ...limb) func(vec) assets.Influence {
	type share struct {
		joint int
		w     float64
	}
	return func(p vec) assets.Influence {
		d, least := make([]float64, len(limbs)), math.Inf(1)
		for i, l := range limbs {
			d[i] = bone(l.a, l.b, l.radius, l.radius)(p)
			least = min(least, d[i])
		}
		var all []share
		for i, l := range limbs {
			w := math.Exp(-(d[i] - least) / soft * 2)
			if k := slices.IndexFunc(all, func(s share) bool { return s.joint == l.joint }); k >= 0 {
				all[k].w = max(all[k].w, w)
			} else {
				all = append(all, share{l.joint, w})
			}
		}
		slices.SortStableFunc(all, func(a, b share) int {
			switch {
			case a.w > b.w:
				return -1
			case a.w < b.w:
				return 1
			}
			return 0
		})
		var in assets.Influence
		sum := 0.0
		for i, s := range all[:min(len(all), 4)] {
			if s.w < .01 {
				break
			}
			in.Joints[i], in.Weights[i] = uint16(s.joint), float32(s.w)
			sum += s.w
		}
		for i := range in.Weights {
			in.Weights[i] /= float32(sum)
		}
		return in
	}
}

// drop removes the vertices that no triangle uses.
func (s *shape) drop() {
	to := make([]uint32, len(s.at))
	for _, f := range s.faces {
		for _, i := range f {
			to[i] = 1
		}
	}
	n := uint32(0)
	for i, used := range to {
		if used == 0 {
			continue
		}
		s.at[n], s.normal[n], s.uv[n], s.bind[n], to[i] = s.at[i], s.normal[i], s.uv[i], s.bind[i], n
		n++
	}
	s.at, s.normal, s.uv, s.bind = s.at[:n], s.normal[:n], s.uv[:n], s.bind[:n]
	for i, f := range s.faces {
		s.faces[i] = [3]uint32{to[f[0]], to[f[1]], to[f[2]]}
	}
}

// normals recomputes normals from the triangles, weighted by angle. Vertices
// at the same place in weld share them.
func normals(at []vec, faces [][3]uint32, weld []int) []vec {
	sum := make([]vec, len(at))
	for _, f := range faces {
		for k := range 3 {
			a, b, c := at[f[k]], at[f[(k+1)%3]], at[f[(k+2)%3]]
			u, v := b.sub(a), c.sub(a)
			n := u.cross(v)
			if n.len() < 1e-14 {
				continue
			}
			w := weld[f[k]]
			sum[w] = sum[w].add(n.unit().mul(math.Atan2(n.len(), u.dot(v))))
		}
	}
	out := make([]vec, len(at))
	for i := range out {
		out[i] = sum[weld[i]].unit()
	}
	return out
}

// mesh bakes the shape with one material and coarser versions of itself. An
// LOD says how far its surface strays. How far its texture does is not known,
// so care multiplies that for what is painted.
func (s *shape) mesh(levels int, care float32) (*assets.Mesh, error) {
	m := &assets.Mesh{Name: s.name, Layout: assets.StandardLayout, VertexCount: uint32(len(s.at)), IndexFormat: assets.Index16}
	if len(s.at) > math.MaxUint16 {
		m.IndexFormat = assets.Index32
	}
	b := assets.AABB{Min: [3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}, Max: [3]float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}}
	pos := make([]float32, 0, 3*len(s.at))
	for i, p := range s.at {
		v, n := p.to32(), s.normal[i].to32()
		side := s.normal[i].cross(vec{0.1, 1, 0.2}).unit().to32() // no normal map, so any will do
		for _, f := range [...]float32{v[0], v[1], v[2], n[0], n[1], n[2], s.uv[i][0], s.uv[i][1], side[0], side[1], side[2], 1} {
			m.Vertices = binary.LittleEndian.AppendUint32(m.Vertices, math.Float32bits(f))
		}
		pos = append(pos, v[0], v[1], v[2])
		for k := range 3 {
			b.Min[k], b.Max[k] = min(b.Min[k], v[k]), max(b.Max[k], v[k])
		}
	}
	var idx []uint32
	for _, f := range s.faces {
		if s.at[f[0]] != s.at[f[1]] && s.at[f[1]] != s.at[f[2]] && s.at[f[2]] != s.at[f[0]] || len(s.targets) > 0 {
			idx = append(idx, f[0], f[1], f[2])
		}
	}
	encode := func(in []uint32) (out []byte) {
		for _, i := range in {
			if m.IndexFormat == assets.Index16 {
				out = binary.LittleEndian.AppendUint16(out, uint16(i))
			} else {
				out = binary.LittleEndian.AppendUint32(out, i)
			}
		}
		return out
	}
	m.Indices = encode(idx)
	m.Submeshes = []assets.Submesh{{IndexCount: uint32(len(idx)), Bounds: b}}
	m.Materials = []assets.GUID{{}}
	m.Bounds = b
	if levels > 1 {
		// A face at rest hides what is in its mouth, and a chain made from it
		// would throw that away. So it is made from one that moves.
		for _, t := range s.targets {
			if t.name == VisemeOpen || t.name == Blink {
				for i, d := range t.move {
					for k := range 3 {
						pos[3*i+k] += float32(d[k] * .7)
					}
				}
			}
		}
		for _, l := range meshopt.LODChain(pos, 3, idx, 40, levels)[1:] {
			m.LODs = append(m.LODs, assets.MeshLOD{Indices: encode(l.Indices), Error: l.Error * care})
		}
	}
	if len(s.targets) > 0 {
		weld := welds(s.at)
		rest := normals(s.at, s.faces, weld)
		for _, t := range s.targets {
			moved := make([]vec, len(s.at))
			for i := range moved {
				moved[i] = s.at[i].add(t.move[i])
			}
			bent := normals(moved, s.faces, weld)
			dp, dn := make([][3]float32, len(s.at)), make([][3]float32, len(s.at))
			for i := range moved {
				if t.move[i].len() > 1e-6 || bent[i].sub(rest[i]).len() > .02 {
					dp[i], dn[i] = t.move[i].to32(), bent[i].sub(rest[i]).to32()
				}
			}
			mt, err := assets.NewMorphTarget(t.name, 0, dp, dn, nil)
			if err != nil {
				return nil, err
			}
			m.Morphs = append(m.Morphs, mt)
		}
	}
	if err := m.Validate(assets.DefaultLimits()); err != nil {
		return nil, fmt.Errorf("person: %w", err)
	}
	return m, nil
}

// welds maps each vertex to the first at its place.
func welds(at []vec) []int {
	first := map[mgl32.Vec3]int{}
	out := make([]int, len(at))
	for i, p := range at {
		k := p.to32()
		j, ok := first[k]
		if !ok {
			j, first[k] = i, i
		}
		out[i] = j
	}
	return out
}
