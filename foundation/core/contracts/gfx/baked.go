package gfx

import (
	"errors"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// BakedMotion holds where every vertex of a mesh is at each step of some
// clips: a crowd's walk, or a cloth or a face simulated elsewhere. The GPU
// reads two steps and blends them, so an instance costs the CPU nothing while
// it plays ([FramePacket.Plays]). Make one with [BakeVertices] or [BakeSkin].
type BakedMotion struct {
	Vertices int
	Clips    []BakedClip
	// Data has [BakedWords] words for each vertex of each step, step after
	// step and clip after clip: the position as three 16-bit fractions of the
	// clip's box, the tangent's turn around the normal, and the normal
	// folded into a square (Meyer et al., "On Floating-Point Normal
	// Vectors", 2010).
	Data []uint32
}

// BakedWords is the size of a vertex in [BakedMotion.Data].
const BakedWords = 3

// BakedClip is one motion of a [BakedMotion].
type BakedClip struct {
	Name string
	// First is its first step and Steps how many it has. Rate is how many
	// steps pass in a second.
	First, Steps uint32
	Rate         float32
	// Loop goes on from the last step to the first. Otherwise the last step
	// holds.
	Loop bool
	// Min and Max are the box the clip stays in.
	Min, Max mgl32.Vec3
}

// Seconds is how long the clip lasts.
func (c *BakedClip) Seconds() float32 {
	if c.Loop {
		return float32(c.Steps) / c.Rate
	}
	return float32(c.Steps-1) / c.Rate
}

// ClipPlay is what an instance of a mesh with a [BakedMotion] does. It stays
// the same while the clip plays on: the time comes from
// [FramePacket.PlaySeconds].
type ClipPlay struct {
	// Clip and Next are clips of the mesh. Blend, from 0 to 1, is the share
	// of Next.
	Clip, Next uint32
	Blend      float32
	// Start and NextStart are where in the clip, in seconds, it is when
	// PlaySeconds is 0. Speed and NextSpeed are the seconds of the clip that
	// pass in a second, also negative or 0.
	Start, NextStart float32
	Speed, NextSpeed float32
}

// AddPlay adds a play and returns its number for [Instance.Play].
func (p *FramePacket) AddPlay(play ClipPlay) uint32 {
	p.Plays = append(p.Plays, play)
	return uint32(len(p.Plays))
}

// VertexStep is where the vertices of a mesh are at one step.
type VertexStep struct {
	Positions, Normals []mgl32.Vec3
	// Tangents may be empty: they then turn along with the normals.
	Tangents []mgl32.Vec3
}

// VertexClip is a motion to bake. Step fills in a step, whose slices have
// room for the mesh's vertices; it is asked for each one twice, in order.
type VertexClip struct {
	Name  string
	Steps int
	Rate  float32
	Loop  bool
	Step  func(i int, out *VertexStep) error
}

// BakeVertices packs clips for the vertices of m.
func BakeVertices(m *MeshData, clips []VertexClip) (*BakedMotion, error) {
	n := len(m.Vertices) / m.Format.Floats()
	b := &BakedMotion{Vertices: n}
	total := uint64(0)
	for i := range clips {
		c := &clips[i]
		if c.Steps < 1 || c.Steps > 1<<20 || !(c.Rate > 0 && c.Rate <= 1000) || c.Step == nil {
			return nil, fmt.Errorf("gfx: baked clip %q has %d steps at %g a second", c.Name, c.Steps, c.Rate)
		}
		total += uint64(c.Steps)
	}
	if n == 0 || total == 0 || total*uint64(n)*BakedWords > math.MaxInt32 {
		return nil, fmt.Errorf("gfx: cannot bake %d steps of %d vertices", total, n)
	}
	b.Data = make([]uint32, 0, int(total)*n*BakedWords)
	step := VertexStep{Positions: make([]mgl32.Vec3, n), Normals: make([]mgl32.Vec3, n), Tangents: make([]mgl32.Vec3, n)}
	rest := step.Tangents
	stride := m.Format.Floats()
	read := func(c *VertexClip, i int) error {
		step.Positions, step.Normals, step.Tangents = step.Positions[:n], step.Normals[:n], rest[:0]
		if err := c.Step(i, &step); err != nil {
			return fmt.Errorf("gfx: baked clip %q, step %d: %w", c.Name, i, err)
		}
		if len(step.Positions) != n || len(step.Normals) != n || len(step.Tangents) != 0 && len(step.Tangents) != n {
			return fmt.Errorf("gfx: baked clip %q, step %d: %d positions, %d normals and %d tangents for %d vertices", c.Name, i,
				len(step.Positions), len(step.Normals), len(step.Tangents), n)
		}
		return nil
	}
	for i := range clips {
		c := &clips[i]
		inf := float32(math.Inf(1))
		out := BakedClip{Name: c.Name, First: uint32(len(b.Data) / BakedWords / n), Steps: uint32(c.Steps), Rate: c.Rate, Loop: c.Loop,
			Min: mgl32.Vec3{inf, inf, inf}, Max: mgl32.Vec3{-inf, -inf, -inf}}
		for k := range c.Steps {
			if err := read(c, k); err != nil {
				return nil, err
			}
			for v, p := range step.Positions {
				for a, x := range p {
					if !(x > -1e18 && x < 1e18) {
						return nil, fmt.Errorf("gfx: baked clip %q, step %d: vertex %d is at %v", c.Name, k, v, p)
					}
					out.Min[a], out.Max[a] = min(out.Min[a], x), max(out.Max[a], x)
				}
			}
		}
		for k := range c.Steps {
			if err := read(c, k); err != nil {
				return nil, err
			}
			for v, p := range step.Positions {
				normal := unitOr(step.Normals[v], mgl32.Vec3{0, 1, 0})
				var tangent mgl32.Vec3
				if len(step.Tangents) != 0 {
					tangent = step.Tangents[v]
				} else if stride >= MeshFullVertexFloats {
					f := m.Vertices[v*stride:]
					tangent = turned(mgl32.Vec3{f[3], f[4], f[5]}, normal, mgl32.Vec3{f[8], f[9], f[10]})
				}
				b.Data = appendBaked(b.Data, &out, p, normal, tangent)
			}
		}
		b.Clips = append(b.Clips, out)
	}
	return b, nil
}

// SkinClip is a skinned motion to bake: Joints matrices a step, as
// [FramePacket.Joints] holds them (with the inverse bind matrices).
type SkinClip struct {
	Name     string
	Rate     float32
	Loop     bool
	Joints   int
	Matrices []mgl32.Mat4
}

// BakeSkin bakes clips of a skinned mesh, and returns the mesh without its
// skin and with the motion. It shares the other slices with m.
func BakeSkin(m *MeshData, clips []SkinClip) (*MeshData, error) {
	stride := m.Format.Floats()
	n := len(m.Vertices) / stride
	if len(m.Skin) != n {
		return nil, errors.New("gfx: baking a skin needs a skinned mesh")
	}
	joints := 0
	for i := range m.Skin {
		for k, w := range m.Skin[i].Weights {
			if w != 0 {
				joints = max(joints, int(m.Skin[i].Joints[k])+1)
			}
		}
	}
	list := make([]VertexClip, len(clips))
	for i := range clips {
		c := &clips[i]
		if c.Joints < joints || len(c.Matrices)%max(c.Joints, 1) != 0 {
			return nil, fmt.Errorf("gfx: skinned clip %q has %d matrices for %d joints, and the mesh needs %d", c.Name, len(c.Matrices), c.Joints, joints)
		}
		list[i] = VertexClip{Name: c.Name, Steps: len(c.Matrices) / c.Joints, Rate: c.Rate, Loop: c.Loop, Step: func(step int, out *VertexStep) error {
			pose := c.Matrices[step*c.Joints:]
			if stride >= MeshFullVertexFloats {
				out.Tangents = out.Tangents[:n]
			}
			for v := range n {
				var t mgl32.Mat4
				for k, w := range m.Skin[v].Weights {
					if w != 0 {
						t = t.Add(pose[m.Skin[v].Joints[k]].Mul(w))
					}
				}
				f := m.Vertices[v*stride:]
				out.Positions[v] = t.Mul4x1(mgl32.Vec4{f[0], f[1], f[2], 1}).Vec3()
				// The cofactors turn a normal without an inverse.
				x, y, z := t.Col(0).Vec3(), t.Col(1).Vec3(), t.Col(2).Vec3()
				nrm := y.Cross(z).Mul(f[3]).Add(z.Cross(x).Mul(f[4])).Add(x.Cross(y).Mul(f[5]))
				if x.Dot(y.Cross(z)) < 0 {
					nrm = nrm.Mul(-1)
				}
				out.Normals[v] = nrm
				if stride >= MeshFullVertexFloats {
					out.Tangents[v] = t.Mul4x1(mgl32.Vec4{f[8], f[9], f[10], 0}).Vec3()
				}
			}
			return nil
		}}
	}
	baked, err := BakeVertices(m, list)
	if err != nil {
		return nil, err
	}
	out := *m
	out.Skin, out.Baked = nil, baked
	return &out, nil
}

// Validate checks a motion for a mesh of so many vertices.
func (b *BakedMotion) Validate(vertices int) error {
	if b.Vertices != vertices || vertices <= 0 || len(b.Clips) == 0 {
		return fmt.Errorf("gfx: a baked motion of %d clips for %d vertices on a mesh of %d", len(b.Clips), b.Vertices, vertices)
	}
	steps := uint64(len(b.Data)) / uint64(vertices) / BakedWords
	if uint64(len(b.Data)) != steps*uint64(vertices)*BakedWords {
		return fmt.Errorf("gfx: a baked motion with %d words for %d vertices", len(b.Data), vertices)
	}
	for i := range b.Clips {
		c := &b.Clips[i]
		if c.Steps == 0 || uint64(c.First)+uint64(c.Steps) > steps || !(c.Rate > 0 && c.Rate <= 1000) {
			return fmt.Errorf("gfx: baked clip %d is steps %d+%d of %d at %g a second", i, c.First, c.Steps, steps, c.Rate)
		}
		for a := range 3 {
			if !(c.Max[a] >= c.Min[a] && c.Max[a]-c.Min[a] < 1e18) {
				return fmt.Errorf("gfx: baked clip %d has the box %v to %v", i, c.Min, c.Max)
			}
		}
	}
	return nil
}

// Bounds is the box all clips stay in.
func (b *BakedMotion) Bounds() (lo, hi mgl32.Vec3) {
	lo, hi = b.Clips[0].Min, b.Clips[0].Max
	for i := range b.Clips {
		for a := range 3 {
			lo[a], hi[a] = min(lo[a], b.Clips[i].Min[a]), max(hi[a], b.Clips[i].Max[a])
		}
	}
	return lo, hi
}

// Find returns the number of the named clip, or -1.
func (b *BakedMotion) Find(name string) int {
	for i := range b.Clips {
		if b.Clips[i].Name == name {
			return i
		}
	}
	return -1
}

// At is where vertex v is, and its normal, at a step of the data. Steps count
// over all clips ([BakedClip.First]).
func (b *BakedMotion) At(clip, step, v int) (position, normal mgl32.Vec3) {
	c := &b.Clips[clip]
	w := b.Data[(step*b.Vertices+v)*BakedWords:]
	position = mgl32.Vec3{float32(w[0] & 0xffff), float32(w[0] >> 16), float32(w[1] & 0xffff)}.Mul(1.0 / 65535)
	for a := range 3 {
		position[a] = c.Min[a] + position[a]*(c.Max[a]-c.Min[a])
	}
	return position, UnfoldNormal(w[2])
}

// UnfoldNormal is the normal in the last word of a vertex of
// [BakedMotion.Data].
func UnfoldNormal(w uint32) mgl32.Vec3 {
	x, y := unpackSnorm(w), unpackSnorm(w>>16)
	n := mgl32.Vec3{x, y, 1 - mgl32.Abs(x) - mgl32.Abs(y)}
	if t := max(-n[2], 0); t > 0 {
		n[0] -= float32(math.Copysign(float64(t), float64(x)))
		n[1] -= float32(math.Copysign(float64(t), float64(y)))
	}
	return n.Normalize()
}

func unpackSnorm(w uint32) float32 { return max(float32(int16(w))/32767, -1) }

func appendBaked(data []uint32, c *BakedClip, p, n, t mgl32.Vec3) []uint32 {
	var q [3]uint32
	for a := range 3 {
		if size := float64(c.Max[a]) - float64(c.Min[a]); size > 0 {
			q[a] = uint32(math.Round(min(max((float64(p[a])-float64(c.Min[a]))/size, 0), 1) * 65535))
		}
	}
	// The tangent is an angle from an axis that follows from the normal
	// (Duff et al., "Building an Orthonormal Basis, Revisited", 2017).
	// The angle runs around a diamond instead of a circle, which takes no
	// trigonometry.
	u, v := normalAxes(n)
	x64, y64 := dot64(t, u), dot64(t, v)
	turn := 0.0
	if size := math.Abs(x64) + math.Abs(y64); size > 0 {
		if turn = 1 - x64/size; y64 < 0 {
			turn = 3 + x64/size
		}
	}
	angle := uint32(math.Round(turn*16384)) & 0xffff

	sum := mgl32.Abs(n[0]) + mgl32.Abs(n[1]) + mgl32.Abs(n[2])
	x, y := n[0]/sum, n[1]/sum
	if n[2] < 0 {
		fx, fy := 1-mgl32.Abs(y), 1-mgl32.Abs(x)
		x, y = float32(math.Copysign(float64(fx), float64(x))), float32(math.Copysign(float64(fy), float64(y)))
	}
	snorm := func(f float32) uint32 {
		return uint32(uint16(int16(math.Round(float64(min(max(f, -1), 1)) * 32767))))
	}
	return append(data, q[0]|q[1]<<16, q[2]|angle<<16, snorm(x)|snorm(y)<<16)
}

// Conversions of the products keep some CPUs from fusing them with a sum, so
// that a bake gives the same bytes everywhere.

func dot64(a mgl32.Vec3, b [3]float64) float64 {
	return float64(float64(a[0])*b[0]) + float64(float64(a[1])*b[1]) + float64(float64(a[2])*b[2])
}

func normalAxes(n mgl32.Vec3) (u, v [3]float64) {
	x, y, s := float64(n[0]), float64(n[1]), 1.0
	if n[2] < 0 {
		s = -1
	}
	a := -1 / (s + float64(n[2]))
	b := float64(float64(x*y) * a)
	return [3]float64{1 + float64(float64(float64(x*x)*a)*s), s * b, -s * x}, [3]float64{b, s + float64(float64(y*y)*a), -y}
}

func unitOr(v, or mgl32.Vec3) mgl32.Vec3 {
	if l := v.Len(); l > 1e-12 && l < 1e18 {
		return v.Mul(1 / l)
	}
	return or
}

// turned moves t by the shortest turn from one normal to another.
func turned(from, to, t mgl32.Vec3) mgl32.Vec3 {
	from = unitOr(from, to)
	axis, c := from.Cross(to), from.Dot(to)
	if c < -.9999 {
		return t
	}
	return t.Mul(c).Add(axis.Cross(t)).Add(axis.Mul(axis.Dot(t) / (1 + c)))
}
