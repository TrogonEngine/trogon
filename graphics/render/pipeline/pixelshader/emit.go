// Package pixelshader emits a validated expression DAG for WGSL and GLSL.
// The caller supplies the leaves available in its particular render pass.
package pixelshader

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type Language int

const (
	WGSL Language = iota
	GLSL
)

func (lang Language) name(width int) string {
	if lang == GLSL {
		return [...]string{"", "float", "vec2", "vec3", "vec4"}[width]
	}
	return [...]string{"", "f32", "vec2<f32>", "vec3<f32>", "vec4<f32>"}[width]
}

// Emit declares a single temporary per selected node. Selection is a closed
// dependency set, used for depth, shadow and ray passes. Nil emits all nodes.
func (lang Language) Emit(graph *gfx.SurfaceGraph, leaves map[string]string, selected *[129]bool) (string, error) {
	widths, err := graph.NodeWidths()
	if err != nil {
		return "", err
	}
	var src strings.Builder
	prefix := "px"
	if lang == GLSL {
		prefix = "n"
	}
	for i, node := range graph.Nodes {
		if selected != nil && !selected[i+1] {
			continue
		}
		args := [4]string{}
		size := widths[i+1]
		for j, in := range node.Inputs {
			value := prefix + strconv.Itoa(in)
			if size > 1 && widths[in] == 1 {
				switch node.Op {
				case "vec2", "vec3", "vec4", "rotate2d", "sample_lod", "texel_fetch", "texture_size":
				default:
					value = lang.name(size) + "(" + value + ")"
				}
			}
			args[j] = value
		}
		expr := lang.expression(node, args, size, selected == nil)
		if expr == "" {
			expr = leaves[node.Op]
		}
		if expr == "" {
			return "", fmt.Errorf("unsupported pixel node %q in this pass", node.Op)
		}
		if lang == WGSL {
			fmt.Fprintf(&src, "let px%d: %s = %s;\n", i+1, lang.name(size), expr)
		} else {
			fmt.Fprintf(&src, "%s n%d=%s;\n", lang.name(size), i+1, expr)
		}
	}
	return src.String(), nil
}

func (lang Language) expression(n gfx.PixelNode, args [4]string, size int, fragment bool) string {
	a, b, t := args[0], args[1], args[2]
	typ := lang.name(size)
	literal := func(x string) string {
		if size == 1 {
			return x
		}
		return typ + "(" + x + ")"
	}
	op := n.Op
	if n.SamplesTexture() {
		if !fragment {
			return ""
		}
		slot := strconv.Itoa(int(n.Value))
		if lang == WGSL {
			slot += "u"
		}
		name := "graph_" + op
		return name + "(" + slot + "," + strings.Join(args[:len(n.Inputs)], ",") + ")"
	}
	switch op {
	case "parameter":
		return strconv.FormatFloat(float64(n.Value), 'e', -1, 32)
	case "uniform":
		if !fragment {
			return ""
		}
		name := "frame.shader_uniforms"
		if lang == GLSL {
			name = "shaderUniforms"
		}
		return name + "[" + strconv.Itoa(int(n.Value)) + "]"
	case "vec2", "vec3", "vec4":
		return typ + "(" + strings.Join(args[:len(n.Inputs)], ",") + ")"
	case "x", "y", "z", "w", "xy", "xz", "yz", "xyz":
		return a + "." + op
	case "rotate2d":
		return fmt.Sprintf("(%[1]s*cos(%[2]s)+%[3]s(-%[1]s.y,%[1]s.x)*sin(%[2]s))", a, b, typ)
	case "length", "sin", "cos", "floor", "ceil", "sign", "exp", "fract", "abs":
		return op + "(" + a + ")"
	case "normalize":
		return a + "/max(length(" + a + "),1e-12)"
	case "sqrt":
		return "sqrt(max(" + a + "," + literal("0.0") + "))"
	case "log":
		return "log(max(" + a + "," + literal("1e-12") + "))"
	case "invert":
		return literal("1.0") + "-" + a
	case "square":
		return a + "*" + a
	case "add":
		return a + "+" + b
	case "subtract":
		return a + "-" + b
	case "multiply":
		return a + "*" + b
	case "divide", "mod", "atan2":
		// Preserve the scalar zero rule independently for every component.
		component := func(x, y string) string {
			if op == "atan2" {
				if lang == GLSL {
					return "(" + x + "==0.0&&" + y + "==0.0?0.0:atan(" + x + "," + y + "))"
				}
				return "atan2(" + x + ",select(" + y + ",1.0," + x + "==0.0&&" + y + "==0.0))"
			}
			divisor := y
			if lang == WGSL {
				divisor = "select(" + y + ",1.0," + y + "==0.0)"
			}
			expr := x + "/" + divisor
			if op == "mod" {
				expr = x + "-" + y + "*floor(" + expr + ")"
			}
			if lang == GLSL {
				return "(" + y + "==0.0?0.0:" + expr + ")"
			}
			return "select(" + expr + ",0.0," + y + "==0.0)"
		}
		if size == 1 {
			return component(a, b)
		}
		var terms []string
		for _, c := range "xyzw"[:size] {
			suffix := "." + string(c)
			terms = append(terms, component(a+suffix, b+suffix))
		}
		return typ + "(" + strings.Join(terms, ",") + ")"
	case "power":
		return "pow(max(" + a + "," + literal("1e-6") + ")," + b + ")"
	case "min", "max", "step", "dot", "cross", "distance", "reflect":
		return op + "(" + a + "," + b + ")"
	case "noise":
		return "surface_noise(" + lang.name(2) + "(" + a + "," + b + "))"
	case "noise2d":
		return "surface_noise(" + a + ")"
	case "mix":
		return "mix(" + a + "," + b + "," + t + ")"
	case "smoothstep":
		return "smoothstep(" + literal("0.0") + "," + literal("1.0") + "," + a + ")"
	case "smoothstep_range":
		return "smoothstep(" + a + "," + b + "," + t + ")"
	case "saturate":
		return "clamp(" + a + "," + literal("0.0") + "," + literal("1.0") + ")"
	case "clamp":
		return "min(max(" + a + "," + b + ")," + t + ")"
	case "height_mix":
		return "mix(" + a + "," + b + ",clamp(" + t + "+(" + b + "-" + a + ")*0.5," + literal("0.0") + "," + literal("1.0") + "))"
	}
	return ""
}
