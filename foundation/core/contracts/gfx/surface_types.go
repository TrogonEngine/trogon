package gfx

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// ShaderUniformCount is the number of vec4 slots shared by every surface
// in a frame. A uniform node names a zero-based slot in Value.
const ShaderUniformCount = 16

// The first 17 descriptors match the material map roles. The remaining
// descriptors are available to the graph without changing PBR factors.
const (
	SurfaceMapCount    = 17
	ShaderTextureCount = 32 - SurfaceMapCount
)

func (n PixelNode) SamplesTexture() bool {
	switch n.Op {
	case "sample", "sample_lod", "sample_grad", "texel_fetch", "texture_size":
		return true
	}
	return false
}

// TextureMask selects atlas descriptors read by explicit graph operations.
// Validate the graph before using the mask to check the supplied bindings.
func (s *SurfaceGraph) TextureMask() uint32 {
	var mask uint32
	if s != nil {
		for _, n := range s.Nodes {
			if n.SamplesTexture() {
				mask |= 1 << uint32(n.Value)
			}
		}
	}
	return mask
}

// SurfaceArity includes per-pixel operations that the scalar material
// evaluator cannot fold at bake time.
func SurfaceArity(op string) int {
	switch op {
	case "uv", "uv1", "world", "geometric", "normal", "view", "vertex", "base_color", "emissive", "time", "uniform":
		return 0
	case "sample", "texture_size", "x", "y", "z", "w", "xy", "yz", "xz", "xyz", "length", "normalize", "cos", "floor", "ceil", "sign", "sqrt", "log", "exp", "saturate", "noise2d":
		return 1
	case "sample_lod", "texel_fetch", "vec2", "dot", "cross", "distance", "reflect", "rotate2d", "atan2", "mod":
		return 2
	case "sample_grad", "vec3", "clamp", "smoothstep_range":
		return 3
	case "vec4":
		return 4
	}
	return PixelArity(op)
}

// NodeWidths checks the DAG and infers scalar (1) and vector (2..4)
// types. The returned table uses one-based node IDs like Outputs.
func (s *SurfaceGraph) NodeWidths() ([129]int, error) {
	var widths [129]int
	if len(s.Nodes) >= len(widths) {
		return widths, errors.New("too many surface nodes")
	}
	for i, n := range s.Nodes {
		if SurfaceArity(n.Op) != len(n.Inputs) || !(n.Value >= -math.MaxFloat32 && n.Value <= math.MaxFloat32) {
			return widths, fmt.Errorf("invalid pixel operation at node %d (%q)", i+1, n.Op)
		}
		var args [4]int
		for j, src := range n.Inputs {
			if src < 1 || src > i {
				return widths, fmt.Errorf("invalid pixel graph dependency at node %d", i+1)
			}
			args[j] = widths[src]
		}
		dim := resultWidth(n, args)
		if dim == 0 {
			return widths, fmt.Errorf("invalid inputs for node %d (%s), dimensions %v", i+1, n.Op, args[:len(n.Inputs)])
		}
		widths[i+1] = dim
	}
	return widths, nil
}

func resultWidth(n PixelNode, d [4]int) int {
	a, b := d[0], d[1]
	if n.SamplesTexture() {
		if n.Value < 0 || n.Value >= SurfaceMapCount+ShaderTextureCount || n.Value != float32(int(n.Value)) {
			return 0
		}
		if n.Op == "texture_size" {
			if a != 1 {
				return 0
			}
			return 2
		}
		if a != 2 || (n.Op == "sample_grad" && (b != 2 || d[2] != 2)) ||
			(n.Op == "sample_lod" || n.Op == "texel_fetch") && b != 1 {
			return 0
		}
		return 4
	}
	switch n.Op {
	case "uniform":
		if n.Value < 0 || n.Value >= ShaderUniformCount || n.Value != float32(int(n.Value)) {
			return 0
		}
		return 4
	case "uv", "uv1":
		return 2
	case "world", "geometric", "normal", "view", "vertex", "base_color", "emissive":
		return 3
	case "vec2", "vec3", "vec4", "noise":
		for _, w := range d[:len(n.Inputs)] {
			if w != 1 {
				return 0
			}
		}
		if n.Op == "noise" {
			return 1
		}
		return len(n.Inputs)
	case "noise2d":
		if a != 2 {
			return 0
		}
		return 1
	case "x", "y", "z", "w", "xy", "yz", "xz", "xyz":
		if a <= 1 || strings.IndexByte("xyzw", n.Op[len(n.Op)-1]) >= a {
			return 0
		}
		return len(n.Op)
	case "dot", "distance", "reflect", "cross":
		if a < 2 || a != b || n.Op == "cross" && a != 3 {
			return 0
		}
		if n.Op == "reflect" || n.Op == "cross" {
			return a
		}
		return 1
	case "length", "normalize":
		if a < 2 {
			return 0
		}
		if n.Op == "length" {
			return 1
		}
		return a
	case "rotate2d":
		if a != 2 || b != 1 {
			return 0
		}
		return 2
	default:
		// Element-wise operators splat scalars to the widest input.
		w := max(1, a, b, d[2])
		for _, dim := range d {
			if dim > 1 && dim != w {
				return 0
			}
		}
		return w
	}
}

// Animated reports whether an output depends on the frame clock.
func (s *SurfaceGraph) Animated() bool {
	if s == nil || len(s.Nodes) > 128 {
		return false
	}
	var live [129]bool
	for i, n := range s.Nodes {
		live[i+1] = n.Op == "time"
		for _, src := range n.Inputs {
			if src > 0 && src <= i && live[src] {
				live[i+1] = true
				break
			}
		}
	}
	for _, id := range s.Outputs {
		if id > 0 && id <= len(s.Nodes) && live[id] {
			return true
		}
	}
	return false
}
