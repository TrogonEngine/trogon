package assets

import (
	"bytes"
	"encoding/binary"
	"math"
	"reflect"
	"strings"
	"testing"
)

func BenchmarkAssetBuffers(b *testing.B) {
	m := &Mesh{Layout: StandardLayout, VertexCount: 100000, Vertices: make([]byte, 100000*48), IndexFormat: Index32, Indices: make([]byte, 600000*4)}
	for j := range 8 {
		t := MorphTarget{Name: "target" + string(rune('A'+j)), Vertices: make([]uint32, 16384)}
		for i := range t.Vertices {
			t.Vertices[i] = uint32(5 * i)
		}
		for _, d := range []*MorphDeltas{&t.Position, &t.Normal} {
			d.Scale = 1
			d.Q = make([][3]int16, len(t.Vertices))
			for i := range d.Q {
				d.Q[i] = [3]int16{int16(i), -7, 32}
			}
		}
		m.Morphs = append(m.Morphs, t)
	}
	data := m.encodeMorphs()
	lim := DefaultLimits()
	b.Run("EncodeMorphs", func(b *testing.B) {
		for b.Loop() {
			m.encodeMorphs()
		}
	})
	b.Run("DecodeMorphs", func(b *testing.B) {
		for b.Loop() {
			out := Mesh{VertexCount: m.VertexCount}
			if err := out.decodeMorphs(data, lim); err != nil {
				b.Fatal(err)
			}
		}
	})
	m.Morphs = nil
	b.Run("MeshData", func(b *testing.B) {
		for b.Loop() {
			if _, err := m.MeshData(); err != nil {
				b.Fatal(err)
			}
		}
	})
	s := &Shader{Name: "test", Files: []string{"test.wgsl"}, Source: strings.Repeat("let k = normalize(transform * pos);\n", 32768), Lines: make([]LineOrigin, 32768)}
	for i := range s.Lines {
		s.Lines[i].Line = uint32(i + 1)
	}
	b.Run("EncodeShader", func(b *testing.B) {
		for b.Loop() {
			EncodeShader(GUID{}, s)
		}
	})
}

func TestMorphBlockEncoding(t *testing.T) {
	for _, count := range []uint32{65536, 65537} {
		last := count - 1
		target := MorphTarget{Name: "x", Weight: 0.5, Vertices: []uint32{7, last},
			Position: MorphDeltas{Scale: 1, Q: [][3]int16{{-1, 2, 3}, {4, -5, 6}}},
			Tangent:  MorphDeltas{Scale: 2, Q: [][3]int16{{7, 8, -9}, {10, 11, 12}}}}
		src := Mesh{VertexCount: count, Morphs: []MorphTarget{target}}
		var want enc
		want.u32(1)
		want.str("x")
		want.f32(.5)
		want.f32(1)
		want.f32(0)
		want.f32(2)
		want.u32(2)
		for _, v := range target.Vertices {
			if count == 65536 {
				want.u16(uint16(v))
			} else {
				want.u32(v)
			}
		}
		for _, x := range []int16{-1, 2, 3, 4, -5, 6, 7, 8, -9, 10, 11, 12} {
			want.u16(uint16(x))
		}
		data := src.encodeMorphs()
		if !bytes.Equal(data, want.b) {
			t.Fatalf("%d vertices: unexpected morph bytes %x", count, data)
		}
		for i := range data {
			dst := Mesh{VertexCount: count}
			if err := dst.decodeMorphs(data[:i], DefaultLimits()); err == nil {
				t.Fatalf("accepted %d of %d bytes", i, len(data))
			}
		}
		dst := Mesh{VertexCount: count}
		if err := dst.decodeMorphs(data, DefaultLimits()); err != nil {
			t.Fatal(err)
		}
		clear(data)
		if !reflect.DeepEqual(dst.Morphs, src.Morphs) {
			t.Errorf("%d vertices: changed or aliased morphs", count)
		}
	}
}

func TestMeshBufferOwnership(t *testing.T) {
	for _, format := range []IndexFormat{Index16, Index32} {
		var idx enc
		if format == Index16 {
			idx.u16(65535)
		} else {
			idx.u32(65535)
		}
		raw := append([]byte{0}, idx.b...)
		vertices := make([]byte, 25)
		binary.LittleEndian.PutUint32(vertices[1:], 0x80000000)
		binary.LittleEndian.PutUint32(vertices[21:], 0x7fc00123)
		m := Mesh{Layout: AttrPosition | AttrNormal, Vertices: vertices[1:], IndexFormat: format, Indices: raw[1:], LODs: []MeshLOD{{Indices: raw[1:]}}}
		d, err := m.MeshData()
		if err != nil {
			t.Fatal(err)
		}
		clear(vertices)
		clear(raw)
		if len(d.Vertices) != 6 || math.Float32bits(d.Vertices[0]) != 0x80000000 || math.Float32bits(d.Vertices[5]) != 0x7fc00123 || d.Indices[0] != 65535 || d.LODs[0].Indices[0] != 65535 {
			t.Errorf("changed or aliased data for format %d", format)
		}
	}
}

func TestShaderBufferEncoding(t *testing.T) {
	for _, source := range []string{"", "a", "a\n", "a\n\nb", "α\nβ\n"} {
		s := Shader{Name: "shader", Source: source, Files: []string{"a", "b"}}
		var h, l enc
		h.str(s.Name)
		h.u32(2)
		h.str("a")
		h.str("b")
		lines := strings.Split(strings.TrimSuffix(source, "\n"), "\n")
		if source == "" {
			lines = nil
		}
		l.u32(uint32(len(lines)))
		for i := range lines {
			o := LineOrigin{File: uint32(i % 2), Line: uint32(256 + i)}
			s.Lines = append(s.Lines, o)
			l.u32(o.File)
			l.u32(o.Line)
		}
		c := Container{Kind: KindShader, FormatVersion: ShaderFormatVersion}
		c.Add(ChunkShaderHeader, h.b)
		c.Add(ChunkShaderSource, []byte(source))
		c.Add(ChunkShaderLines, l.b)
		got := EncodeShader(GUID{}, &s)
		if !bytes.Equal(c.Encode(), got) {
			t.Fatalf("shader bytes changed for %q", source)
		}
		if _, _, err := DecodeShader(got, DefaultLimits()); err != nil {
			t.Fatal(err)
		}
	}
}
