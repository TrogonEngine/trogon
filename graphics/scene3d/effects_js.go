//go:build !scene3d_webgpu

package scene3d

import (
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"syscall/js"
)

//go:embed post.frag
var postShader string

const fullscreen = `#version 300 es
out vec2 uv;
void main(){
    uv=vec2(float((gl_VertexID<<1)&2),float(gl_VertexID&2));
    gl_Position=vec4(uv*2.-1.,0.,1.);
}`

type glEffects struct {
	target, sceneColor, sceneDepth, opaque, post js.Value
	w, h                                         int
	enabled                                      bool
	prev                                         Mat4
	filter                                       string
}

func (r *glViewer) releaseEffects() {
	for _, t := range []js.Value{r.sceneColor, r.sceneDepth, r.opaque} {
		if t.Truthy() {
			r.deleteTexture(t)
		}
	}
	if r.target.Truthy() {
		r.Call("deleteFramebuffer", r.target)
	}
	if r.post.Truthy() {
		r.Call("deleteProgram", r.post)
	}
	r.glEffects = glEffects{}
}

func (r *glViewer) copyOpaque() {
	r.Call("activeTexture", texture0+7)
	if !r.opaque.Truthy() {
		r.opaque = r.Call("createTexture")
		r.Call("bindTexture", texture2D, r.opaque)
		r.configure2D(0x2601)
	}
	r.Call("bindTexture", texture2D, r.opaque)
	r.Call("copyTexImage2D", texture2D, 0, rgba, 0, 0, r.w, r.h, 0)
}

func (r *glViewer) configure2D(filter int) {
	for _, p := range []int{0x2801, 0x2800} {
		r.Call("texParameteri", texture2D, p, filter)
	}
	for _, p := range []int{0x2802, 0x2803} {
		r.Call("texParameteri", texture2D, p, 0x812f)
	}
}

func (r *glViewer) beginEffects(s *Scene, w, h int) error {
	if w != r.w || h != r.h {
		r.releaseEffects()
		r.w, r.h = w, h
	}
	f := &s.Effects
	r.enabled = f.EnvironmentBackground && s.lighting != nil || f.Bloom > 0 || f.Occlusion > 0 || f.Reflections > 0 || f.Lens.MotionBlur > 0 || f.Lens.DefocusPixels > 0 || f.Lens.Vignette > 0 || f.Fog.Density > 0 || len(f.Filters) > 0
	// Glass copies the opaque color buffer. A single-sample RGBA source
	// works even when the canvas is RGB-only or multisampled.
	for _, b := range r.queue {
		if b.visible && b.mat.Transmission > 0 {
			r.enabled = true
			break
		}
	}
	if !r.enabled {
		r.prev = Mat4{}
		return nil
	}
	if r.target.Truthy() {
		r.Call("bindFramebuffer", framebuffer, r.target)
		return nil
	}
	r.target = r.Call("createFramebuffer")
	r.Call("bindFramebuffer", framebuffer, r.target)
	r.Call("activeTexture", texture0)
	attach := func(slot, internal, format, kind, filter int) js.Value {
		t := r.Call("createTexture")
		r.Call("bindTexture", texture2D, t)
		r.configure2D(filter)
		r.Call("texImage2D", texture2D, 0, internal, w, h, 0, format, kind, js.Null())
		r.Call("framebufferTexture2D", framebuffer, slot, texture2D, t, 0)
		return t
	}
	r.sceneColor = attach(0x8ce0, rgba, rgba, unsignedByte, 0x2601)
	r.sceneDepth = attach(0x8d00, 0x81a6, 0x1902, 0x1405, 0x2600)
	r.Call("bindTexture", texture2D, js.Null())
	if r.Call("checkFramebufferStatus", framebuffer).Int() != 0x8cd5 {
		return errors.New("scene3d: incomplete effects framebuffer")
	}
	return nil
}

func (r *glViewer) postProgram(filters []string) error {
	key := strings.Join(filters, "\x00")
	if r.post.Truthy() && key == r.filter {
		return nil
	}
	if r.post.Truthy() {
		r.Call("deleteProgram", r.post)
	}
	var decl, calls strings.Builder
	for j, f := range filters {
		fmt.Fprintf(&decl, "vec3 filter%d(vec3 rgb,vec2 uv){\n%s\n}\n", j, f)
		fmt.Fprintf(&calls, "rgb=filter%d(rgb,uv);\n", j)
	}
	source := strings.NewReplacer("// filters", decl.String(), "// apply", calls.String()).Replace(postShader)
	r.post = r.Call("createProgram")
	for i, src := range []string{fullscreen, source} {
		shader := r.Call("createShader", []int{0x8b31, 0x8b30}[i])
		r.Call("shaderSource", shader, src)
		r.Call("compileShader", shader)
		r.Call("attachShader", r.post, shader)
		r.Call("deleteShader", shader)
		if !r.Call("getShaderParameter", shader, 0x8b81).Bool() {
			return fmt.Errorf("scene3d: post shader: %s", r.Call("getShaderInfoLog", shader).String())
		}
	}
	r.Call("linkProgram", r.post)
	if !r.Call("getProgramParameter", r.post, 0x8b82).Bool() {
		return errors.New(r.Call("getProgramInfoLog", r.post).String())
	}
	r.filter = key
	return nil
}

func (r *glViewer) finishEffects(s *Scene, v glView, shadow Mat4, out glOutput) error {
	vp := v.vp
	if !r.enabled {
		return nil
	}
	f := &s.Effects
	if err := r.postProgram(f.Filters); err != nil {
		return err
	}
	out.bind(r, v)
	r.Call("bindVertexArray", js.Null())
	r.Call("useProgram", r.post)
	uniform := func(key string) js.Value { return r.Call("getUniformLocation", r.post, key) }
	for i, t := range []js.Value{r.sceneColor, r.sceneDepth} {
		r.Call("activeTexture", texture0+i)
		r.Call("bindTexture", texture2D, t)
		r.Call("uniform1i", uniform([]string{"sceneColor", "sceneDepth"}[i]), i)
	}
	r.Call("uniform1i", uniform("sky"), 5)
	r.Call("uniform1i", uniform("sunDepth"), 6)
	r.Call("uniform1i", uniform("shadowed"), shadow != (Mat4{}))
	r.matrixUniform(uniform("shadowVP"), shadow)
	distance, steps := f.Fog.Distance, f.Fog.Steps
	if distance <= 0 {
		distance = 100
	}
	if steps <= 0 {
		steps = 12
	}
	r.Call("uniform4f", uniform("fogShape"), f.Fog.BaseHeight, f.Fog.Falloff, distance, min(64, steps))
	r.Call("uniform1i", uniform("background"), !out.transparent && f.EnvironmentBackground && s.lighting != nil)
	r.Call("uniform1i", uniform("passthrough"), out.transparent)
	if r.prev == (Mat4{}) || f.Lens.Cut {
		r.prev = vp
	}
	r.matrixUniform(uniform("inverseVP"), vp.Inv())
	r.matrixUniform(uniform("previousVP"), r.prev)
	r.matrixUniform(uniform("vp"), vp)
	r.prev = vp
	set3 := func(key string, x Vec3) { r.Call("uniform3f", uniform(key), x[0], x[1], x[2]) }
	set3("eye", v.camera.Position)
	set3("sunDirection", unit(s.frameLights.sun.Direction, Vec3{0, -1, 0}).Mul(-1))
	set3("sunColor", s.frameLights.sun.Color)
	r.Call("uniform4f", uniform("settings"), f.Bloom, f.Occlusion, f.Reflections, 0)
	r.Call("uniform4f", uniform("lens"), f.Lens.MotionBlur, f.Lens.FocusDistance, f.Lens.DefocusPixels, f.Lens.Vignette)
	fog, shafts := f.Fog.Color, f.Fog.SunShafts
	r.Call("uniform4f", uniform("fog"), gamma(fog[0]), gamma(fog[1]), gamma(fog[2]), f.Fog.Density)
	r.Call("uniform4f", uniform("shafts"), shafts[0], shafts[1], shafts[2], f.Fog.Start)
	for _, flag := range []int{depthTest, cullFace, blend} {
		r.Call("disable", flag)
	}
	r.Call("drawArrays", 4, 0, 3)
	r.Call("enable", depthTest)
	r.Call("useProgram", r.program)
	return nil
}
