package render

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// Compile just the branch shared by every visibility pass. Opacity masks
// follow the base map's UV set in every pass, including auxiliary channels,
// and repeat by UVScale like the colours. These passes cannot repeat the
// other projections of a map. Without an opacity output it is 1.
func surfaceOpacity(s *gfx.SurfaceGraph) (string, error) {
	out := s.Outputs["opacity"]
	var use [129]bool
	use[out] = true
	for i := out; i > 0; i-- {
		if use[i] {
			for _, j := range s.Nodes[i-1].Inputs {
				use[j] = true
			}
		}
	}
	leaves := map[string]string{"u": "uv.x", "v": "uv.y"}
	for tex, outputs := range map[string][]string{
		"base_color_tex":  {"base_r", "base_g", "base_b"},
		"metal_rough_tex": {"height", "roughness_map", "metallic_map"},
		"normal_tex":      {"normal_x", "normal_y"},
		"occlusion_tex":   {"ao", "mask_g", "mask_b", "mask_a"},
	} {
		for i, name := range outputs {
			leaves[name] = fmt.Sprintf("textureSample(%s,material_sampler,uv).%c", tex, "rgba"[i])
		}
	}
	code, err := surfaceExpressions(s, leaves, &use)
	if err != nil {
		return "", err
	}
	if (s.Triplanar || s.Stochastic || s.Parallax > 0) && strings.Contains(code, "textureSample(") {
		return "", fmt.Errorf("render: opacity from a map needs plain UVs")
	}
	value := "1.0"
	if out != 0 {
		value = fmt.Sprintf("px%d", out)
	}
	return fmt.Sprintf("fn surface_opacity(st:vec2<f32>)->f32 {\nlet uv=st*%s;\n%sreturn clamp(%s,0.0,1.0);\n}\n", wgslFloat(orOne(s.UVScale)), code, value), nil
}

// Keep the engine's exact vertex programs and layouts for depth, shadow,
// pick and motion. Programs with identical opacity share these variants even
// when their color graphs differ.
func (r *Renderer) opacityPrograms(s *gfx.SurfaceGraph) (string, error) {
	source, err := surfaceOpacity(s)
	if err != nil {
		return "", err
	}
	tag := fmt.Sprintf(".opacity_%x", sha256.Sum256([]byte(source)))
	for _, base := range []string{depthMaskShader, shadowMask, pickMaskShader, motionShader, streamMotionShader} {
		def, animated := r.variants[base]
		suffixes := []string{""}
		if animated {
			suffixes = append(suffixes, ".skin", ".morph", ".skin.morph")
		}
		name := base + tag
		for _, suffix := range suffixes {
			if r.cache.has(name + suffix) {
				continue
			}
			p, ok := r.cache.copyProgram(base + suffix)
			if !ok {
				return "", fmt.Errorf("missing opacity program %s", base+suffix)
			}
			p.Name = name + suffix
			if !strings.Contains(p.WGSL, "material_alpha(uv)") {
				return "", fmt.Errorf("%s has no material mask", base)
			}
			p.WGSL = strings.ReplaceAll(p.WGSL, "material_alpha(uv)", "(material_alpha(uv*"+wgslFloat(orOne(s.UVScale))+")*surface_opacity(uv))") + "\n#include \"surface_projection.wgsl\"\n" + source
			if err := r.cache.register(&p); err != nil {
				return "", err
			}
		}
		if animated {
			r.variants[name] = deformationProgram{skin: name + ".skin", morph: name + ".morph", skinMorph: name + ".skin.morph", bit: def.bit}
		}
	}
	return tag, nil
}

func (m *material) visibilityKey(key gfx.PipelineKey) gfx.PipelineKey {
	if m.opacity != "" {
		key.Shader += m.opacity
	}
	return key
}
