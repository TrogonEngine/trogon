package main

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

type mesh struct {
	v   [][3]float32
	idx []uint32
}

func (m *mesh) face(f []int) error {
	if len(f) < 3 {
		return errors.New("face needs three vertices")
	}
	for i, n := range f {
		if n < 0 || n >= len(m.v) {
			return errors.New("vertex index out of range")
		}
		if i >= 2 {
			m.idx = append(m.idx, uint32(f[0]), uint32(f[i-1]), uint32(n))
		}
	}
	if len(m.idx) > 12000000 {
		return errors.New("too many triangles")
	}
	return nil
}

func (m *mesh) obj(r io.Reader) error {
	s := bufio.NewScanner(r)
	for s.Scan() {
		line, _, _ := strings.Cut(s.Text(), "#")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "v":
			if len(f) < 4 {
				return errors.New("incomplete vertex")
			}
			var p [3]float32
			for i := range p {
				v, err := strconv.ParseFloat(f[i+1], 32)
				if err != nil {
					return err
				}
				p[i] = float32(v)
			}
			m.v = append(m.v, p)
		case "f":
			var face []int
			for _, field := range f[1:] {
				x, _, _ := strings.Cut(field, "/")
				v, err := strconv.Atoi(x)
				if err != nil {
					return err
				}
				if v < 0 {
					v += len(m.v) + 1
				}
				face = append(face, v-1)
			}
			if err := m.face(face); err != nil {
				return err
			}
		}
	}
	return s.Err()
}

// Binary FBX geometry in local coordinates. Skip unrelated records by their
// absolute end offsets. Retain separate meshes instead of welding objects.
func fbx(data []byte) ([]mesh, error) {
	if len(data) < 27 || string(data[:23]) != "Kaydara FBX Binary  \x00\x1a\x00" {
		return nil, errors.New("expected binary FBX")
	}
	le := binary.LittleEndian
	size := 4
	if le.Uint32(data[23:]) >= 7500 {
		size = 8
	}
	field := func(b []byte) uint64 {
		if size == 8 {
			return le.Uint64(b)
		}
		return uint64(le.Uint32(b))
	}
	var meshes []mesh
	budget := 128 << 20
	var walk func(int, int, *mesh) error
	walk = func(pos, end int, m *mesh) error {
		for pos+3*size+1 <= end {
			h := data[pos:]
			next := field(h)
			if next == 0 {
				break
			}
			n := int(h[3*size])
			off := pos + 3*size + 1
			if next > uint64(end) || next < uint64(off+n) {
				return errors.New("bad FBX offsets")
			}
			name := string(data[off : off+n])
			off += n
			plen := field(h[2*size:])
			if plen > next-uint64(off) {
				return errors.New("bad FBX properties")
			}
			props := data[off : off+int(plen)]
			child := off + len(props)
			pos = int(next)
			if name == "Objects" && m == nil {
				return walkObjects(data, child, pos, size, field, func(a, b int) error {
					var g mesh
					if err := walk(a, b, &g); err != nil {
						return err
					}
					if len(g.idx) > 0 {
						meshes = append(meshes, g)
					}
					return nil
				})
			}
			if m == nil || name != "Vertices" && name != "PolygonVertexIndex" {
				continue
			}
			if len(props) < 13 {
				return errors.New("short array")
			}
			count, enc, stored := int(le.Uint32(props[1:])), le.Uint32(props[5:]), int(le.Uint32(props[9:]))
			stride := 4
			if props[0] == 'd' {
				stride = 8
			}
			if count > budget/stride || stored > len(props)-13 {
				return errors.New("FBX array too large")
			}
			budget -= count * stride
			raw := props[13 : 13+stored]
			if enc == 1 {
				z, err := zlib.NewReader(bytes.NewReader(raw))
				if err != nil {
					return err
				}
				raw, err = io.ReadAll(io.LimitReader(z, int64(count*stride+1)))
				z.Close()
				if err != nil {
					return err
				}
			}
			if len(raw) != count*stride || enc > 1 {
				return errors.New("FBX array length mismatch")
			}
			if name == "Vertices" {
				if (props[0] != 'd' && props[0] != 'f') || count%3 != 0 {
					return errors.New("bad vertex type")
				}
				for i := 0; i < count; i += 3 {
					var v [3]float32
					for j := range v {
						if stride == 8 {
							v[j] = float32(math.Float64frombits(le.Uint64(raw)))
						} else {
							v[j] = math.Float32frombits(le.Uint32(raw))
						}
						raw = raw[stride:]
					}
					m.v = append(m.v, v)
				}
			} else {
				if props[0] != 'i' {
					return errors.New("bad face type")
				}
				var f []int
				for i := 0; i < count; i++ {
					x := int(int32(le.Uint32(raw)))
					raw = raw[4:]
					if x >= 0 {
						f = append(f, x)
						continue
					}
					f = append(f, ^x)
					if err := m.face(f); err != nil {
						return err
					}
					f = f[:0]
				}
				if len(f) > 0 {
					return errors.New("unfinished polygon")
				}
			}
		}
		return nil
	}
	err := walk(27, len(data), nil)
	return meshes, err
}

func walkObjects(data []byte, start, end, size int, field func([]byte) uint64, geometry func(int, int) error) error {
	for pos := start; pos+3*size+1 <= end; {
		h := data[pos:]
		next := field(h)
		if next == 0 {
			break
		}
		n := int(h[3*size])
		off := pos + 3*size + 1
		if next > uint64(end) || next < uint64(off+n) {
			return errors.New("bad FBX object")
		}
		plen := field(h[2*size:])
		if plen > next-uint64(off+n) {
			return errors.New("bad object length")
		}
		if string(data[off:off+n]) == "Geometry" {
			if err := geometry(off+n+int(plen), int(next)); err != nil {
				return err
			}
		}
		pos = int(next)
	}
	return nil
}

func model(r io.Reader, ext string, out io.Writer) error {
	var meshes []mesh
	if ext == ".obj" {
		var m mesh
		if err := m.obj(r); err != nil {
			return err
		}
		meshes = []mesh{m}
	} else {
		b, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		meshes, err = fbx(b)
		if err != nil {
			return err
		}
	}
	if len(meshes) == 0 {
		return errors.New("no mesh")
	}
	doc := gltf.NewDocument()
	for i, m := range meshes {
		if len(m.idx) == 0 {
			return errors.New("no triangles")
		}
		for _, v := range m.v {
			for _, x := range v {
				if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
					return errors.New("invalid vertex")
				}
			}
		}
		idx := modeler.WriteIndices(doc, m.idx)
		position := modeler.WritePosition(doc, m.v)
		doc.Meshes = append(doc.Meshes, &gltf.Mesh{Primitives: []*gltf.Primitive{{Indices: &idx, Attributes: gltf.PrimitiveAttributes{gltf.POSITION: position}}}})
		doc.Nodes = append(doc.Nodes, &gltf.Node{Name: fmt.Sprintf("Mesh%d", i), Mesh: gltf.Index(i)})
		doc.Scenes[0].Nodes = append(doc.Scenes[0].Nodes, i)
	}
	enc := gltf.NewEncoder(out)
	enc.AsBinary = true
	return enc.Encode(doc)
}
