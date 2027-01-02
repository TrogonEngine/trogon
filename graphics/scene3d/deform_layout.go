package scene3d

import (
	"encoding/binary"
	"math"
	"math/bits"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// WebGL vertex textures store one contiguous plane per channel, with
// both UV sets sharing a texel. gl_VertexID addresses the indexed vertex.
const (
	planePosition = 1 << iota
	planeNormal
	planeTangent
	planeUV
	planeColor
)

const maxDeformTexels = 4 << 20

type deformLayout struct {
	width, height, vertices int
	targets                 [][2]int32 // first texel and channel mask
	shifts                  []deformBox
	joints                  []deformBox
}

type deformBox struct {
	lo, hi Vec3
	used   bool
}

func (b *deformBox) include(p Vec3) {
	if !b.used {
		b.lo, b.hi, b.used = p, p, true
		return
	}
	for i := range 3 {
		b.lo[i] = min(b.lo[i], p[i])
		b.hi[i] = max(b.hi[i], p[i])
	}
}

func (g *Geometry) deformation(maxSize int) *deformLayout {
	if (g.primitive == TriangleList && g.cpuTriangles()) || len(g.morphs)+len(g.influences) == 0 {
		return nil
	}
	d := &deformLayout{vertices: len(g.vertices) / stride}
	if g.primitive != TriangleList {
		d.vertices = 4 * (g.Points() + g.Lines())
	}
	texels := 0
	for k, mt := range g.morphs {
		mask := 0
		var shift deformBox
		if len(mt.Position) != 0 {
			mask |= planePosition
			for _, v := range mt.Position {
				shift.include(Vec3(v))
			}
			if len(mt.Position) < d.vertices {
				shift.include(Vec3{})
			}
		}
		if len(mt.Normal) != 0 {
			mask |= planeNormal
		}
		if len(mt.Tangent) != 0 {
			mask |= planeTangent
		}
		if len(g.attributes) > 0 {
			a := &g.attributes[k]
			if a.uv[0] != nil || a.uv[1] != nil {
				mask |= planeUV
			}
			if a.color != nil {
				mask |= planeColor
			}
		}
		d.targets = append(d.targets, [2]int32{int32(texels), int32(mask)})
		d.shifts = append(d.shifts, shift)
		texels += d.vertices * bits.OnesCount(uint(mask))
	}
	if texels > 0 {
		d.width = min(texels, maxSize, 4096)
		if d.width <= 0 {
			return nil
		}
		d.height = (texels + d.width - 1) / d.width
		// Bound the temporary Wasm allocation and the GPU copy separately.
		if d.height > maxSize || d.width*d.height > maxDeformTexels {
			return nil
		}
	}
	if len(g.influences) > 0 {
		d.joints = make([]deformBox, gfx.MaxPaletteJoints)
		for _, v := range g.indices {
			f := &g.influences[v]
			for j, w := range f.Weights {
				if w != 0 && int(f.Joints[j]) < len(d.joints) {
					d.joints[f.Joints[j]].include(g.point(v))
				}
			}
		}
	}
	return d
}

// Each side of a WebGL upload uses at most this much scratch space.
const uploadBytes = 256 << 10

// Pack complete rows into one reusable window. Vertex IDs within a
// morph are ascending, so even sparse channels only require one pass.
// The receiver consumes the rows synchronously before the window is reused.
func (d *deformLayout) uploadRows(g *Geometry, scratch []byte, send func(row int, data []byte)) {
	if d.width == 0 {
		return
	}
	rowBytes := d.width * 16 // RGBA32F
	rows := min(d.height, len(scratch)/rowBytes)
	if rows == 0 {
		panic("scene3d: deformation upload needs at least one row")
	}
	buf := scratch[:rows*rowBytes]
	clear(buf)
	first := 0
	write := func(texel, component int, v []float32) {
		at := texel*16 + component*4
		for at >= first+len(buf) {
			send(first/rowBytes, buf)
			first += len(buf)
			clear(buf)
		}
		for j, x := range v {
			binary.LittleEndian.PutUint32(buf[at-first+4*j:], math.Float32bits(x))
		}
	}
	for k, mt := range g.morphs {
		at := int(d.targets[k][0])
		for _, delta := range [...][][3]float32{mt.Position, mt.Normal, mt.Tangent} {
			if len(delta) == 0 {
				continue
			}
			for i, v := range delta {
				write(at+int(mt.Vertices[i]), 0, v[:])
			}
			at += d.vertices
		}
		if len(g.attributes) == 0 {
			continue
		}
		a := &g.attributes[k]
		if d.targets[k][1]&planeUV != 0 {
			for i := range d.vertices {
				for set, uv := range a.uv {
					if uv != nil {
						write(at+i, set*2, uv[i][:])
					}
				}
			}
			at += d.vertices
		}
		for i, c := range a.color {
			write(at+i, 0, c[:])
		}
	}
	// A sparse last plane may end in several windows of zeros.
	for first < d.height*rowBytes {
		send(first/rowBytes, buf[:min(len(buf), d.height*rowBytes-first)])
		first += len(buf)
		if first < d.height*rowBytes {
			clear(buf)
		}
	}
}

// The weighted point of a skin lies inside the union's enclosing box
// because influences are nonnegative and normalized. Bounds cost one
// transform per used joint, independent of the number of vertices.
func (d *deformLayout) bounds(g *Geometry, model Mat4, weights []float32, palette []Mat4) (Vec3, Vec3) {
	if d == nil {
		return g.box(model)
	}
	var lo, hi Vec3
	for i, b := range d.shifts {
		if !b.used || i >= len(weights) || !finite(weights[i]) {
			continue
		}
		for j := range 3 {
			x, y := b.lo[j]*weights[i], b.hi[j]*weights[i]
			lo[j] += min(x, y)
			hi[j] += max(x, y)
		}
	}
	if len(palette) == 0 {
		g.boundsOnce.Do(g.measure)
		return transformBox(model, g.center.Add(lo.Add(hi).Mul(.5)), g.half.Add(hi.Sub(lo).Mul(.5)))
	}
	var box deformBox
	for i, m := range palette {
		b := &d.joints[i]
		if !b.used {
			continue
		}
		a, z := b.lo.Add(lo), b.hi.Add(hi)
		low, high := transformBox(model.Mul4(m), a.Add(z).Mul(.5), z.Sub(a).Mul(.5))
		box.include(low)
		box.include(high)
	}
	return box.lo, box.hi
}
