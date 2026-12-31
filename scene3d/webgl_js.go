//go:build !scene3d_webgpu

package scene3d

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"syscall/js"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx/ibl"
)

//go:embed webgl.vert
var vertexShader string

//go:embed webgl.frag
var fragmentShader string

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

type glMesh struct{ vao, vbo, ibo js.Value }
type glViewer struct {
	js.Value
	program, white, mat js.Value
	transforms          js.Value
	stream              []byte
	environment         *ibl.Map
	cubes               [2]js.Value
	uniforms            map[string]js.Value
	meshes              cache[*Geometry, glMesh]
	textures            cache[textureKey, js.Value]
	queue               []drawItem
	matrix              [64]byte
}

func openGL(canvas js.Value) (*glViewer, error) {
	gl := canvas.Call("getContext", "webgl2", map[string]any{"antialias": true, "alpha": false})
	if !gl.Truthy() {
		return nil, errors.New("scene3d: WebGL 2 unavailable")
	}
	r := &glViewer{Value: gl, program: gl.Call("createProgram"), mat: js.Global().Get("Float32Array").New(16), uniforms: map[string]js.Value{}, meshes: make(cache[*Geometry, glMesh]), textures: make(cache[textureKey, js.Value])}
	for _, s := range []struct {
		kind int
		src  string
	}{{0x8b31, vertexShader}, {0x8b30, fragmentShader}} {
		shader := gl.Call("createShader", s.kind)
		gl.Call("shaderSource", shader, s.src)
		gl.Call("compileShader", shader)
		gl.Call("attachShader", r.program, shader)
		gl.Call("deleteShader", shader)
		if !gl.Call("getShaderParameter", shader, 0x8b81).Bool() {
			msg := gl.Call("getShaderInfoLog", shader).String()
			gl.Call("deleteProgram", r.program)
			return nil, fmt.Errorf("scene3d: shader: %s", msg)
		}
	}
	gl.Call("linkProgram", r.program)
	if !gl.Call("getProgramParameter", r.program, 0x8b82).Bool() {
		msg := gl.Call("getProgramInfoLog", r.program).String()
		gl.Call("deleteProgram", r.program)
		return nil, fmt.Errorf("scene3d: link: %s", msg)
	}
	gl.Call("useProgram", r.program)
	for _, name := range []string{"vp", "base", "properties", "eye", "sun", "light", "ambient", "emission", "mapped", "hasEnvironment", "secondary"} {
		r.uniforms[name] = gl.Call("getUniformLocation", r.program, name)
	}
	for i, name := range []string{"albedoMap", "metalsMap", "normalMap", "emissionMap", "diffuseCube", "specularCube"} {
		gl.Call("uniform1i", gl.Call("getUniformLocation", r.program, name), i)
	}
	gl.Call("vertexAttrib4f", 9, 1, 1, 1, 1)
	gl.Call("enable", depthTest)
	gl.Call("blendFunc", 0x0302, 0x0303)
	r.transforms = gl.Call("createBuffer")
	r.white = r.upload(1, 1, rgba, []byte{255, 255, 255, 255})
	return r, nil
}

func byteArray(src []byte) js.Value {
	v := js.Global().Get("Uint8Array").New(len(src))
	js.CopyBytesToJS(v, src)
	return v
}

func (r *glViewer) mesh(g *Geometry) (glMesh, error) {
	m := glMesh{r.Call("createVertexArray"), r.Call("createBuffer"), r.Call("createBuffer")}
	r.Call("bindVertexArray", m.vao)
	vertices, width := g.interleaved()
	for _, b := range []struct {
		target int
		id     js.Value
		data   any
	}{{vertexBuffer, m.vbo, vertices}, {indexBuffer, m.ibo, g.indices}} {
		r.Call("bindBuffer", b.target, b.id)
		data, err := binary.Append(nil, binary.LittleEndian, b.data)
		if err != nil {
			r.deleteMesh(m)
			return glMesh{}, err
		}
		r.Call("bufferData", b.target, byteArray(data), staticDraw)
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
	r.Call("bindBuffer", vertexBuffer, r.transforms)
	for i := range 4 {
		r.Call("enableVertexAttribArray", 4+i)
		r.Call("vertexAttribPointer", 4+i, 4, 0x1406, false, 64, i*16)
		r.Call("vertexAttribDivisor", 4+i, 1)
	}
	return m, nil
}

func (r *glViewer) upload(w, h, format int, pixels []byte) js.Value {
	tex := r.Call("createTexture")
	r.Call("bindTexture", texture2D, tex)
	r.Call("texImage2D", texture2D, 0, format, w, h, 0, rgba, unsignedByte, byteArray(pixels))
	r.Call("generateMipmap", texture2D)
	return tex
}
func (r *glViewer) texture(k textureKey) (js.Value, error) {
	format := rgba
	if k.srgb {
		format = 0x8c43
	}
	return r.upload(k.pixels.Rect.Dx(), k.pixels.Rect.Dy(), format, k.bytes()), nil
}
func (r *glViewer) deleteMesh(m glMesh) error {
	r.Call("deleteVertexArray", m.vao)
	r.Call("deleteBuffer", m.vbo)
	r.Call("deleteBuffer", m.ibo)
	return nil
}
func (r *glViewer) deleteTexture(tex js.Value) error { r.Call("deleteTexture", tex); return nil }
func (r *glViewer) close() {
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
	r.Call("deleteBuffer", r.transforms)
	r.deleteTexture(r.white)
	r.Call("useProgram", js.Null())
	r.Call("deleteProgram", r.program)
}
func (r *glViewer) setMatrix(name string, m Mat4) {
	for i, f := range m {
		binary.LittleEndian.PutUint32(r.matrix[i*4:], math.Float32bits(f))
	}
	js.CopyBytesToJS(js.Global().Get("Uint8Array").New(r.mat.Get("buffer")), r.matrix[:])
	r.Call("uniformMatrix4fv", r.uniforms[name], false, r.mat)
}
func (r *glViewer) setVec(name string, v Vec3) {
	r.Call("uniform3f", r.uniforms[name], v[0], v[1], v[2])
}
func gamma(x float32) float64 { return math.Pow(float64(max(0, x)), 1/2.2) }

func (r *glViewer) frame(s *Scene, w, h int) error {
	c := &s.Camera
	near := max(.000001, c.Near)
	proj := mgl32.Perspective(c.fov(), float32(w)/float32(h), near, max(near*1e5, c.Position.Sub(c.Target).Len()*20))
	r.Call("viewport", 0, 0, w, h)
	bg := s.Background
	r.Call("clearColor", gamma(bg[0]), gamma(bg[1]), gamma(bg[2]), 1)
	r.Call("clear", 0x4100)
	r.setMatrix("vp", proj.Mul4(c.view()))
	r.setVec("eye", c.Position)
	r.setVec("sun", s.Sun.Color)
	r.setVec("light", unit(s.Sun.Direction, Vec3{0, -1, 0}).Mul(-1))
	r.Call("uniform1f", r.uniforms["ambient"], s.Sun.Ambient)
	r.setEnvironment(s.lighting)
	clear(r.queue)
	r.queue = r.queue[:0]
	s.walk(mgl32.Ident4(), true, func(d drawItem) { r.queue = append(r.queue, d) })
	depth := func(d drawItem) float32 { return d.transform.Col(3).Vec3().Sub(c.Position).LenSqr() }
	sort.SliceStable(r.queue, func(i, j int) bool {
		a, b := r.queue[i], r.queue[j]
		if a.mat.Blend != b.mat.Blend {
			return b.mat.Blend
		}
		return a.mat.Blend && depth(a) > depth(b)
	})
	// Batch neighbouring opaque instances. Keep blended parts in depth order.
	r.Call("bindBuffer", vertexBuffer, r.transforms)
	for first := 0; first < len(r.queue); {
		d := r.queue[first]
		g := d.object.Geometry
		mirrored := d.transform.Det() < 0
		last := first + 1
		for !d.mat.Blend && last < len(r.queue) {
			next := r.queue[last]
			if next.object.Geometry != g || next.mat != d.mat || (next.transform.Det() < 0) != mirrored {
				break
			}
			last++
		}
		r.stream = r.stream[:0]
		for _, item := range r.queue[first:last] {
			for _, value := range item.transform {
				r.stream = binary.LittleEndian.AppendUint32(r.stream, math.Float32bits(value))
			}
		}
		mesh, err := r.meshes.get(g, r.mesh)
		if err != nil {
			return err
		}
		r.Call("bindVertexArray", mesh.vao)
		r.Call("bindBuffer", vertexBuffer, r.transforms)
		r.Call("bufferData", vertexBuffer, byteArray(r.stream), 0x88e0)
		m := d.mat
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
		if m.Blend {
			r.Call("enable", blend)
			alpha = 1
		} else {
			r.Call("disable", blend)
		}
		r.Call("depthMask", !m.Blend)
		r.setVec("emission", m.Emissive)
		r.Call("uniform1i", r.uniforms["secondary"], m.secondary)
		r.Call("uniform4f", r.uniforms["base"], m.Base[0], m.Base[1], m.Base[2], m.Base[3])
		r.Call("uniform4f", r.uniforms["properties"], m.Metallic, m.Roughness, m.AlphaCutoff, alpha)
		r.Call("uniform1i", r.uniforms["mapped"], m.NormalMap != nil)
		for i, key := range m.maps() {
			r.Call("activeTexture", texture0+i)
			tex := r.white
			if key.pixels != nil {
				tex, err = r.textures.get(key, r.texture)
				if err != nil {
					return err
				}
			}
			r.Call("bindTexture", texture2D, tex)
		}
		r.Call("drawElementsInstanced", 4, len(g.indices), 0x1405, 0, last-first)
		first = last
	}
	r.Call("depthMask", true)
	if code := r.Call("getError").Int(); code != 0 {
		return fmt.Errorf("scene3d: WebGL error 0x%x", code)
	}
	return errors.Join(r.meshes.sweep(r.deleteMesh), r.textures.sweep(r.deleteTexture))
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
				words := js.Global().Get("Uint16Array").New(byteArray(data).Get("buffer"))
				r.Call("texImage2D", 0x8515+face, lod, 0x881a, size>>lod, size>>lod, 0, rgba, 0x140b, words)
			}
		}
	}
}
