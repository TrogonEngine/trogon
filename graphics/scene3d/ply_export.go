package scene3d

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// WritePLY saves the current pose in world space, with per-vertex sRGB
// and straight alpha. Points alone need no connectivity. In a mixed file
// an explicit point element distinguishes them from face and edge vertices.
func (o *Object) WritePLY(w io.Writer) error {
	var parts []drawItem
	var vertices, faces, edges, points uint64
	o.walk(o.parentMatrix(), true, func(d drawItem) {
		g := d.geometry
		parts = append(parts, d)
		vertices += uint64(plyVertexCount(g))
		faces += uint64(g.Triangles())
		edges += uint64(g.Lines())
		points += uint64(g.Points())
	})
	if vertices == 0 || vertices > math.MaxInt32 {
		return errors.New("scene3d: invalid PLY vertex count")
	}
	buf := bufio.NewWriter(w)
	fmt.Fprintf(buf, "ply\nformat binary_little_endian 1.0\nelement vertex %d\n", vertices)
	for _, name := range []string{"x", "y", "z", "nx", "ny", "nz", "s", "t"} {
		fmt.Fprintf(buf, "property float %s\n", name)
	}
	for _, name := range []string{"red", "green", "blue", "alpha"} {
		fmt.Fprintf(buf, "property uchar %s\n", name)
	}
	if faces != 0 {
		fmt.Fprintf(buf, "element face %d\nproperty list uchar int vertex_indices\n", faces)
	}
	if edges != 0 {
		fmt.Fprintf(buf, "element edge %d\nproperty int vertex1\nproperty int vertex2\n", edges)
	}
	if points != 0 && faces+edges != 0 {
		fmt.Fprintf(buf, "element point %d\nproperty int vertex_index\n", points)
	}
	fmt.Fprintln(buf, "end_header")
	var record [36]byte
	le := binary.LittleEndian
	for _, d := range parts {
		g := d.object.posed()
		normal := d.transform.Inv().Transpose()
		for j := range plyVertexCount(g) {
			i := uint32(j)
			if g.primitive == PointList {
				i = g.indices[j]
			}
			data := g.vertices[int(i)*stride:]
			p := d.transform.Mul4x1(Vec3(data[:3]).Vec4(1))
			n := unit(normal.Mul4x1(Vec3(data[3:6]).Vec4(0)).Vec3(), Vec3{0, 0, 1})
			for k, f := range [8]float32{p[0], p[1], p[2], n[0], n[1], n[2], data[6], data[7]} {
				le.PutUint32(record[k*4:], math.Float32bits(f))
			}
			c := d.vertexColor(i)
			rgb := colorHex(c)
			record[32], record[33], record[34], record[35] = byte(rgb>>16), byte(rgb>>8), byte(rgb), byte(min(1, max(0, c[3]))*255+.5)
			if _, err := buf.Write(record[:]); err != nil {
				return err
			}
		}
	}
	for mode, n := range []uint64{faces, edges, points} {
		if n == 0 || points == vertices {
			continue
		}
		base := uint32(0)
		for _, d := range parts {
			g := d.geometry
			switch mode {
			case 0:
				mirrored := d.transform.Det() < 0
				for i := range g.Triangles() {
					tri := [3]uint32(g.indices[i*3 : i*3+3])
					if mirrored {
						tri[1], tri[2] = tri[2], tri[1]
					}
					record[0] = 3
					for k, id := range tri {
						le.PutUint32(record[1+4*k:], base+id)
					}
					if _, err := buf.Write(record[:13]); err != nil {
						return err
					}
				}
			case 1:
				for i := range g.Lines() {
					a, b := g.endpoints(i)
					le.PutUint32(record[:], base+a)
					le.PutUint32(record[4:], base+b)
					if _, err := buf.Write(record[:8]); err != nil {
						return err
					}
				}
			case 2:
				for i := range g.Points() {
					le.PutUint32(record[:], base+uint32(i))
					if _, err := buf.Write(record[:4]); err != nil {
						return err
					}
				}
			}
			base += uint32(plyVertexCount(g))
		}
	}
	return buf.Flush()
}

func plyVertexCount(g *Geometry) int {
	if g.primitive == PointList {
		return g.Points()
	}
	return len(g.vertices) / stride
}
