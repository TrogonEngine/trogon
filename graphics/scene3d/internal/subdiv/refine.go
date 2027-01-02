// Package subdiv compiles uniform polygon refinement and limit stencils.
// A plan can be evaluated repeatedly for animation and vertex attributes.
package subdiv

import (
	"context"
	"errors"
	"math"
)

type Edge [2]int

func Pair(a, b int) Edge {
	if a > b {
		return Edge{b, a}
	}
	return Edge{a, b}
}

type Cage struct {
	Vertices int
	Faces    [][]int
	Corners  map[int]float64
	Creases  map[Edge]float64
}

type Options struct {
	Levels           int
	Scheme, Boundary string
	SmoothTriangles  bool
	MaxTriangles     int
}

type Plan struct {
	Cage
	// Source face for each output polygon. Indices stay valid across
	// material boundaries, holes and discontinuous attributes.
	Parent []int
	Hidden []bool
	// Normal indices are per face corner, independent of UV islands.
	Groups      []int
	NormalCount int
	steps       []stencil
}

type side struct{ face, corner int }
type link struct {
	ends  Edge
	sides [2]side
	count int
	sharp float64
}
type vertex struct {
	edges   []int
	corners []side
	sharp   float64
}
type topology struct {
	Cage
	edges     []link
	vertices  []vertex
	faceEdges [][]int
}

func connect(ctx context.Context, m Cage, boundary string) (*topology, error) {
	t := &topology{Cage: m, vertices: make([]vertex, m.Vertices), faceEdges: make([][]int, len(m.Faces))}
	lookup := map[Edge]int{}
	for f, face := range m.Faces {
		if f%1024 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		ids := make([]int, len(face))
		t.faceEdges[f] = ids
		for i, a := range face {
			b := face[(i+1)%len(face)]
			if a < 0 || b < 0 || a >= m.Vertices || b >= m.Vertices || a == b {
				return nil, errors.New("invalid subdivision edge")
			}
			if v := t.vertices[a].corners; len(v) > 0 && v[len(v)-1].face == f {
				return nil, errors.New("repeated vertex in subdivision face")
			}
			key := Pair(a, b)
			j, ok := lookup[key]
			if !ok {
				j = len(t.edges)
				lookup[key] = j
				t.edges = append(t.edges, link{ends: key, sharp: m.Creases[key]})
				t.vertices[a].edges = append(t.vertices[a].edges, j)
				t.vertices[b].edges = append(t.vertices[b].edges, j)
			}
			e := &t.edges[j]
			s := side{f, i}
			if e.count < 2 {
				e.sides[e.count] = s
			}
			e.count++
			ids[i] = j
			t.vertices[a].corners = append(t.vertices[a].corners, s)
		}
	}
	for key := range m.Creases {
		if _, ok := lookup[key]; !ok {
			return nil, errors.New("crease does not follow a mesh edge")
		}
	}
	for i := range t.edges {
		e := &t.edges[i]
		if e.count != 2 {
			e.sharp = 10
		}
	}
	for i := range t.vertices {
		v := &t.vertices[i]
		v.sharp = m.Corners[i]
		if len(v.corners) == 1 && boundary == "edgeAndCorner" {
			v.sharp = 10
		}
		for _, id := range v.edges {
			if t.edges[id].count > 2 {
				v.sharp = 10
			}
		}
	}
	return t, nil
}

// Build rejects excessive expansion before constructing adjacency lists.
func Build(ctx context.Context, cage Cage, opt Options) (*Plan, error) {
	if opt.Levels < 1 || opt.Levels > 5 || cage.Vertices < 1 || cage.Vertices > 2000000 || len(cage.Faces) == 0 {
		return nil, errors.New("invalid subdivision level or cage")
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if opt.Scheme == "" {
		opt.Scheme = "catmullClark"
	}
	if opt.Boundary == "" {
		opt.Boundary = "edgeAndCorner"
	}
	if opt.Scheme != "catmullClark" && opt.Scheme != "loop" && opt.Scheme != "bilinear" {
		return nil, errors.New("unsupported subdivision scheme")
	}
	if opt.Boundary != "none" && opt.Boundary != "edgeOnly" && opt.Boundary != "edgeAndCorner" {
		return nil, errors.New("unsupported vertex boundary rule")
	}
	var triangles int64
	loop := opt.Scheme == "loop"
	for f, face := range cage.Faces {
		if f%1024 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if len(face) < 3 || len(face) > 1024 || loop && len(face) != 3 {
			return nil, errors.New("invalid face for subdivision scheme")
		}
		if loop {
			triangles += 4
		} else {
			triangles += int64(2 * len(face))
		}
	}
	triangles <<= 2 * (opt.Levels - 1)
	if triangles > int64(opt.MaxTriangles) || triangles > 2000000 {
		return nil, errors.New("subdivision triangle budget exceeded")
	}
	// Each isolated triangular control face needs three more edge
	// vertices. Include unused points in the vertex count as well.
	if opt.Scheme != "loop" && cage.Vertices+len(cage.Faces)+3 > 2000000 || cage.Vertices+3 > 2000000 {
		return nil, errors.New("subdivision vertex budget exceeded")
	}
	plan := &Plan{Cage: cage, Parent: make([]int, len(cage.Faces)), Hidden: make([]bool, len(cage.Faces))}
	for i := range plan.Parent {
		plan.Parent[i] = i
	}
	for level := 0; level <= opt.Levels; level++ {
		t, err := connect(ctx, plan.Cage, opt.Boundary)
		if err != nil {
			return nil, err
		}
		if level == 0 && opt.Boundary == "none" && opt.Scheme != "bilinear" {
			for _, e := range t.edges {
				if e.count == 1 && cage.Creases[e.ends] < 10 {
					plan.Hidden[e.sides[0].face] = true
				}
			}
		}
		limit := level == opt.Levels
		if limit {
			plan.normalGroups(t, opt.Scheme == "bilinear")
			if opt.Scheme != "bilinear" {
				plan.steps = append(plan.steps, t.weights(opt, true))
			}
			break
		}
		n := t.Vertices + len(t.edges)
		if !loop {
			n += len(t.Faces)
		}
		if n > 2000000 {
			return nil, errors.New("subdivision vertex budget exceeded")
		}
		plan.steps = append(plan.steps, t.weights(opt, false))
		plan.refine(t, n, loop)
	}
	return plan, ctx.Err()
}

func decay(s float64) float64 {
	if s >= 10 {
		return 10
	}
	return max(0, s-1)
}

func (p *Plan) refine(t *topology, n int, loop bool) {
	count := 0
	for _, f := range t.Faces {
		count += len(f)
	}
	width := 4
	if loop {
		count = len(t.Faces) * 4
		width = 3
	}
	dst := Cage{Vertices: n, Faces: make([][]int, 0, count), Corners: map[int]float64{}, Creases: map[Edge]float64{}}
	ids := make([]int, 0, count*width)
	parent := make([]int, 0, count)
	add := func(f int, v ...int) {
		start := len(ids)
		ids = append(ids, v...)
		dst.Faces = append(dst.Faces, ids[start:len(ids):len(ids)])
		parent = append(parent, p.Parent[f])
	}
	for i, s := range t.Corners {
		if child := decay(s); child > 0 {
			dst.Corners[i] = child
		}
	}
	for i, e := range t.edges {
		if child := decay(e.sharp); child > 0 && e.count == 2 {
			for _, a := range e.ends {
				dst.Creases[Pair(a, t.Vertices+i)] = child
			}
		}
	}
	for f, face := range t.Faces {
		edges := t.faceEdges[f]
		for k, id := range face {
			next := t.Vertices + edges[k]
			prev := t.Vertices + edges[(k+len(face)-1)%len(face)]
			if loop {
				add(f, id, next, prev)
			} else {
				add(f, id, next, t.Vertices+len(t.edges)+f, prev)
			}
		}
		if loop {
			add(f, t.Vertices+edges[0], t.Vertices+edges[1], t.Vertices+edges[2])
		}
	}
	p.Cage, p.Parent = dst, parent
}

// Neighboring faces share a normal except across a persistent crease.
// Union corners before splitting on attributes or material assignments.
func (p *Plan) normalGroups(t *topology, bilinear bool) {
	offsets := make([]int, len(t.Faces))
	count := 0
	for i, f := range t.Faces {
		offsets[i] = count
		count += len(f)
	}
	parent := make([]int, count)
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	corner := func(s side, v int) int {
		f := t.Faces[s.face]
		k := s.corner
		if f[k] != v {
			k = (k + 1) % len(f)
		}
		return offsets[s.face] + k
	}
	for _, e := range t.edges {
		if e.count != 2 || e.sharp > 0 || bilinear && p.Parent[e.sides[0].face] != p.Parent[e.sides[1].face] {
			continue
		}
		for _, v := range e.ends {
			a, b := find(corner(e.sides[0], v)), find(corner(e.sides[1], v))
			parent[a] = b
		}
	}
	groups := make([]int, count)
	p.Groups = make([]int, count)
	for i := range parent {
		j := find(i)
		if groups[j] == 0 {
			p.NormalCount++
			groups[j] = p.NormalCount
		}
		p.Groups[i] = groups[j] - 1
	}
}

// Rows reference parent points and, for Catmull-Clark, temporary face
// centres. Computing each centre once keeps n-gon evaluation linear.
type term struct {
	id     int32
	weight float32
}
type stencil struct {
	vertices int
	faces    [][]int
	edges    []Edge
	terms    []term
	ends     []int
	limit    bool
}

func (s *stencil) add(i int, w float64) {
	if w != 0 {
		s.terms = append(s.terms, term{int32(i), float32(w)})
	}
}
func (s *stencil) end() { s.ends = append(s.ends, len(s.terms)) }

func (t *topology) weights(opt Options, limit bool) stencil {
	s := stencil{vertices: t.Vertices, limit: limit}
	if !limit && opt.Scheme != "loop" {
		s.faces = t.Faces
	}
	if !limit {
		s.edges = make([]Edge, len(t.edges))
		for i, e := range t.edges {
			s.edges[i] = e.ends
		}
	}
	if opt.Scheme == "bilinear" {
		return s
	}
	for i, v := range t.vertices {
		var sharp, child [2]int
		var n, c, fade int
		sum := 0.0
		mark := func(value float64) {
			if value > 0 && value <= 1 {
				sum += value
				fade++
			}
		}
		mark(v.sharp)
		for _, id := range v.edges {
			e := &t.edges[id]
			if e.sharp <= 0 {
				continue
			}
			j := e.ends[0] + e.ends[1] - i
			if n < 2 {
				sharp[n] = j
			}
			n++
			mark(e.sharp)
			if e.sharp > 1 {
				if c < 2 {
					child[c] = j
				}
				c++
			}
		}
		if v.sharp > 0 {
			n = 3
		}
		if v.sharp > 1 {
			c = 3
		}
		weight := 1.0
		if !limit && fade != 0 && min(c, 3) != min(n, 3) {
			weight = sum / float64(fade)
			t.vertexMask(&s, i, v, child, c, opt.Scheme, 1-weight)
		}
		t.vertexMask(&s, i, v, sharp, n, opt.Scheme, weight)
		s.end()
	}
	if limit {
		return s
	}
	for _, e := range t.edges {
		w := min(1, e.sharp)
		if w < 1 && opt.Scheme == "loop" {
			for _, side := range e.sides {
				s.add(t.Faces[side.face][(side.corner+2)%3], (1-w)/8)
			}
			for _, i := range e.ends {
				s.add(i, (3+w)/8)
			}
		} else if w < 1 {
			f := .25
			if opt.SmoothTriangles {
				for _, side := range e.sides {
					if len(t.Faces[side.face]) == 3 {
						f += .11
					}
				}
			}
			f *= 1 - w
			for _, side := range e.sides {
				s.add(t.Vertices+side.face, f)
			}
			for _, i := range e.ends {
				s.add(i, .5-f)
			}
		} else {
			for _, i := range e.ends {
				s.add(i, .5)
			}
		}
		s.end()
	}
	return s
}

func (t *topology) vertexMask(s *stencil, i int, v vertex, ends [2]int, sharp int, scheme string, w float64) {
	if w == 0 {
		return
	}
	n := float64(len(v.edges))
	switch {
	case sharp >= 3 || n < 2:
		s.add(i, w)
	case sharp == 2:
		alpha := .125
		if s.limit {
			alpha = 1.0 / 6
		}
		s.add(i, (1-2*alpha)*w)
		for _, j := range ends {
			s.add(j, alpha*w)
		}
	case len(v.edges) != len(v.corners) || s.limit && n == 2:
		s.add(i, w)
	default:
		var edge, face float64
		if scheme == "loop" {
			b := .375 + .25*math.Cos(2*math.Pi/n)
			edge = (.625 - b*b) / n
			if s.limit {
				edge = 1 / (n + 3/(8*edge))
			}
		} else if s.limit {
			face = 1 / (n * (n + 5))
			edge = 4 * face
		} else {
			edge = 1 / (n * n)
			face = edge
		}
		s.add(i, (1-n*(edge+face))*w)
		for _, id := range v.edges {
			e := t.edges[id]
			s.add(e.ends[0]+e.ends[1]-i, edge*w)
		}
		if face != 0 {
			for _, c := range v.corners {
				j := t.Vertices + c.face
				if s.limit {
					j = t.Faces[c.face][(c.corner+2)%4]
				}
				s.add(j, face*w)
			}
		}
	}
}

// Apply evaluates vertex data, or piecewise-linear varying data.
func (p *Plan) Apply(src []float64, width int, linear bool) []float64 {
	for _, s := range p.steps {
		if s.limit && linear {
			break
		}
		dst := make([]float64, (s.vertices+len(s.edges)+len(s.faces))*width)
		centers := dst[(s.vertices+len(s.edges))*width:]
		for i, face := range s.faces {
			for _, j := range face {
				for k := range width {
					centers[i*width+k] += src[j*width+k]
				}
			}
			for k := range width {
				centers[i*width+k] /= float64(len(face))
			}
		}
		if linear || len(s.ends) == 0 {
			copy(dst, src)
			for i, e := range s.edges {
				for k := range width {
					dst[(s.vertices+i)*width+k] = (src[e[0]*width+k] + src[e[1]*width+k]) * .5
				}
			}
		} else {
			start := 0
			for i, end := range s.ends {
				for _, v := range s.terms[start:end] {
					j := int(v.id)
					data := src
					if j >= s.vertices {
						data = centers
						j -= s.vertices
					}
					for k := range width {
						dst[i*width+k] += float64(v.weight) * data[j*width+k]
					}
				}
				start = end
			}
		}
		src = dst
	}
	return src
}
