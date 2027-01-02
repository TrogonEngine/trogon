package scene3d

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/pipeline/pixelshader"
)

// ShaderGraph describes scalar and vector operations on material inputs.
// Inputs and outputs use one-based IDs. A node may reference earlier nodes.
type ShaderGraph = gfx.SurfaceGraph
type ShaderNode = gfx.PixelNode

// ShaderInputs are shared across all cameras, lights and materials in
// a scene. App.Run advances Time in seconds when a graph uses the clock.
// Set Paused to supply a manual time, for example when comparing frames.
type ShaderInputs struct {
	Time     float32
	Paused   bool
	Uniforms [gfx.ShaderUniformCount]Vec4
}

func (s ShaderInputs) Validate() error {
	if !finite(s.Time) {
		return fmt.Errorf("scene3d: invalid shader time")
	}
	for i, v := range s.Uniforms {
		for _, x := range v {
			if !finite(x) {
				return fmt.Errorf("scene3d: invalid shader uniform %d", i)
			}
		}
	}
	return nil
}

// ShaderState returns the live scene inputs when mounted, or the inputs
// saved on the imported model when detached. The result is a copy.
func (o *Object) ShaderState() (ShaderInputs, bool) {
	var state *ShaderInputs
	for p := o; p != nil; p = p.parent {
		if p.shaderInputs != nil {
			state = p.shaderInputs
		}
	}
	if state == nil {
		return ShaderInputs{}, false
	}
	return *state, true
}

// Add attaches a child and adopts its saved shader inputs only when the
// scene is empty and still uses default inputs.
func (s *Scene) Add(child *Object) bool {
	if s.Object == nil {
		return false
	}
	empty := len(s.children) == 0
	if !s.Object.Add(child) {
		return false
	}
	s.Object.shaderInputs = &s.Shaders
	if empty && s.Shaders == (ShaderInputs{}) && child.shaderInputs != nil {
		s.Shaders = *child.shaderInputs
	}
	return true
}

// GLSL generates the WebGL fragment body. The native renderer consumes the
// same validated graph directly, including its native-only surface features.
func (m *Material) GLSL() (string, error) {
	g := m.Graph
	if g == nil {
		return m.Fragment, nil
	}
	if err := g.Validate(); err != nil {
		return "", err
	}
	if g.TextureMask() != 0 {
		var bindings atlasKey
		if err := m.graphBindings(&bindings); err != nil {
			return "", err
		}
	}
	uv := "coords"
	if g.UVScale != 0 && g.UVScale != 1 {
		uv = "(coords*" + strconv.FormatFloat(float64(g.UVScale), 'e', -1, 32) + ")"
	}
	leaves := map[string]string{
		"uv": uv, "u": uv + ".x", "v": uv + ".y", "uv1": "alternate", "world": "world",
		"world_x": "world.x", "world_y": "world.y", "world_z": "world.z",
		"view": "v", "geometric": "(normalize(N)*faceSign)", "normal": "n", "time": "shaderTime",
		"surface_x": "normalize(N).x*faceSign", "surface_y": "normalize(N).y*faceSign", "surface_z": "normalize(N).z*faceSign",
		"facing": "abs(dot(n,v))", "slope": "1.-abs(normalize(N).y)",
		"base_color": "paint.rgb", "emissive": "glow", "vertex": "vertexColor.rgb",
		"base_r": "tex.r", "base_g": "tex.g", "base_b": "tex.b",
		"vertex_r": "vertexColor.r", "vertex_g": "vertexColor.g", "vertex_b": "vertexColor.b",
		"ao": "ao", "normal_x": "texture(normalMap,uv(2)).x", "normal_y": "texture(normalMap,uv(2)).y",
		"height": "texture(metalsMap,uv(1)).r", "metallic_map": "texture(metalsMap,uv(1)).b", "roughness_map": "texture(metalsMap,uv(1)).g",
	}
	code, err := pixelshader.GLSL.Emit(g, leaves, nil)
	if err != nil {
		return "", err
	}
	var src strings.Builder
	src.WriteString(code)
	targets := map[string]string{"film": "film.x", "film_thickness": "film.z", "clearcoat": "coat.x", "anisotropy": "coat.z", "occlusion": "ao", "red": "paint.r", "green": "paint.g", "blue": "paint.b", "roughness": "mr.y", "metallic": "mr.x", "glow.red": "glow.r", "glow.green": "glow.g", "glow.blue": "glow.b"}
	for _, key := range slices.Sorted(maps.Keys(g.Outputs)) {
		id := g.Outputs[key]
		switch key {
		case "color":
			fmt.Fprintf(&src, "paint.rgb=clamp(n%d,vec3(0.),vec3(1.));\n", id)
		case "glow":
			fmt.Fprintf(&src, "glow=clamp(n%d,vec3(0.),vec3(65504.));\n", id)
		case "normal":
			fmt.Fprintf(&src, "n=dot(n%[1]d,n%[1]d)>1e-12?normalize(n%[1]d):normalize(N)*faceSign;\n", id)
		case "opacity":
			fmt.Fprintf(&src, "paint.a*=clamp(n%d,0.,1.);\n", id)
		default:
			dst, ok := targets[key]
			if !ok {
				return "", fmt.Errorf("scene3d: unsupported WebGL output %q", key)
			}
			low, high := "0.", "1."
			switch key {
			case "anisotropy":
				low = "-1."
			case "film_thickness":
				high = "10000."
			case "glow.red", "glow.green", "glow.blue":
				high = "65504."
			}
			fmt.Fprintf(&src, "%s=clamp(n%d,%s,%s);\n", dst, id, low, high)
		}
	}
	src.WriteString(m.Fragment)
	return src.String(), nil
}
