//go:build !scene3d_webgpu

package scene3d

import (
	"encoding/binary"
	"errors"
	"math"
	"sort"
	"syscall/js"

	"github.com/go-gl/mathgl/mgl32"
)

type batchKey struct {
	geometry       *Geometry
	mat            *Material
	unique         *Object
	mirrored, cast bool
}

type glBatch struct {
	shader, vertexID int
	graphBody        string
	transformMask    int
	uvRows           js.Value
	extra            []textureKey
	core             [4]textureKey
	batchKey
	buffer                      js.Value
	matrices                    []Mat4
	count                       int
	dirty, visible              bool
	depth                       float32
	mesh                        glMesh
	vertices                    []byte
	palette                     *glPalette
	weights, weightView, planes js.Value
	activeMorphs                int
	weightBytes                 []byte
}

func (r *glViewer) releaseBatch(b *glBatch) error { r.Call("deleteBuffer", b.buffer); return nil }

func (r *glViewer) collect(s *Scene, views []glView) (Mat4, error) {
	r.hasFeeds = false
	s.Visit(func(o *Object) {
		if o.Material != nil && o.Material.View != nil {
			r.hasFeeds = true
		}
	})
	clear(r.queue)
	r.queue = r.queue[:0]
	for _, e := range r.batches {
		b := e.value
		b.count, b.dirty, b.visible = 0, false, false
	}
	for i := range views {
		views[i].clip = frustum(views[i].vp)
	}
	direction := unit(s.frameLights.sun.Direction, Vec3{0, -1, 0})
	light := Camera{Target: direction}
	view := light.view()
	var low, high Vec3
	hasCaster := false
	var err error
	s.renderVertexItems(func(d drawItem) bool { return true }, func(d drawItem, cpuPose *Geometry) {
		if err != nil {
			return
		}
		g, o := d.geometry, d.object
		var scratch vertexWeights
		weights := o.poseWeights(&scratch)
		direct := g.program != nil && g.program.direct
		posed := g
		var layout *deformLayout
		var palette *glPalette
		var joints []Mat4
		if cpuPose != nil {
			posed = cpuPose
		} else if o.deformable() {
			var mesh glMesh
			mesh, err = r.meshes.get(g, r.mesh)
			if err != nil {
				return
			}
			layout = mesh.layout
			if layout == nil {
				if !direct || len(g.morphs)+len(g.influences) != 0 {
					posed = s.cpuPose(o)
					direct = false
				}
			} else if o.skin != nil {
				palette, err = r.palette(s, o.skin)
				if err != nil {
					return
				}
				joints = palette.joints
			}
		}
		bounds := func(transform Mat4) (Vec3, Vec3) {
			lo, hi := layout.bounds(posed, transform, weights, joints)
			if direct {
				m := g.program.graph.Margin
				delta := Vec3{m, m, m}
				lo = lo.Sub(delta)
				hi = hi.Add(delta)
			}
			return lo, hi
		}
		lo, hi := bounds(d.transform)
		// Share extraction, skinning, shadow rendering and camera feeds across
		// the views. Geometry visible only to the second eye must survive.
		visible := g.primitive != TriangleList
		for i := range views {
			if visible || views[i].clip.contains(lo, hi) {
				visible = true
				break
			}
		}
		if !visible {
			s.stats.Culled++
		}
		cast := s.frameLights.sun.Shadows && d.shadows && !d.mat.transparent()
		if !visible && !cast && !r.hasFeeds {
			return
		}
		if cast {
			a, b := bounds(view.Mul4(d.transform))
			if !hasCaster {
				low, high, hasCaster = a, b, true
			}
			for i := range 3 {
				low[i] = min(low[i], a[i])
				high[i] = max(high[i], b[i])
			}
		}
		k := batchKey{geometry: g, mat: d.mat, mirrored: d.transform.Det() < 0, cast: cast}
		if d.mat.transparent() || o.deformable() {
			k.unique = o
		}
		b, _ := r.batches.get(k, func(key batchKey) (*glBatch, error) {
			b := &glBatch{batchKey: key, buffer: r.Call("createBuffer")}
			var rows [MapCount][6]float32
			for i, transform := range key.mat.Transforms {
				if transform != nil {
					rows[i] = transform.rows()
					b.transformMask |= 1 << i
				}
			}
			if b.transformMask != 0 {
				buf, _ := binary.Append(nil, binary.LittleEndian, rows)
				b.uvRows = js.Global().Get("Float32Array").New(byteArray(buf).Get("buffer"))
			}
			return b, nil
		})
		if b.count == 0 {
			r.queue = append(r.queue, b)
			b.depth = lo.Add(hi).Mul(.5).Sub(s.Camera.Position).LenSqr()
			b.mesh, err = r.meshes.get(g, r.mesh)
			if err != nil {
				return
			}
			b.palette = palette
			if b.mesh.layout != nil {
				b.setWeights(weights)
			} else if !direct && (o.deformable() || len(g.influences) > 0) {
				vertices, _, _ := posed.drawBuffers()
				b.vertices, err = binary.Append(b.vertices[:0], binary.LittleEndian, vertices)
			}
		}
		b.visible = b.visible || visible
		if b.count == len(b.matrices) {
			b.matrices = append(b.matrices, d.transform)
			b.dirty = true
		} else if b.matrices[b.count] != d.transform {
			b.matrices[b.count] = d.transform
			b.dirty = true
		}
		b.count++
	})
	if err != nil {
		return Mat4{}, err
	}
	sort.SliceStable(r.queue, func(i, j int) bool {
		a, b := r.queue[i], r.queue[j]
		if a.mat.transparent() != b.mat.transparent() {
			return b.mat.transparent()
		}
		return a.mat.transparent() && a.depth > b.depth
	})
	for _, b := range r.queue {
		if !b.dirty {
			continue
		}
		r.Call("bindBuffer", vertexBuffer, b.buffer)
		const perWindow = uploadBytes / 64
		for start := 0; start < b.count; start += perWindow {
			buf := r.transfer.scratch[:0]
			for _, m := range b.matrices[start:min(start+perWindow, b.count)] {
				for _, v := range m {
					buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(v))
				}
			}
			r.bufferWindow(vertexBuffer, 0x88e8, b.count*64, start*64, buf)
		}
		s.stats.UploadBytes += b.count * 64
		b.matrices = b.matrices[:b.count]
	}
	if !hasCaster {
		return Mat4{}, nil
	}
	border := max(.001, high.Sub(low).Len()*.025)
	low = low.Sub(Vec3{border, border, border * 42})
	high = high.Add(Vec3{border, border, border})
	return mgl32.Ortho(low[0], high[0], low[1], high[1], -high[2], -low[2]).Mul4(view), nil
}

const shadowSize = 1024
const framebuffer = 0x8d40

func (r *glViewer) shadowTarget() error {
	if !r.shadow.Truthy() {
		r.shadow = r.Call("createTexture")
		r.Call("bindTexture", texture2D, r.shadow)
		r.Call("texImage2D", texture2D, 0, 0x81a6, shadowSize, shadowSize, 0, 0x1902, 0x1405, js.Null())
		for _, p := range []int{0x2801, 0x2800} {
			r.Call("texParameteri", texture2D, p, 0x2600)
		}
		r.shadowFBO = r.Call("createFramebuffer")
		r.Call("bindFramebuffer", framebuffer, r.shadowFBO)
		r.Call("framebufferTexture2D", framebuffer, 0x8d00, texture2D, r.shadow, 0)
		r.Call("drawBuffers", []any{0})
		r.Call("readBuffer", 0)
		if r.Call("checkFramebufferStatus", framebuffer).Int() != 0x8cd5 {
			return errors.New("scene3d: incomplete shadow framebuffer")
		}
	} else {
		r.Call("bindFramebuffer", framebuffer, r.shadowFBO)
	}
	return nil
}

func (r *glViewer) setupLights(s *Scene) {
	var data [16 * 20]float32
	n := 0
	for _, l := range s.frameLights.local {
		if l.Intensity <= 0 || l.Range <= 0 {
			continue
		}
		if n >= 16 {
			break
		}
		p := data[n*20:]
		copy(p, l.Position[:])
		p[3] = l.Range
		color := l.Color.Mul(l.Intensity)
		copy(p[4:], color[:])
		p[7] = float32(l.Type)
		dir := unit(l.Direction, Vec3{0, -1, 0})
		copy(p[8:], dir[:])
		p[11] = float32(math.Cos(float64(l.Outer)))
		right := unit(dir.Cross(unit(l.Up, Vec3{0, 1, 0})), Vec3{1, 0, 0}).Mul(.5 * l.Width)
		copy(p[12:], right[:])
		p[15] = float32(math.Cos(float64(l.Inner)))
		up := unit(right.Cross(dir), Vec3{0, 0, 1}).Mul(l.Height * .5)
		copy(p[16:], up[:])
		if l.TwoSided {
			p[19] = 1
		}
		n++
	}
	for _, sun := range s.frameLights.extra {
		if n >= 16 {
			break
		}
		p := data[n*20:]
		copy(p[4:], sun.Color[:])
		p[7] = 5
		copy(p[8:], sun.Direction[:])
		n++
	}
	r.Call("uniform1i", r.uniforms["lightCount"], n)
	if n > 0 {
		buf, _ := binary.Append(r.transfer.scratch[:0], binary.LittleEndian, data[:n*20])
		js.CopyBytesToJS(r.transfer.bytes, buf)
		r.Call("uniform4fv", r.uniforms["lights[0]"], r.transfer.floats, 0, n*20)
	}
}
