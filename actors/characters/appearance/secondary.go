// Package appearance builds skinned grooms, clothing and face controls
// for the same scene geometry used by the camera, shadows and ray queries.
package appearance

import (
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type vec = mgl32.Vec3

func bounded(v vec) bool { return v.LenSqr() < 1e10 }

type link struct {
	a, b int
	rest float32
}

// Rig is a patch of pinned and free control points, in attachment space.
// Keep a separate Motion per actor. A Rig can be shared across actors.
type Rig struct {
	rest   []vec
	pinned []bool
	links  []link
}

func (r *Rig) connect(a, b int) {
	r.links = append(r.links, link{a, b, r.rest[a].Sub(r.rest[b]).Len()})
}
func (r *Rig) point(v vec, fixed bool) int {
	r.rest = append(r.rest, v)
	r.pinned = append(r.pinned, fixed)
	return len(r.rest) - 1
}

type Collider struct {
	Center vec
	Radius float32
}

// Capsule follows a bone in the rig's local coordinates.
type Capsule struct {
	A, B   vec
	Radius float32
}

// Forces is sampled once per tick. Include attachment inertia in Acceleration.
type Forces struct {
	Acceleration, Wind vec
	Drag, Stiffness    float32
	Colliders          []Collider
	Capsules           []Capsule
}
type Motion struct {
	rig               *Rig
	current, previous []vec
}

func (r *Rig) Bind() *Motion { return &Motion{r, slices.Clone(r.rest), slices.Clone(r.rest)} }
func (m *Motion) Reset()     { copy(m.current, m.rig.rest); copy(m.previous, m.rig.rest) }

// Advance integrates 60 Hz Verlet steps, projects edge constraints and
// resolves spheres and capsules around the head or body. Anchors follow the attachment.
func (m *Motion) Advance(steps int, f Forces) error {
	if steps < 0 || steps > 240 || !bounded(f.Acceleration) || !bounded(f.Wind) || !(f.Drag >= 0 && f.Drag <= 1 && f.Stiffness >= 0 && f.Stiffness <= 1) {
		return fmt.Errorf("appearance: invalid time or forces")
	}
	for _, c := range f.Colliders {
		if !(c.Radius > 0 && c.Radius < 1000) || !bounded(c.Center) {
			return fmt.Errorf("appearance: invalid collider")
		}
	}
	for _, c := range f.Capsules {
		if !bounded(c.A) || !bounded(c.B) || !(c.Radius > 0 && c.Radius < 1000) {
			return fmt.Errorf("appearance: invalid capsule")
		}
	}
	r := m.rig
	for range steps {
		for i, v := range m.current {
			if r.pinned[i] {
				continue
			}
			move := v.Sub(m.previous[i]).Mul(1 - f.Drag).Add(f.Wind.Add(f.Acceleration).Mul(1.0 / 3600)).Add(r.rest[i].Sub(v).Mul(f.Stiffness))
			m.previous[i], m.current[i] = v, v.Add(move)
		}
		for range 6 {
			for _, l := range r.links {
				a, b := l.a, l.b
				if r.pinned[a] && r.pinned[b] {
					continue
				}
				diff := m.current[b].Sub(m.current[a])
				length := diff.Len()
				if length < 1e-8 {
					continue
				}
				shift := diff.Mul((length - l.rest) / length)
				if !r.pinned[a] && !r.pinned[b] {
					shift = shift.Mul(.5)
				}
				if !r.pinned[a] {
					m.current[a] = m.current[a].Add(shift)
				}
				if !r.pinned[b] {
					m.current[b] = m.current[b].Sub(shift)
				}
			}
			for _, c := range f.Colliders {
				m.resolve(Capsule{c.Center, c.Center, c.Radius})
			}
			for _, c := range f.Capsules {
				m.resolve(c)
			}
		}
	}
	return nil
}

func (m *Motion) resolve(c Capsule) {
	axis := c.B.Sub(c.A)
	for i, v := range m.current {
		if m.rig.pinned[i] {
			continue
		}
		center := c.A
		if axis.LenSqr() > 1e-12 {
			center = center.Add(axis.Mul(min(1, max(0, v.Sub(c.A).Dot(axis)/axis.LenSqr()))))
		}
		d := v.Sub(center)
		if d.LenSqr() >= c.Radius*c.Radius {
			continue
		}
		if d.LenSqr() < 1e-12 {
			d = vec{0, 0, 1}
			if axis.LenSqr() > 1e-12 {
				n := axis.Normalize()
				if n[2] > .9 || n[2] < -.9 {
					d = vec{1, 0, 0}
				}
				d = d.Sub(n.Mul(n.Dot(d)))
			}
		}
		m.current[i] = center.Add(d.Normalize().Mul(c.Radius))
	}
}

// Palette submits only joint deltas. The renderer skins the resident mesh.
func (m *Motion) Palette(p *gfx.FramePacket) (uint32, error) {
	if len(m.current) == 0 || len(m.current) > gfx.MaxPaletteJoints || len(p.Joints)+len(m.current) > gfx.MaxFrameJoints {
		return 0, fmt.Errorf("appearance: joint budget exhausted")
	}
	id, joints := p.AddPalette(len(m.current))
	for i, v := range m.current {
		d := v.Sub(m.rig.rest[i])
		joints[i] = mgl32.Translate3D(d[0], d[1], d[2])
	}
	return id, nil
}
func vertex(m *gfx.MeshData, point, normal, tangent vec, u, v float32, index int) uint32 {
	id := uint32(len(m.Skin))
	m.Vertices = append(m.Vertices, point[0], point[1], point[2], normal[0], normal[1], normal[2], u, v, tangent[0], tangent[1], tangent[2], 1)
	m.Skin = append(m.Skin, gfx.Influence{Joints: [4]uint16{uint16(index)}, Weights: [4]float32{1}})
	return id
}

// Cloth builds a top-pinned sheet with structural and diagonal shear links.
func Cloth(cols, rows int, width, height float32) (*gfx.MeshData, *Rig, error) {
	if cols < 2 || rows < 2 || cols > 128 || rows > 128 || cols*rows > gfx.MaxPaletteJoints || !(width > 0 && height > 0 && width < 100 && height < 100) {
		return nil, nil, fmt.Errorf("appearance: invalid cloth patch")
	}
	r := &Rig{}
	m := &gfx.MeshData{Label: "cloth", Format: gfx.MeshPosNormalUVTangent}
	for y := range rows {
		for x := range cols {
			u, v := float32(x)/float32(cols-1), float32(y)/float32(rows-1)
			pos := vec{(u - .5) * width, -v * height, 0}
			i := r.point(pos, y == 0)
			k := vertex(m, pos, vec{0, 0, 1}, vec{1, 0, 0}, u, v, i)
			if x > 0 {
				r.connect(i-1, i)
			}
			if y > 0 {
				r.connect(i-cols, i)
			}
			if x > 0 && y > 0 {
				r.connect(i-cols-1, i)
				r.connect(i-cols, i-1)
				a := k - uint32(cols) - 1
				m.Indices = append(m.Indices, a, k-1, k, a, k, a+1)
			}
		}
	}
	return m, r, nil
}

type Detail uint8

const (
	Strands Detail = iota
	Cards
	Proxy
)

// Crowd selects one representation for the camera, shadows and rays.
// Use Update before sampling animation. A level change refreshes immediately.
type Crowd struct {
	Level Detail
	last  uint64
	ready bool
}

func (c *Crowd) Update(pixelsPerMetre float32, tick uint64) bool {
	level := Strands
	if pixelsPerMetre < 160 {
		level = Cards
	}
	if pixelsPerMetre < 32 {
		level = Proxy
	}
	if c.ready {
		if c.Level == Strands && pixelsPerMetre >= 144 {
			level = Strands
		}
		if c.Level == Cards && pixelsPerMetre >= 29 && pixelsPerMetre < 176 {
			level = Cards
		}
		if c.Level == Proxy && pixelsPerMetre < 36 {
			level = Proxy
		}
		if c.Level == level && tick >= c.last && tick-c.last < 1<<level {
			return false
		}
	}
	c.Level, c.last, c.ready = level, tick, true
	return true
}

// Pose maps artist controls to mesh morphs and paired corrective shapes.
type Pose struct {
	Controls    []float32
	Corrections []Corrective
}
type Corrective struct {
	A, B, Target int
	Weight       float32
}

func (f Pose) Apply(p *gfx.FramePacket) (gfx.MorphRange, error) {
	for _, v := range f.Controls {
		if !(v >= 0 && v <= 1) {
			return gfx.MorphRange{}, fmt.Errorf("appearance: pose outside [0,1]")
		}
	}
	values := slices.Clone(f.Controls)
	for _, c := range f.Corrections {
		if min(c.A, c.B, c.Target) < 0 || max(c.A, c.B, c.Target) >= len(values) || !(math.Abs(float64(c.Weight)) <= 4) {
			return gfx.MorphRange{}, fmt.Errorf("appearance: invalid corrective")
		}
		values[c.Target] = max(-1, min(1, values[c.Target]+f.Controls[c.A]*f.Controls[c.B]*c.Weight))
	}
	return p.AddMorphs(values), nil
}

// ProjectedSize takes the largest pixels per metre across the views, so a
// spectator camera cannot lose detail when a second camera zooms out.
func ProjectedSize(views []gfx.View, at vec) float32 {
	if len(views) == 0 {
		return math.MaxFloat32
	}
	var most float32
	for _, v := range views {
		h := v.Height
		if h == 0 {
			h = 1080
		}
		pixels := mgl32.Abs(v.Proj[5]) * float32(h) * .5
		if v.Proj[15] == 0 {
			pixels /= max(.01, v.View.Mul4x1(at.Vec4(1)).Vec3().Len())
		}
		most = max(most, pixels)
	}
	return most
}

// Wardrobe stores matching near, card and distant parts. Each prototype
// uses a local transform. An empty slot omits a part at that distance.
// Select proxy materials with NoCastShadows when the proxy should not cast.
type Wardrobe [3][]gfx.Instance

// Append selects geometry once, before the renderer extracts its shadow
// and ray casters. animate updates the pose cache only on scheduled ticks,
// while bind attaches the cached palette and morphs to this packet.
func (c *Crowd) Append(p *gfx.FramePacket, root mgl32.Mat4, w Wardrobe, animate func(Detail), bind func(Detail, []gfx.Instance)) {
	if c.Update(ProjectedSize(p.Views, root.Col(3).Vec3())*root.Col(0).Vec3().Len(), p.Tick) && animate != nil {
		animate(c.Level)
	}
	first := len(p.Instances)
	p.Instances = append(p.Instances, w[c.Level]...)
	parts := p.Instances[first:]
	for i := range parts {
		parts[i].Transform = root.Mul4(parts[i].Transform)
	}
	if bind != nil {
		bind(c.Level, parts)
	}
}
