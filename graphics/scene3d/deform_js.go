//go:build !scene3d_webgpu

package scene3d

import (
	"encoding/binary"
	"math"
	"syscall/js"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type glPalette struct {
	joints []Mat4
	tex    js.Value
	bytes  []byte
}

func (r *glViewer) deletePalette(p *glPalette) error { return r.deleteTexture(p.tex) }

func (r *glViewer) floatTexture(width, height int, data js.Value) js.Value {
	tex := r.Call("createTexture")
	r.Call("bindTexture", texture2D, tex)
	for _, p := range [...]int{0x2801, 0x2800} {
		r.Call("texParameteri", texture2D, p, 0x2600) // NEAREST
	}
	r.Call("texImage2D", texture2D, 0, 0x8814, width, height, 0, rgba, 0x1406, data) // RGBA32F
	return tex
}

// A skin can be shared by many primitives and views. Upload it once on
// the first use of the frame, and skip the write for a stationary pose.
func (r *glViewer) palette(s *Scene, sk *skin) (*glPalette, error) {
	if e := r.palettes[sk]; e != nil && e.used {
		return e.value, nil
	}
	p, err := r.palettes.get(sk, func(sk *skin) (*glPalette, error) {
		return &glPalette{joints: make([]Mat4, sk.size())}, nil
	})
	if err != nil {
		return nil, err
	}
	sk.fill(p.joints)
	changed := !p.tex.Truthy()
	if changed {
		p.bytes = make([]byte, 64*len(p.joints))
	}
	for i, m := range p.joints {
		for j, v := range m {
			dst := p.bytes[64*i+4*j:]
			x := math.Float32bits(v)
			if binary.LittleEndian.Uint32(dst) != x {
				changed = true
				binary.LittleEndian.PutUint32(dst, x)
			}
		}
	}
	if changed {
		r.Call("activeTexture", texture0+r.deformUnit+1)
		js.CopyBytesToJS(r.transfer.bytes, p.bytes)
		if !p.tex.Truthy() {
			p.tex = r.floatTexture(4, len(p.joints), r.transfer.floats)
		} else {
			r.Call("bindTexture", texture2D, p.tex)
			r.Call("texSubImage2D", texture2D, 0, 0, 0, 4, len(p.joints), rgba, 0x1406, r.transfer.floats)
		}
		s.stats.UploadBytes += len(p.bytes)
	}
	return p, nil
}

func (r *glViewer) uploadDeformation(m *glMesh, g *Geometry) error {
	source := g
	if g.primitive != TriangleList {
		if !g.expandTargets() {
			return nil
		}
		targets, attrs := g.uploadTargets()
		g = &Geometry{primitive: g.primitive, indices: g.indices, vertices: g.vertices, influences: g.influences, morphs: targets, attributes: attrs}
	}
	d := g.deformation(r.maxTextureSize)
	if d == nil {
		return nil
	}
	m.layout = d
	if d.width > 0 {
		r.Call("activeTexture", texture0+r.deformUnit)
		d.uploadRows(g, r.transfer.scratch, func(row int, data []byte) {
			js.CopyBytesToJS(r.transfer.bytes, data)
			height := len(data) / (d.width * 16)
			if height == d.height {
				m.deltas = r.floatTexture(d.width, d.height, r.transfer.floats)
				return
			}
			if row == 0 {
				m.deltas = r.floatTexture(d.width, d.height, js.Null())
			}
			r.Call("texSubImage2D", texture2D, 0, 0, row, d.width, height, rgba, 0x1406, r.transfer.floats)
		})
	}
	if len(g.influences) > 0 {
		m.skin = r.Call("createBuffer")
		r.Call("bindBuffer", vertexBuffer, m.skin)
		if err := uploadStatic(r, vertexBuffer, source.uploadSkin(true)); err != nil {
			return err
		}
		r.Call("enableVertexAttribArray", 10)
		r.Call("vertexAttribPointer", 10, 4, 0x1403, false, 24, 0)
		r.Call("enableVertexAttribArray", 11)
		r.Call("vertexAttribPointer", 11, 4, 0x1406, false, 24, 8)
	}
	return nil
}

func (b *glBatch) setWeights(weights []float32) {
	// Pack active planes per instance. renderItems routes denser poses
	// through the CPU. All sample deltas stay resident in one texture.
	targets := b.mesh.layout.targets
	n := min(len(targets), gfx.MaxActiveMorphs)
	b.activeMorphs = 0
	if n == 0 {
		return
	}
	if !b.weights.Truthy() {
		b.weightBytes = make([]byte, n*12)
		b.weightView = js.Global().Get("Uint8Array").New(len(b.weightBytes))
		buf := b.weightView.Get("buffer")
		b.weights = js.Global().Get("Float32Array").New(buf, 0, n)
		b.planes = js.Global().Get("Int32Array").New(buf, n*4, 2*n)
	}
	for k, w := range weights[:min(len(weights), len(targets))] {
		if w == 0 || !finite(w) {
			continue
		}
		i := b.activeMorphs
		binary.LittleEndian.PutUint32(b.weightBytes[i*4:], math.Float32bits(w))
		meta := b.weightBytes[n*4+i*8:]
		binary.LittleEndian.PutUint32(meta, uint32(targets[k][0]))
		binary.LittleEndian.PutUint32(meta[4:], uint32(targets[k][1]))
		b.activeMorphs++
	}
	if b.activeMorphs > 0 {
		js.CopyBytesToJS(b.weightView, b.weightBytes)
	}
}

func (r *glViewer) bindDeformation(b *glBatch) {
	m := &b.mesh
	deltas, joints := r.white, r.white
	count, vertices := 0, 0
	if m.deltas.Truthy() && b.activeMorphs > 0 {
		deltas = m.deltas
		count, vertices = b.activeMorphs, m.layout.vertices
		r.Call("uniform2iv", r.uniforms["planes[0]"], b.planes)
		r.Call("uniform1fv", r.uniforms["morphWeights[0]"], b.weights)
	}
	if b.palette != nil {
		joints = b.palette.tex
	}
	r.Call("uniform3i", r.uniforms["deformation"], count, vertices, b.palette != nil)
	r.Call("activeTexture", texture0+r.deformUnit)
	r.Call("bindTexture", texture2D, deltas)
	r.Call("activeTexture", texture0+r.deformUnit+1)
	r.Call("bindTexture", texture2D, joints)
}
