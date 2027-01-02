//go:build !scene3d_webgpu

package scene3d

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
	"syscall/js"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
)

//go:embed webgl.vert
var vertexShader string

//go:embed webgl.frag
var fragmentShader string

//go:embed layer_atlas.glsl
var layerAtlasGLSL string

// WebGL 2 constants are fixed by the API. Keep them out of the JS hot path.
const (
	vertexBuffer = 0x8892
	indexBuffer  = 0x8893
	staticDraw   = 0x88e4
	texture2D    = 0x0de1
	texture0     = 0x84c0
	rgba         = 0x1908
	unsignedByte = 0x1401
	cullFace     = 0x0b44
	depthTest    = 0x0b71
	blend        = 0x0be2
)

type glMesh struct {
	layout                      *deformLayout
	deltas, skin, vertexTexture js.Value
	vao, vbo, ibo               js.Value
	count                       int
}
type glViewer struct {
	js.Value
	glEffects
	eyes                       []glEffects
	targets                    cache[*RenderTexture, glTarget]
	hasFeeds, secondaryView    bool
	shaderSource, vertexSource string
	layerCount, maxLayers      int
	deformUnit, maxTextureSize int
	palettes                   cache[*skin, *glPalette]
	program, white             js.Value
	mat, matBytes              js.Value
	shadow, shadowFBO          js.Value
	batches                    cache[batchKey, *glBatch]
	transfer                   glTransfer
	environment                *ibl.Map
	cubes                      [2]js.Value
	uniforms                   map[string]js.Value
	shaderSlots                [16]js.Value
	meshes                     cache[*Geometry, glMesh]
	textures                   cache[textureKey, js.Value]
	atlases                    cache[atlasKey, textureKey]
	queue                      []*glBatch
	matrix                     [64]byte
}

func openGL(canvas js.Value) (*glViewer, error) {
	gl := canvas.Call("getContext", "webgl2", map[string]any{"antialias": true, "alpha": true})
	if !gl.Truthy() {
		return nil, errors.New("scene3d: WebGL 2 unavailable")
	}
	r := &glViewer{Value: gl, mat: js.Global().Get("Float32Array").New(16), uniforms: map[string]js.Value{}, meshes: make(cache[*Geometry, glMesh]), textures: make(cache[textureKey, js.Value])}
	r.transfer = newTransfer()
	r.matBytes = js.Global().Get("Uint8Array").New(r.mat.Get("buffer"))
	r.deformUnit = gl.Call("getParameter", 0x8b4d).Int() - 3 // deltas, joints and vertex texture
	r.maxLayers = min(gl.Call("getParameter", 0x8872).Int(), r.deformUnit) - 8
	r.maxTextureSize = gl.Call("getParameter", 0x0d33).Int()
	r.palettes = make(cache[*skin, *glPalette])
	if err := r.compile("", "", 0); err != nil {
		return nil, err
	}
	gl.Call("vertexAttrib4f", 9, 1, 1, 1, 1)
	gl.Call("enable", depthTest)
	gl.Call("blendFuncSeparate", 0x0302, 0x0303, 1, 0x0303)
	r.atlases = make(cache[atlasKey, textureKey])
	r.targets = make(cache[*RenderTexture, glTarget])
	r.batches = make(cache[batchKey, *glBatch])

	r.white = r.upload(1, 1, rgba, []byte{255, 255, 255, 255})
	return r, nil
}

func (r *glViewer) compile(code, vertexCode string, layers int) error {
	var decl strings.Builder
	for i := range layers {
		fmt.Fprintf(&decl, "uniform highp sampler2D layer%d;\n", i)
	}
	if strings.Contains(code, "atlasSample(") {
		decl.WriteString(layerAtlasGLSL)
	}
	fragment := strings.NewReplacer("// layer samplers", decl.String(), "// material shader", code).Replace(fragmentShader)
	gl := r.Value
	prev := r.program
	r.program = gl.Call("createProgram")
	defer func() {
		if prev.Truthy() {
			gl.Call("deleteProgram", prev)
		}
	}()
	for _, s := range []struct {
		kind int
		src  string
	}{{0x8b31, strings.Replace(vertexShader, "// vertex graph", vertexCode, 1)}, {0x8b30, fragment}} {
		shader := gl.Call("createShader", s.kind)
		gl.Call("shaderSource", shader, s.src)
		gl.Call("compileShader", shader)
		gl.Call("attachShader", r.program, shader)
		gl.Call("deleteShader", shader)
		if !gl.Call("getShaderParameter", shader, 0x8b81).Bool() {
			msg := gl.Call("getShaderInfoLog", shader).String()
			gl.Call("deleteProgram", r.program)
			return fmt.Errorf("scene3d: shader: %s", msg)
		}
	}
	gl.Call("linkProgram", r.program)
	if !gl.Call("getProgramParameter", r.program, 0x8b82).Bool() {
		msg := gl.Call("getProgramInfoLog", r.program).String()
		gl.Call("deleteProgram", r.program)
		return fmt.Errorf("scene3d: link: %s", msg)
	}
	gl.Call("useProgram", r.program)
	for _, name := range []string{"vertexProgram", "deformation", "planes[0]", "morphWeights[0]", "vp", "viewportSize", "screenSize", "base", "properties", "eye", "sun", "light", "ambient", "emission", "mapped", "hasEnvironment", "secondary", "transformMask", "uvRows[0]", "lightCount", "lights[0]", "shadowMap", "shadowVP", "shadowPass", "hasShadow", "orthoView", "coatFactors", "sheenFactors", "glassFactors", "dispersion", "absorption", "filmFactors", "mapScale", "specularFactors", "unlit", "opaque", "view", "materialShader", "shaderTime", "feed"} {
		r.uniforms[name] = gl.Call("getUniformLocation", r.program, name)
	}
	for i := range r.shaderSlots {
		r.shaderSlots[i] = gl.Call("getUniformLocation", r.program, fmt.Sprintf("shaderUniforms[%d]", i))
	}
	for i, name := range []string{"albedoMap", "metalsMap", "normalMap", "emissionMap", "diffuseCube", "specularCube"} {
		gl.Call("uniform1i", gl.Call("getUniformLocation", r.program, name), i)
	}

	gl.Call("uniform1i", gl.Call("getUniformLocation", r.program, "vertexTexture"), r.deformUnit+2)
	gl.Call("uniform1i", gl.Call("getUniformLocation", r.program, "deltaMap"), r.deformUnit)
	gl.Call("uniform1i", gl.Call("getUniformLocation", r.program, "jointMap"), r.deformUnit+1)
	gl.Call("uniform1i", r.uniforms["shadowMap"], 6)
	gl.Call("uniform1i", r.uniforms["opaque"], 7)
	gl.Call("uniform1i", r.uniforms["hasEnvironment"], r.environment != nil)
	for i := range layers {
		gl.Call("uniform1i", gl.Call("getUniformLocation", r.program, fmt.Sprintf("layer%d", i)), 8+i)
	}
	r.layerCount = layers
	r.shaderSource = code
	r.vertexSource = vertexCode
	return nil
}

func (r *glViewer) shaders() error {
	var shaders []string
	vertexIDs := map[string]int{}
	var vertexCode strings.Builder
	layers := 0
	for _, b := range r.queue {
		b.shader, b.vertexID = 0, 0
		if p := b.geometry.program; p != nil && p.direct && len(b.vertices) == 0 {
			if vertexIDs[p.glsl] == 0 {
				id := len(vertexIDs) + 1
				vertexIDs[p.glsl] = id
				fmt.Fprintf(&vertexCode, "if(vertexProgram==%d){\n%s\n}\n", id, p.glsl)
			}
			b.vertexID = vertexIDs[p.glsl]
		}
		keys := b.mat.maps()
		copy(b.core[:], keys[:4])
		code, err := r.layers(b, keys)
		if err != nil {
			return err
		}
		layers = max(layers, len(b.extra))
		if b.mat.Graph == nil && b.mat.Fragment == "" && code == "" {
			continue
		}
		// Each batch owns an immutable material. The clock and live
		// parameters change independently from its compiled expressions.
		if b.graphBody == "" && (b.mat.Graph != nil || b.mat.Fragment != "") {
			b.graphBody, err = b.mat.GLSL()
			if err != nil {
				return err
			}
		}
		src := code + b.graphBody
		for i, text := range shaders {
			if text == src {
				b.shader = i + 1
				break
			}
		}
		if b.shader == 0 {
			shaders = append(shaders, src)
			b.shader = len(shaders)
		}
	}
	var src strings.Builder
	for i, text := range shaders {
		fmt.Fprintf(&src, "if(materialShader==%d){\n%s\n}\n", i+1, text)
	}
	if src.String() != r.shaderSource || vertexCode.String() != r.vertexSource || layers != r.layerCount {
		return r.compile(src.String(), vertexCode.String(), layers)
	}
	return nil
}

func byteArray(src []byte) js.Value {
	v := js.Global().Get("Uint8Array").New(len(src))
	js.CopyBytesToJS(v, src)
	return v
}

func (r *glViewer) mesh(g *Geometry) (glMesh, error) {
	m := glMesh{vao: r.Call("createVertexArray"), vbo: r.Call("createBuffer"), ibo: r.Call("createBuffer")}
	r.Call("bindVertexArray", m.vao)
	vertices, indices, width := g.drawBuffers()
	m.count = len(indices)
	r.Call("bindBuffer", vertexBuffer, m.vbo)
	if err := uploadStatic(r, vertexBuffer, vertices); err != nil {
		r.deleteMesh(m)
		return glMesh{}, err
	}
	r.Call("bindBuffer", indexBuffer, m.ibo)
	if err := uploadStatic(r, indexBuffer, indices); err != nil {
		r.deleteMesh(m)
		return glMesh{}, err
	}
	offset := 0
	for loc, n := range []int{3, 3, 2, 4} {
		r.Call("enableVertexAttribArray", loc)
		r.Call("vertexAttribPointer", loc, n, 0x1406, false, width*4, offset)
		offset += 4 * n
	}
	if width > stride {
		for i, n := range []int{2, 4} {
			r.Call("enableVertexAttribArray", 8+i)
			r.Call("vertexAttribPointer", 8+i, n, 0x1406, false, width*4, offset)
			offset += n * 4
		}
	}
	for i := range 4 {
		r.Call("enableVertexAttribArray", 4+i)

		r.Call("vertexAttribDivisor", 4+i, 1)
	}
	if err := r.uploadDeformation(&m, g); err != nil {
		r.deleteMesh(m)
		return glMesh{}, err
	}
	if p := g.program; p != nil && p.direct && p.graph.Texture != nil {
		t := p.graph.Texture
		r.Call("activeTexture", texture0+r.deformUnit+2)
		m.vertexTexture = r.upload(t.Width, t.Height, rgba, t.RGBA)
	}
	return m, nil
}

func (r *glViewer) upload(w, h, format int, pixels []byte) js.Value {
	tex := r.Call("createTexture")
	r.Call("bindTexture", texture2D, tex)
	r.imageRows(texture2D, 0, format, w, h, unsignedByte, pixels)
	r.Call("generateMipmap", texture2D)
	return tex
}
func (r *glViewer) texture(k textureKey) (js.Value, error) {
	if !k.validImage() {
		return js.Undefined(), errors.New("scene3d: invalid texture storage")
	}
	format := rgba
	if k.srgb {
		format = 0x8c43
	}
	if k.atlas {
		tex := r.Call("createTexture")
		r.Call("bindTexture", texture2D, tex)
		r.imageRows(texture2D, 0, rgba, k.pixels.Rect.Dx(), k.pixels.Rect.Dy(), unsignedByte, k.bytes())
		r.Call("texParameteri", texture2D, 0x2801, 0x2600)
		return tex, nil
	}
	tex := r.upload(k.pixels.Rect.Dx(), k.pixels.Rect.Dy(), format, k.bytes())
	r.sampleMode(k.sampler)
	return tex, nil
}
func (r *glViewer) deleteMesh(m glMesh) error {
	if m.vertexTexture.Truthy() {
		r.deleteTexture(m.vertexTexture)
	}
	if m.deltas.Truthy() {
		r.deleteTexture(m.deltas)
	}
	if m.skin.Truthy() {
		r.Call("deleteBuffer", m.skin)
	}
	r.Call("deleteVertexArray", m.vao)
	r.Call("deleteBuffer", m.vbo)
	r.Call("deleteBuffer", m.ibo)
	return nil
}
func (r *glViewer) deleteTexture(tex js.Value) error { r.Call("deleteTexture", tex); return nil }
func (r *glViewer) close() {
	r.releaseEyes()
	for _, p := range r.palettes {
		r.deletePalette(p.value)
	}
	r.releaseEffects()
	for _, e := range r.targets {
		r.releaseTarget(e.value)
	}
	for _, m := range r.meshes {
		r.deleteMesh(m.value)
	}
	for _, t := range r.textures {
		r.deleteTexture(t.value)
	}
	for _, t := range r.cubes {
		if t.Truthy() {
			r.deleteTexture(t)
		}
	}
	for _, e := range r.batches {
		r.releaseBatch(e.value)
	}
	if r.shadow.Truthy() {
		r.deleteTexture(r.shadow)
		r.Call("deleteFramebuffer", r.shadowFBO)
	}
	r.deleteTexture(r.white)
	r.Call("useProgram", js.Null())
	r.Call("deleteProgram", r.program)
}
func (r *glViewer) setMatrix(name string, m Mat4) {
	r.matrixUniform(r.uniforms[name], m)
}
func (r *glViewer) matrixUniform(location js.Value, m Mat4) {
	for i, f := range m {
		binary.LittleEndian.PutUint32(r.matrix[i*4:], math.Float32bits(f))
	}
	js.CopyBytesToJS(r.matBytes, r.matrix[:])
	r.Call("uniformMatrix4fv", location, false, r.mat)
}
func (r *glViewer) setVec(name string, v Vec3) {
	r.Call("uniform3f", r.uniforms[name], v[0], v[1], v[2])
}
func gamma(x float32) float64 { return math.Pow(float64(max(0, x)), 1/2.2) }

type glView struct {
	occlude    js.Value
	camera     Camera
	vp         Mat4
	clip       clipVolume
	x, y, w, h int
}

type glOutput struct {
	fbo             js.Value
	xr, transparent bool
}

func (out glOutput) bind(r *glViewer, v glView) {
	r.Call("bindFramebuffer", framebuffer, out.fbo)
	r.Call("viewport", v.x, v.y, v.w, v.h)
}

func (r *glViewer) releaseEyes() {
	desktop := r.glEffects
	for _, eye := range r.eyes {
		r.glEffects = eye
		r.releaseEffects()
	}
	r.eyes = nil
	r.glEffects = desktop
	r.prev = Mat4{}
}

func (r *glViewer) frame(s *Scene, w, h int) error {
	c := s.Camera
	v := glView{camera: c, vp: c.projection(float32(w)/float32(h), false).Mul4(c.view()), w: w, h: h}
	return r.renderViews(s, []glView{v}, glOutput{fbo: js.Null()})
}

func (r *glViewer) renderViews(s *Scene, views []glView, out glOutput) error {
	s.resolveLights()
	if s.cameraCut {
		r.prev = Mat4{}
		for i := range r.eyes {
			r.eyes[i].prev = Mat4{}
		}
		s.cameraCut = false
	}
	s.viewportHeight = views[0].h
	s.stats = Stats{Frames: s.stats.Frames + 1}
	shadow, err := r.collect(s, views)
	if err != nil {
		return err
	}
	if err := s.Shaders.Validate(); err != nil {
		return err
	}
	if err := r.shaders(); err != nil {
		return err
	}
	if u := r.uniforms["shaderTime"]; u.Truthy() {
		r.Call("uniform1f", u, s.Shaders.Time)
	}
	for i, u := range r.shaderSlots {
		if u.Truthy() {
			value := s.Shaders.Uniforms[i]
			r.Call("uniform4f", u, value[0], value[1], value[2], value[3])
		}
	}
	r.Call("activeTexture", texture0+6)
	r.Call("bindTexture", texture2D, r.white)
	shadows := shadow != (Mat4{})
	r.Call("uniform1i", r.uniforms["hasShadow"], shadows)
	if shadows {
		if err := r.shadowTarget(); err != nil {
			return err
		}
		r.Call("bindTexture", texture2D, r.white)
		r.Call("viewport", 0, 0, shadowSize, shadowSize)
		r.Call("clear", 0x0100)
		r.Call("enable", 0x8037)
		r.Call("polygonOffset", 1.5, 2)
		r.setMatrix("vp", shadow)
		if err := r.draw(true); err != nil {
			return err
		}
		r.Call("disable", 0x8037)
		r.Call("bindFramebuffer", framebuffer, js.Null())
		r.Call("activeTexture", texture0+6)
		r.Call("bindTexture", texture2D, r.shadow)
		r.setMatrix("shadowVP", shadow)
	}
	bg := s.Background
	r.Call("clearColor", gamma(bg[0]), gamma(bg[1]), gamma(bg[2]), 1)
	r.setVec("sun", s.frameLights.sun.Color)
	r.setVec("light", unit(s.frameLights.sun.Direction, Vec3{0, -1, 0}).Mul(-1))
	r.Call("uniform1f", r.uniforms["ambient"], s.frameLights.sun.Ambient)
	r.setupLights(s)
	r.setEnvironment(s.lighting)
	if err := r.feeds(s); err != nil {
		return err
	}
	if out.xr {
		defer r.Call("bindFramebuffer", framebuffer, js.Null())
		if out.transparent {
			r.Call("clearColor", 0, 0, 0, 0)
		}
		// clear() ignores the viewport. Clear the shared layer only once,
		// then draw into the exact rectangles supplied by XRWebGLLayer.
		r.Call("bindFramebuffer", framebuffer, out.fbo)
		r.Call("clear", 0x4100)
		if len(r.eyes) != len(views) {
			r.releaseEyes()
			r.eyes = make([]glEffects, len(views))
		}
	}
	for i, v := range views {
		// Motion history and offscreen targets belong to one eye.
		if out.xr {
			r.glEffects, r.eyes[i] = r.eyes[i], r.glEffects
		}
		err := r.renderView(s, v, shadow, out)
		if out.xr {
			r.glEffects, r.eyes[i] = r.eyes[i], r.glEffects
		}
		if err != nil {
			return err
		}
	}
	for _, b := range r.queue {
		if b.visible {
			s.stats.addGeometry(b.geometry, b.count)
			s.stats.Draws += len(views)
			s.stats.UploadBytes += len(b.vertices) * len(views)
		}
		if b.cast {
			s.stats.Draws++
			s.stats.ShadowDraws++
			s.stats.UploadBytes += len(b.vertices)
		}
	}
	if code := r.Call("getError").Int(); code != 0 {
		return fmt.Errorf("scene3d: WebGL error 0x%x", code)
	}
	return errors.Join(r.palettes.sweep(r.deletePalette), r.targets.sweep(r.releaseTarget), r.batches.sweep(r.releaseBatch), r.meshes.sweep(r.deleteMesh), r.textures.sweep(r.deleteTexture), r.atlases.sweep(func(textureKey) error { return nil }))
}

func (r *glViewer) renderView(s *Scene, v glView, shadow Mat4, out glOutput) error {
	if err := r.beginEffects(s, v.w, v.h); err != nil {
		return err
	}
	if r.enabled {
		r.Call("viewport", 0, 0, v.w, v.h)
		s.stats.Draws++
	} else {
		out.bind(r, v)
	}
	if r.enabled || !out.xr {
		r.Call("clear", 0x4100)
	}
	if v.occlude.Type() == js.TypeFunction {
		// The callback runs on the current eye target. A missing depth
		// frame returns -1. GPU textures need no upload.
		bytes := v.occlude.Invoke().Int()
		r.Call("useProgram", r.program)
		if bytes >= 0 {
			s.stats.Draws++
			s.stats.UploadBytes += bytes
		}
	}
	r.camera(&v.camera, v.vp, v.w, v.h)
	if err := r.draw(false); err != nil {
		return err
	}
	return r.finishEffects(s, v, shadow, out)
}

func (r *glViewer) draw(shadows bool) error {
	r.Call("uniform1i", r.uniforms["shadowPass"], shadows)
	copied := false
	resetDeformation := true
	var err error
	for _, d := range r.queue {
		if r.secondaryView && (d.mat.View != nil || d.mat.Transmission > 0) || shadows && !d.cast || !shadows && !r.secondaryView && !d.visible {
			continue
		}
		mesh, mirrored := d.mesh, d.mirrored
		if resetDeformation || mesh.layout != nil {
			r.bindDeformation(d)
			resetDeformation = mesh.layout != nil
		}
		r.Call("bindVertexArray", mesh.vao)
		if len(d.vertices) > 0 {
			r.Call("bindBuffer", vertexBuffer, mesh.vbo)
			for offset := 0; offset < len(d.vertices); offset += uploadBytes {
				r.bufferWindow(vertexBuffer, 0, len(d.vertices), offset, d.vertices[offset:min(offset+uploadBytes, len(d.vertices))])
			}
		}
		r.Call("bindBuffer", vertexBuffer, d.buffer)
		for i := range 4 {
			r.Call("vertexAttribPointer", 4+i, 4, 0x1406, false, 64, i*16)
		}
		m := d.mat
		r.Call("uniform1f", r.uniforms["screenSize"], m.screenSize)
		r.Call("uniform1i", r.uniforms["materialShader"], d.shader)
		r.Call("uniform1i", r.uniforms["vertexProgram"], d.vertexID)
		if d.vertexID != 0 && d.geometry.program.graph.Texture != nil {
			r.Call("activeTexture", texture0+r.deformUnit+2)
			r.Call("bindTexture", texture2D, mesh.vertexTexture)
		}
		if !shadows {
			if m.Transmission > 0 && !copied {
				r.copyOpaque()
				copied = true
			}
			r.Call("uniform4f", r.uniforms["coatFactors"], m.Clearcoat, m.CoatRoughness, m.Anisotropy, m.AnisotropyRotation)
			r.Call("uniform4f", r.uniforms["sheenFactors"], m.SheenTint[0], m.SheenTint[1], m.SheenTint[2], m.SheenRoughness)
			r.Call("uniform3f", r.uniforms["glassFactors"], m.Transmission, m.ior(), m.Thickness)
			r.Call("uniform3f", r.uniforms["filmFactors"], m.Iridescence, m.filmIOR(), m.FilmThickness)
			r.Call("uniform1f", r.uniforms["dispersion"], m.Dispersion)
			r.setVec("absorption", m.Absorption)
			spec := m.specularTint()
			r.Call("uniform4f", r.uniforms["specularFactors"], spec[0], spec[1], spec[2], factor(m.SpecularStrength))
			r.Call("uniform4f", r.uniforms["mapScale"], factor(m.NormalScale), factor(m.CoatNormalScale), factor(m.OcclusionStrength), m.FilmThicknessMin)
			r.Call("uniform1i", r.uniforms["unlit"], m.Unlit)
		}
		if m.DoubleSided {
			r.Call("disable", cullFace)
		} else {
			r.Call("enable", cullFace)
		}
		if mirrored {
			r.Call("frontFace", 0x0900)
		} else {
			r.Call("frontFace", 0x0901)
		}
		alpha := 0
		if m.transparent() {
			r.Call("enable", blend)
			alpha = 1
		} else {
			r.Call("disable", blend)
		}
		r.Call("depthMask", !m.transparent())
		r.Call("uniform1i", r.uniforms["feed"], m.View != nil && !shadows)
		r.setVec("emission", m.Emissive)
		r.Call("uniform1i", r.uniforms["secondary"], m.secondary)
		r.Call("uniform1i", r.uniforms["transformMask"], d.transformMask)
		if d.transformMask != 0 {
			r.Call("uniform3fv", r.uniforms["uvRows[0]"], d.uvRows)
		}
		r.Call("uniform4f", r.uniforms["base"], m.Base[0], m.Base[1], m.Base[2], m.Base[3])
		r.Call("uniform4f", r.uniforms["properties"], m.Metallic, m.Roughness, m.AlphaCutoff, alpha)
		r.Call("uniform1i", r.uniforms["mapped"], m.NormalMap != nil)
		for i, key := range d.core {
			tex := r.white
			if i == 0 && m.View != nil && !shadows {
				tex = r.targets[m.View].value.color
				key = textureKey{}
			}
			if err = r.bindMap(i, key, tex); err != nil {
				return err
			}
		}
		for i, key := range d.extra {
			if err = r.bindMap(8+i, key, r.white); err != nil {
				return err
			}
		}
		r.Call("drawElementsInstanced", 4, mesh.count, 0x1405, 0, d.count)

	}
	r.Call("depthMask", true)
	return nil
}

// Trogon's baker already emits cube faces in WebGL order, with half-float
// radiance and a roughness mip chain. Upload only when the map changes.
func (r *glViewer) setEnvironment(m *ibl.Map) {
	if r.environment == m {
		return
	}
	r.environment = m
	r.Call("uniform1i", r.uniforms["hasEnvironment"], m != nil)
	const cube = 0x8513
	for i, tex := range r.cubes {
		if tex.Truthy() {
			r.deleteTexture(tex)
			r.cubes[i] = js.Undefined()
		}
		if m == nil {
			continue
		}
		size, levels := int(m.Size), m.Specular
		if i == 0 {
			size = ibl.IrradianceSize
			levels = [][6][]byte{m.Irradiance}
		}
		tex = r.Call("createTexture")
		r.cubes[i] = tex
		r.Call("activeTexture", texture0+4+i)
		r.Call("bindTexture", cube, tex)
		r.Call("texParameteri", cube, 0x813d, len(levels)-1)
		for lod, faces := range levels {
			for face, data := range faces {
				r.imageRows(0x8515+face, lod, 0x881a, size>>lod, size>>lod, 0x140b, data)
			}
		}
	}
}
