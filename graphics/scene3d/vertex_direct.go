package scene3d

import (
	"fmt"
	"strings"

	"github.com/trogonengine/trogon/graphics/render/pipeline/pixelshader"
)

// VertexTexture holds top-down linear RGBA8 texels. Sampling uses nearest
// filtering and clamps both coordinates to the image, including UV=1.
type VertexTexture struct {
	Width  int    `json:"width"`
	Height int    `json:"height"`
	RGBA   []byte `json:"rgba"`
}

func (t *VertexTexture) valid() bool {
	return t != nil && t.Width > 0 && t.Width <= 1024 && t.Height > 0 && t.Height <= 1024 && len(t.RGBA) == 4*t.Width*t.Height
}
func (t *VertexTexture) sample(uv Vec4) Vec4 {
	coord := func(v float32, n int) int { return min(n-1, int(min(max(v, 0), 1)*float32(n))) }
	i := 4 * (coord(uv[0], t.Width) + t.Width*coord(uv[1], t.Height))
	var result Vec4
	for j := range result {
		result[j] = float32(t.RGBA[i+j]) / 255
	}
	return result
}

func (p *vertexProgram) displace(out *Geometry, state *ShaderInputs) {
	var values vertexValues
	for i := 0; i < len(out.vertices); i += stride {
		v := out.vertices[i : i+stride]
		if !p.evaluate(p.vertex, v, state, &values) {
			continue
		}
		pos := Vec3(v[:3])
		for _, t := range p.graph.Targets {
			pos = pos.Add(values[t.Offset].Vec3().Mul(values[t.Weight][0]))
		}
		if !finite(pos.LenSqr()) {
			continue
		}
		copy(v, pos[:])
		if k := p.graph.Normal; k != 0 {
			normal := values[k].Vec3()
			if normal.LenSqr() > 1e-20 {
				normal = normal.Normalize()
				copy(v[3:], normal[:])
			}
		}
	}
}

// The same typed expressions feed all geometry passes. The CPU counterpart
// is also used for ray tests, exact bounds, baking and fallback uploads.
func (p *vertexProgram) emit(graph *ShaderGraph) error {
	for _, lang := range []pixelshader.Language{pixelshader.GLSL, pixelshader.WGSL} {
		pos, n, uv, clock, prefix := "pos", "n", "tex.xy", "shaderTime", "n"
		var src strings.Builder
		if lang == pixelshader.WGSL {
			if p.graph.Texture != nil {
				src.WriteString(`fn graph_sample(slot: u32, coord: vec2<f32>) -> vec4<f32> {
    let size = vec2<i32>(textureDimensions(emissive_tex, 0));
    let xy = vec2<i32>(clamp(coord, vec2<f32>(0.0), vec2<f32>(1.0)) * vec2<f32>(size));
    return textureLoad(emissive_tex, min(xy, size - vec2<i32>(1)), 0);
}
`)
			}
			pos, n, uv, clock, prefix = "result.pos", "result.normal", "result.uv", "frame.shader_clock.x", "px"
			src.WriteString("fn deform(v: VSIn, prior: bool) -> VSIn {\nvar result = v;\n")
		}
		code, err := lang.Emit(graph, map[string]string{"world": pos, "normal": n, "uv": uv, "u": uv + ".x", "v": uv + ".y", "time": clock}, nil)
		if err != nil {
			return err
		}
		src.WriteString(code)
		for _, t := range p.graph.Targets {
			fmt.Fprintf(&src, "%s += %s%d * %s%d;\n", pos, prefix, t.Offset, prefix, t.Weight)
		}
		if k := p.graph.Normal; k != 0 {
			id := fmt.Sprintf("%s%d", prefix, k)
			fmt.Fprintf(&src, "if (dot(%s,%s) > 1e-20) { %s = normalize(%s); }\n", id, id, n, id)
		}
		if lang == pixelshader.WGSL {
			src.WriteString("return result;\n}\n")
			p.wgsl = src.String()
		} else {
			p.glsl = src.String()
		}
	}
	return nil
}
