package scene3d

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// VertexGraph defines local displacements as a sum of offset * weight.
// Offset and Weight are node IDs. Independent spatial offsets and frame
// weights compile to reusable morph targets. Mixed expressions evaluate
// per vertex after ordinary morphs and before skinning. Normal optionally
// replaces the local normal. Margin bounds displacement in world units
// for GPU culling. Leave it at zero to use exact CPU bounds.
type VertexGraph struct {
	Direct  bool           `json:"direct,omitempty"`
	Margin  float32        `json:"margin,omitempty"`
	Normal  int            `json:"normal,omitempty"`
	Texture *VertexTexture `json:"texture,omitempty"`
	Nodes   []ShaderNode   `json:"nodes"`
	Targets []VertexTarget `json:"targets"`
}

type VertexTarget struct {
	Offset int `json:"offset"`
	Weight int `json:"weight"`
}

type vertexProgram struct {
	graph            VertexGraph
	widths           [129]int
	vertex, frame    []int
	animated, direct bool
	glsl, wgsl       string
}

func (v VertexGraph) clone() VertexGraph {
	if v.Texture != nil {
		t := *v.Texture
		t.RGBA = slices.Clone(t.RGBA)
		v.Texture = &t
	}
	v.Nodes = slices.Clone(v.Nodes)
	for i := range v.Nodes {
		v.Nodes[i].Inputs = slices.Clone(v.Nodes[i].Inputs)
	}
	v.Targets = slices.Clone(v.Targets)
	return v
}

// HasVertexGraph reports whether the geometry owns a procedural deformation.
func (g *Geometry) HasVertexGraph() bool { return g != nil && g.program != nil }

// VertexGraph returns a copy of the procedural deformation, if present.
func (g *Geometry) VertexGraph() *VertexGraph {
	if g == nil || g.program == nil {
		return nil
	}
	graph := g.program.graph.clone()
	return &graph
}

// VertexInputs reports the frame clock and uniform slots read by this geometry.
func (g *Geometry) VertexInputs() (clock bool, slots uint16) {
	if g == nil || g.program == nil {
		return false, 0
	}
	for _, id := range g.program.frame {
		n := g.program.graph.Nodes[id-1]
		if n.Op == "uniform" {
			slots |= 1 << int(n.Value)
		}
	}
	return g.program.animated, slots
}

func compileVertexGraph(v VertexGraph) (*vertexProgram, error) {
	if len(v.Nodes) > 128 || len(v.Targets) == 0 || len(v.Targets) > gfx.MaxActiveMorphs {
		return nil, fmt.Errorf("scene3d: vertex graphs need 1 to %d targets and at most 128 nodes", gfx.MaxActiveMorphs)
	}
	// Share shape and dependency checks with the surface compiler. The
	// position leaf here is local, with the same width as a world point.
	if !finite(v.Margin) || v.Margin < 0 || v.Margin > 10000 {
		return nil, fmt.Errorf("scene3d: invalid vertex margin")
	}
	check := ShaderGraph{Nodes: slices.Clone(v.Nodes)}
	sampled := false
	for i, n := range check.Nodes {
		switch n.Op {
		case "position":
			check.Nodes[i].Op = "world"
		case "sample":
			if n.Value != 0 || !v.Texture.valid() {
				return nil, fmt.Errorf("scene3d: sample needs a valid vertex texture")
			}
			sampled = true
		case "floor", "ceil", "sign", "log", "exp", "rotate2d", "distance", "reflect", "step", "power", "mod", "atan2", "smoothstep_range",
			"normal", "uv", "u", "v", "time", "uniform", "parameter",
			"x", "y", "z", "w", "xy", "yz", "xz", "xyz", "vec2", "vec3", "vec4", "length", "normalize", "dot", "cross",
			"add", "subtract", "multiply", "divide", "sin", "cos", "square", "abs", "fract", "invert", "min", "max", "mix", "clamp", "saturate", "smoothstep", "sqrt":
		default:
			return nil, fmt.Errorf("scene3d: unsupported vertex operation %q", n.Op)
		}
	}
	widths, err := check.NodeWidths()
	if err != nil {
		return nil, err
	}
	if v.Texture != nil && !sampled {
		return nil, fmt.Errorf("scene3d: unused vertex texture")
	}
	p := &vertexProgram{graph: v.clone(), widths: widths, direct: v.Direct || v.Margin > 0 || v.Normal != 0 || sampled}
	const (
		spatial  = 1
		temporal = 2
	)
	var use [129]int
	if v.Normal != 0 {
		if v.Normal < 1 || v.Normal > len(v.Nodes) || widths[v.Normal] != 3 {
			return nil, fmt.Errorf("scene3d: vertex normal must be a vec3")
		}
		use[v.Normal] = spatial
	}
	for i, t := range v.Targets {
		if t.Offset < 1 || t.Offset > len(v.Nodes) || widths[t.Offset] != 3 || t.Weight < 1 || t.Weight > len(v.Nodes) || widths[t.Weight] != 1 {
			return nil, fmt.Errorf("scene3d: vertex target %d requires a vec3 offset and a scalar weight", i)
		}
		use[t.Offset] |= spatial
		use[t.Weight] |= temporal
	}
	for id := len(v.Nodes); id > 0; id-- {
		n := v.Nodes[id-1]
		switch n.Op {
		case "position", "normal", "uv", "u", "v":
			if use[id]&temporal != 0 {
				p.direct = true
			}
		case "time", "uniform":
			if use[id]&spatial != 0 {
				p.direct = true
			}
			if use[id] != 0 {
				use[id] |= temporal
			}
			if n.Op == "time" && use[id] != 0 {
				p.animated = true
			}
		}
		for _, in := range n.Inputs {
			use[in] |= use[id]
		}
	}
	for id, mask := range use {
		if mask&spatial != 0 || p.direct && mask != 0 {
			p.vertex = append(p.vertex, id)
		}
		if mask&temporal != 0 {
			p.frame = append(p.frame, id)
		}
	}
	if p.direct && v.Margin > 0 {
		if err := p.emit(&check); err != nil {
			return nil, err
		}
	}
	return p, nil
}

type vertexValues [129]Vec4

func (p *vertexProgram) evaluate(nodes []int, rest []float32, state *ShaderInputs, values *vertexValues) bool {
	for _, id := range nodes {
		n := p.graph.Nodes[id-1]
		var a [4]Vec4
		width := p.widths[id]
		for j, in := range n.Inputs {
			a[j] = values[in]
			if p.widths[in] == 1 && width > 1 {
				s := a[j][0]
				a[j] = Vec4{s, s, s, s}
			}
		}
		var v Vec4
		switch n.Op {
		case "sample":
			v = p.graph.Texture.sample(a[0])
		case "rotate2d":
			s, c := math.Sincos(float64(a[1][0]))
			v[0] = a[0][0]*float32(c) - a[0][1]*float32(s)
			v[1] = a[0][1]*float32(c) + a[0][0]*float32(s)
		case "distance":
			v[0] = a[0].Sub(a[1]).Len()
		case "reflect":
			v = a[0].Sub(a[1].Mul(2 * a[0].Dot(a[1])))
		case "position":
			copy(v[:3], rest[:3])
		case "normal":
			copy(v[:3], rest[3:6])
		case "uv":
			copy(v[:2], rest[6:8])
		case "u":
			v[0] = rest[6]
		case "v":
			v[0] = rest[7]
		case "time":
			v[0] = state.Time
		case "uniform":
			v = state.Uniforms[int(n.Value)]
		case "parameter":
			v[0] = n.Value
		case "vec2", "vec3", "vec4":
			for j := range width {
				v[j] = a[j][0]
			}
		case "x", "y", "z", "w", "xy", "yz", "xz", "xyz":
			for j, c := range n.Op {
				v[j] = a[0][strings.IndexRune("xyzw", c)]
			}
		case "dot":
			v[0] = a[0].Dot(a[1])
		case "cross":
			v = a[0].Vec3().Cross(a[1].Vec3()).Vec4(0)
		case "length":
			v[0] = a[0].Len()
		case "normalize":
			v = a[0].Mul(1 / max(a[0].Len(), 1e-12))
		default:
			for j := range width {
				v[j] = vertexComponent(n.Op, a[0][j], a[1][j], a[2][j])
			}
		}
		for _, x := range v {
			if !finite(x) {
				return false
			}
		}
		values[id] = v
	}
	return true
}

func vertexComponent(op string, a, b, c float32) float32 {
	switch op {
	case "add":
		return a + b
	case "subtract":
		return a - b
	case "multiply":
		return a * b
	case "divide":
		if b != 0 {
			return a / b
		}
	case "step":
		if b >= a {
			return 1
		}
	case "power":
		return float32(math.Pow(float64(max(a, 1e-6)), float64(b)))
	case "floor":
		return float32(math.Floor(float64(a)))
	case "ceil":
		return float32(math.Ceil(float64(a)))
	case "exp":
		return float32(math.Exp(float64(a)))
	case "log":
		return float32(math.Log(float64(max(a, 1e-12))))
	case "sign":
		if a > 0 {
			return 1
		}
		if a < 0 {
			return -1
		}
	case "atan2":
		if a != 0 || b != 0 {
			return float32(math.Atan2(float64(a), float64(b)))
		}
	case "mod":
		if b != 0 {
			return a - b*float32(math.Floor(float64(a/b)))
		}
	case "smoothstep_range":
		if b != a {
			return vertexComponent("smoothstep", (c-a)/(b-a), 0, 0)
		}
	case "sin":
		return float32(math.Sin(float64(a)))
	case "cos":
		return float32(math.Cos(float64(a)))
	case "sqrt":
		return float32(math.Sqrt(float64(max(a, 0))))
	case "square":
		return a * a
	case "abs":
		return float32(math.Abs(float64(a)))
	case "fract":
		return a - float32(math.Floor(float64(a)))
	case "invert":
		return 1 - a
	case "min":
		return min(a, b)
	case "max":
		return max(a, b)
	case "mix":
		return a*(1-c) + b*c
	case "clamp":
		return min(max(a, b), c)
	case "saturate":
		return min(max(a, 0), 1)
	case "smoothstep":
		a = min(max(a, 0), 1)
		return a * a * (3 - 2*a)
	}
	return 0
}

// The weights are temporary. Queries, rendering and export never write
// into a clip's weights or shared geometry.
func (o *Object) poseWeights(scratch *[gfx.MaxActiveMorphs]float32) []float32 {
	p := o.Geometry.program
	if p == nil || p.direct {
		return o.Weights
	}
	state, _ := o.ShaderState()
	var values vertexValues
	weights := scratch[:len(p.graph.Targets)]
	if !p.evaluate(p.frame, nil, &state, &values) {
		clear(weights)
		return weights
	}
	for i, t := range p.graph.Targets {
		weights[i] = values[t.Weight][0]
	}
	return weights
}
