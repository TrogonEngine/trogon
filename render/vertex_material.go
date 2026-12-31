package render

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

type vertexMaterial struct {
	tag    string
	margin float32
}

// VertexMaterial reuses the same compiled deformation across scene reloads.
// The margin is part of the material identity because culling depends on it.
func (r *Renderer) VertexMaterial(code string, margin float32) (string, error) {
	name := fmt.Sprintf("trogon.vertex.%x.%g", sha256.Sum256([]byte(code)), margin)
	if _, ok := r.vertexMaterials[name]; !ok {
		if err := r.RegisterVertexMaterial(name, code, margin); err != nil {
			return "", err
		}
	}
	return name, nil
}

// RegisterVertexMaterial installs a PBR material with one WGSL function
// fn deform(v: VSIn, prior: bool) -> VSIn. It receives the local vertex
// after morphing, before skinning and wind. For motion, prior requests the
// previous deformation. Limit inputs to VSIn, material and frame, shared
// across the colour, depth, picking, outline, motion and shadow passes.
// Margin is the maximum displacement in world metres, including scale.
func (r *Renderer) RegisterVertexMaterial(name, code string, margin float32) error {
	if err := r.optionAllowed("vertex material"); err != nil {
		return err
	}
	if name == "" || r.cache.has(name) || !strings.Contains(code, "fn deform(") || !(margin >= 0 && margin <= 10000) {
		return fmt.Errorf("render: invalid vertex material %q", name)
	}
	if err := r.registerMorphs(); err != nil {
		return err
	}
	tag := fmt.Sprintf(".vertex_%x", sha256.Sum256([]byte(code)))
	for _, base := range []string{depthShader, depthMaskShader, shadowShader, shadowMask, pickShader, pickMaskShader, motionShader, streamMotionShader} {
		variant, animated := r.variants[base]
		suffixes := []string{""}
		if animated {
			suffixes = append(suffixes, ".skin", ".morph", ".skin.morph")
		}
		alias := base + tag
		for _, suffix := range suffixes {
			if r.cache.has(alias + suffix) {
				continue
			}
			program, ok := r.cache.copyProgram(base + suffix)
			if !ok {
				return fmt.Errorf("render: missing vertex program %s", base+suffix)
			}
			program.Name = alias + suffix
			program.WGSL = deformSource(program.WGSL, code)
			if err := r.cache.register(&program); err != nil {
				return err
			}
		}
		if animated {
			r.variants[alias] = deformationProgram{skin: alias + ".skin", morph: alias + ".morph", skinMorph: alias + ".skin.morph", bit: variant.bit}
		}
	}
	if err := r.registerDeformation(name, "#include \"lit.wgsl\"\n", code, r.lay.material, litFeatures()...); err != nil {
		return err
	}
	if r.vertexMaterials == nil {
		r.vertexMaterials = make(map[string]vertexMaterial)
	}
	r.vertexMaterials[name] = vertexMaterial{tag: tag, margin: margin}
	return nil
}

// Forward a fresh copy of the undeformed vertex to the previous pose.
// Every substitution preserves line numbers of the surrounding shader.
func deformSource(src, code string) string {
	for _, expr := range []string{"shape.vertex", "impostor(raw, frame.view_proj)", "impostor(raw, shadow.view_proj)"} {
		src = strings.ReplaceAll(src, "let in = "+expr+";", "let in = deform("+expr+",false);")
	}
	src = strings.ReplaceAll(src, "var before = in;", "var before = raw;")
	src = strings.ReplaceAll(src, "before.m3 = model[3];", "before.m3 = model[3]; before = deform(before,true);")
	return src + "\n" + code + "\n"
}
