package bake

import (
	"fmt"
	"math"
	"slices"

	"github.com/trogonengine/core/contracts/assets"
)

// MaterialGraph is a directed acyclic graph of scalar parameters and
// functions. Connections use one-based node numbers. An unconnected
// surface input keeps the authored value. Only the active instance is
// baked, so the renderer needs no graph interpreter or extra shader.
type MaterialGraph struct {
	Nodes     []MaterialNode     `json:"nodes"`
	Outputs   map[string]int     `json:"outputs"`
	Instances []MaterialInstance `json:"instances,omitempty"`
	Active    int                `json:"active,omitempty"` // zero selects the master
}
type MaterialNode struct {
	Name     string  `json:"name"`
	Function string  `json:"function"`
	Value    float32 `json:"value,omitempty"`
	Inputs   []int   `json:"inputs,omitempty"`
}
type MaterialInstance struct {
	Name      string             `json:"name"`
	Overrides map[string]float32 `json:"overrides,omitempty"`
}

func (g MaterialGraph) Clone() MaterialGraph {
	g.Nodes = slices.Clone(g.Nodes)
	for i := range g.Nodes {
		g.Nodes[i].Inputs = slices.Clone(g.Nodes[i].Inputs)
	}
	outputs := make(map[string]int, len(g.Outputs))
	for k, v := range g.Outputs {
		outputs[k] = v
	}
	g.Outputs = outputs
	g.Instances = slices.Clone(g.Instances)
	for i, item := range g.Instances {
		overrides := make(map[string]float32, len(item.Overrides))
		for k, v := range item.Overrides {
			overrides[k] = v
		}
		g.Instances[i].Overrides = overrides
	}
	return g
}

// MaterialChannels supplies the same socket names to Studio and the baker.
func MaterialChannels(m *assets.Material) map[string]*float32 {
	c := map[string]*float32{"opacity": &m.BaseColor[3], "metallic": &m.Metallic, "roughness": &m.Roughness, "clearcoat": &m.Clearcoat, "wetness": &m.Wetness, "anisotropy": &m.Anisotropy, "sheen": &m.Sheen, "thickness": &m.Thickness, "ior": &m.GlassIOR}
	for i, s := range []string{"red", "green", "blue"} {
		c[s] = &m.BaseColor[i]
		c["glow."+s] = &m.Emissive[i]
		c["absorption."+s] = &m.Absorption[i]
		c["subsurface."+s] = &m.Subsurface[i]
		c["scatter."+s] = &m.Scatter[i]
	}
	return c
}

func MaterialArity(fn string) int {
	switch fn {
	case "parameter":
		return 0
	case "invert", "square", "smoothstep":
		return 1
	case "multiply", "add", "min", "max":
		return 2
	case "mix":
		return 3
	}
	return -1
}

func (g *MaterialGraph) evaluate(instance int) ([]float32, error) {
	if len(g.Nodes) > 128 || len(g.Instances) > 64 || instance < 0 || instance > len(g.Instances) {
		return nil, fmt.Errorf("invalid material graph size or instance")
	}
	names := map[string]string{}
	for _, n := range g.Nodes {
		if n.Name == "" || len(n.Name) > 80 || names[n.Name] != "" || MaterialArity(n.Function) != len(n.Inputs) {
			return nil, fmt.Errorf("invalid or duplicate material node %q", n.Name)
		}
		names[n.Name] = n.Function
	}
	seen := map[string]bool{}
	for _, v := range g.Instances {
		if v.Name == "" || len(v.Name) > 80 || seen[v.Name] {
			return nil, fmt.Errorf("invalid material instance %q", v.Name)
		}
		seen[v.Name] = true
		for name := range v.Overrides {
			if names[name] != "parameter" {
				return nil, fmt.Errorf("unknown material parameter %q", name)
			}
		}
	}
	values := make([]float32, len(g.Nodes))
	state := make([]byte, len(values))
	var visit func(int) (float32, error)
	visit = func(id int) (float32, error) {
		if id < 1 || id > len(values) {
			return 0, fmt.Errorf("invalid material connection %d", id)
		}
		i := id - 1
		if state[i] == 2 {
			return values[i], nil
		}
		n := g.Nodes[i]
		if state[i] == 1 {
			return 0, fmt.Errorf("cycle at %q", n.Name)
		}
		state[i] = 1
		var args [3]float32
		for k, src := range n.Inputs {
			val, err := visit(src)
			if err != nil {
				return 0, err
			}
			args[k] = val
		}
		a, b, t := args[0], args[1], args[2]
		var x float32
		switch n.Function {
		case "parameter":
			x = n.Value
			if instance > 0 {
				if v, ok := g.Instances[instance-1].Overrides[n.Name]; ok {
					x = v
				}
			}
		case "invert":
			x = 1 - a
		case "square":
			x = a * a
		case "smoothstep":
			a = min(1, max(0, a))
			x = a * a * (3 - 2*a)
		case "multiply":
			x = a * b
		case "add":
			x = a + b
		case "min":
			x = min(a, b)
		case "max":
			x = max(a, b)
		case "mix":
			x = a + (b-a)*t
		}
		if !(x >= -math.MaxFloat32 && x <= math.MaxFloat32) {
			return 0, fmt.Errorf("nonfinite material node %q", n.Name)
		}
		values[i], state[i] = x, 2
		return x, nil
	}
	for i := range values {
		if _, err := visit(i + 1); err != nil {
			return nil, err
		}
	}
	return values, nil
}

func (g *MaterialGraph) apply(m *assets.Material) error {
	vals, err := g.evaluate(g.Active)
	if err != nil {
		return err
	}
	slots := MaterialChannels(m)
	for name, id := range g.Outputs {
		dst := slots[name]
		if dst == nil || id < 1 || id > len(vals) {
			return fmt.Errorf("invalid surface connection %q", name)
		}
		x := vals[id-1]
		switch name {
		case "anisotropy":
		case "ior", "thickness", "glow.red", "glow.green", "glow.blue", "absorption.red", "absorption.green", "absorption.blue", "subsurface.red", "subsurface.green", "subsurface.blue":
			if x < 0 {
				return fmt.Errorf("%s requires a nonnegative value", name)
			}
		default:
			if x < 0 || x > 1 {
				return fmt.Errorf("%s must be between zero and one", name)
			}
		}
		*dst = x
	}
	if g.Outputs["ior"] != 0 && m.GlassIOR > 0 || g.Outputs["opacity"] != 0 && m.BaseColor[3] < 1 && m.AlphaMode == assets.AlphaOpaque {
		m.AlphaMode = assets.AlphaBlend
	}
	return nil
}
