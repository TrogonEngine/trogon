package scene3d

import (
	"errors"
	"math"
	"slices"
)

// Primitive is the topology before rasterization. A strip runs through the
// indices in order. A loop adds a final segment back to the first index.
type Primitive uint8

const (
	TriangleList Primitive = iota
	PointList
	LineList
	LineLoop
	LineStrip
)

func (p Primitive) String() string {
	if p > LineStrip {
		return "unknown"
	}
	return [...]string{"triangles", "points", "lines", "lineLoop", "lineStrip"}[p]
}

func (g *Geometry) Primitive() Primitive { return g.primitive }

// Points and Lines count the source primitives, excluding any triangles
// the rasterizer uses to give them a width on the screen.
func (g *Geometry) Points() int {
	if g.primitive == PointList {
		return len(g.indices)
	}
	return 0
}

func (g *Geometry) Lines() int {
	switch g.primitive {
	case LineList:
		return len(g.indices) / 2
	case LineLoop:
		return len(g.indices)
	case LineStrip:
		return len(g.indices) - 1
	}
	return 0
}

// NewPrimitive builds indexed points, lines, or triangles. A nil index
// list uses each vertex once in order. Optional colors are linear RGBA.
func NewPrimitive(mode Primitive, positions []Vec3, colors []Color, indices []uint32) (*Geometry, error) {
	if indices == nil {
		indices = make([]uint32, len(positions))
		for i := range indices {
			indices[i] = uint32(i)
		}
	}
	if len(colors) != 0 && len(colors) != len(positions) {
		return nil, errors.New("scene3d: invalid primitive color count")
	}
	var g *Geometry
	var err error
	if mode == TriangleList {
		g, err = Triangles(positions, nil, nil, indices)
	} else {
		g, err = primitiveGeometry(mode, positions, nil, nil, indices)
	}
	if err != nil {
		return nil, err
	}
	if len(colors) != 0 {
		g.colors = make([][4]float32, len(colors))
		for i, c := range colors {
			for _, v := range c {
				if !finite(v) {
					return nil, errors.New("scene3d: non-finite vertex color")
				}
			}
			g.colors[i] = c
		}
	}
	return g, nil
}

func primitiveGeometry(mode Primitive, positions, normals []Vec3, uv []Vec2, indices []uint32) (*Geometry, error) {
	n := len(positions)
	if mode < PointList || mode > LineStrip || n == 0 || len(indices) == 0 || (mode != PointList && len(indices) < 2) || (mode == LineList && len(indices)%2 != 0) || (len(normals) != 0 && len(normals) != n) || (len(uv) != 0 && len(uv) != n) {
		return nil, errors.New("scene3d: invalid point or line primitive")
	}
	for _, j := range indices {
		if uint64(j) >= uint64(n) {
			return nil, errors.New("scene3d: primitive index out of bounds")
		}
	}
	g := &Geometry{primitive: mode, vertices: make([]float32, 0, n*stride), indices: slices.Clone(indices)}
	for i, p := range positions {
		normal, st := Vec3{0, 0, 1}, Vec2{}
		if len(normals) > 0 {
			normal = normals[i]
		}
		if len(uv) > 0 {
			st = uv[i]
		}
		if !finite(p[0]) || !finite(p[1]) || !finite(p[2]) || !finite(normal.LenSqr()) || !finite(st[0]) || !finite(st[1]) {
			return nil, errors.New("scene3d: invalid primitive attribute")
		}
		g.vertex(p, normal, st, Vec3{1, 0, 0}, 1)
	}
	return g, nil
}

func (g *Geometry) endpoints(i int) (uint32, uint32) {
	switch g.primitive {
	case PointList:
		return g.indices[i], g.indices[i]
	case LineList:
		return g.indices[i*2], g.indices[i*2+1]
	}
	return g.indices[i], g.indices[(i+1)%len(g.indices)]
}

// Adjacent corners (j and j^1) always refer to opposite endpoints.
func (g *Geometry) corners(i int) [4]uint32 {
	a, b := g.endpoints(i)
	return [4]uint32{a, b, b, a}
}

type primitiveKey struct {
	src    *Material
	points bool
}

// Derive an unlit material without mutating a shared triangle material.
// Both backends use the same point diameter / line width, in framebuffer
// pixels. A negative internal size selects the line projection.
func (k primitiveKey) surface() (*Material, error) {
	m := k.src
	size := float32(4)
	if k.points {
		if m.PointSize > 0 {
			size = m.PointSize
		}
	} else {
		size = -2
		if m.LineWidth > 0 {
			size = -m.LineWidth
		}
	}
	out := &Material{Base: m.Base, BaseMap: m.BaseMap, View: m.View, Blend: m.Blend, AlphaCutoff: m.AlphaCutoff, Unlit: true, DoubleSided: true, screenSize: size, secondary: m.secondary & 1}
	out.Samplers[MapBase] = m.Samplers[MapBase]
	out.Transforms[MapBase] = m.Transforms[MapBase]
	return out, nil
}

// By expanding at upload time a camera move only updates the view matrix.
// Rigid lines store a local direction and signed side. Skinned lines
// store the other endpoint and its weights instead. The vertex shader
// projects the direction even when an endpoint lies behind the eye.
func (g *Geometry) drawBuffers() (vertices []float32, indices []uint32, width int) {
	if g.primitive == TriangleList {
		vertices, width = g.interleaved()
		return vertices, g.indices, width
	}
	width = stride
	if g.colors != nil || g.uv1 != nil {
		width += 6
	}
	count := g.Points() + g.Lines()
	vertices = make([]float32, 4*width*count)
	indices = make([]uint32, 6*count)
	corners := [4]Vec2{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}}
	for i := range count {
		ids := g.corners(i)
		direction := g.point(ids[1]).Sub(g.point(ids[0]))
		for j, id := range ids {
			v := vertices[(4*i+j)*width:][:width]
			copy(v, g.vertices[int(id)*stride:][:stride])
			if g.pairedSkin() {
				peer := ids[j^1]
				p := g.point(peer)
				copy(v[3:6], p[:])
				copy(v[8:12], g.influences[peer].Weights[:])
			} else {
				copy(v[3:6], direction[:])
				c := corners[j]
				v[8], v[9], v[10], v[11] = c[0], c[1], 0, 1
			}
			if width > stride {
				if g.uv1 != nil {
					copy(v[12:14], g.uv1[id][:])
				}
				if g.colors != nil {
					copy(v[14:], g.colors[id][:])
				} else {
					v[14], v[15], v[16], v[17] = 1, 1, 1, 1
				}
			}
		}
		start := uint32(i * 4)
		for j, k := range [6]uint32{0, 1, 2, 0, 2, 3} {
			indices[6*i+j] = start + k
		}
	}
	return
}

func (stats *Stats) addGeometry(g *Geometry, count int) {
	if !g.continuation {
		stats.Instances += count
	}
	stats.Triangles += count * g.Triangles()
	stats.Points += count * g.Points()
	stats.Lines += count * g.Lines()
}

func absSize(size float32) float32 { return float32(math.Abs(float64(size))) }
