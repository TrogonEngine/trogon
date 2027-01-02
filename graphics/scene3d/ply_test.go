package scene3d

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
)

const plyTestHeader = "ply\nformat ascii 1.0\nelement vertex 1\nproperty float x\nproperty float y\nproperty float z\n"

func TestPLYPolygon(t *testing.T) {
	src := `ply
format ascii 1.0
comment concave face and independent point
element vertex 6
property float y
property float texture_u
property float x
property float texture_v
property float z
property uchar red
property uchar green
property uchar blue
property uchar alpha
element other 1
property list uchar short optional
element face 1
property uchar material
property list uchar int vertex_indices
element edge 1
property int vertex1
property int vertex2
element point 1
property uint vertex_index
end_header
0 0.5 0 0.2 0 255 0 0 255
0 0 2 0 0 0 255 0 255
2 0 2 0 0 0 0 255 255
1 0 1 0 0 255 255 255 255
2 0 0 0 0 255 255 255 255
8 0 9 0 1 20 180 222 123
3 1 2 3
0 5 0 1 2 3 4
1 3
5
`
	data := []byte(strings.ReplaceAll(src, "\n", "\r\n"))
	for range 3 {
		r, err := DecodePLY(context.Background(), data)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.children) != 3 {
			t.Fatal("lost primitive")
		}
		f, p, l := r.children[0], r.children[1], r.children[2]
		if f.Geometry.Triangles() != 3 || p.Geometry.Points() != 1 || l.Geometry.Lines() != 1 || !p.Material.Blend || f.Material.Blend {
			t.Fatal("wrong primitive type or blend")
		}
		if lo, hi, _ := f.Bounds(); lo != (Vec3{}) || hi != (Vec3{2, 2, 0}) {
			t.Fatal("point leaked into polygon bounds", lo, hi)
		}
		if got := p.Geometry.colors[0]; colorHex(got) != 0x14b4de || got[3] != float32(123)/255 {
			t.Fatal("point color", got)
		}
		var area float32
		found := false
		for _, v := range f.Geometry.indices {
			if f.Geometry.point(v) == (Vec3{}) {
				j := int(v)*stride + 6
				found = Vec2(f.Geometry.vertices[j:j+2]) == (Vec2{.5, .2})
			}
		}
		if !found {
			t.Fatal("lost texture coordinates")
		}
		err = r.faces(func(a, b, c Vec3) error { area += b.Sub(a).Cross(c.Sub(a))[2] / 2; return nil })
		if err != nil || area != 3 {
			t.Fatal("winding or area", err, area)
		}
		var b bytes.Buffer
		var loader Loader
		if err := loader.Export(r, ".PLY", &b); err != nil {
			t.Fatal(err)
		}
		data = b.Bytes()
	}
}

func TestPLYBigEndian(t *testing.T) {
	var b bytes.Buffer
	b.WriteString(strings.Replace(plyTestHeader, "ascii", "binary_big_endian", 1) + "property uint16 red\nproperty ushort blue\nproperty float green\nend_header\n")
	for _, v := range []any{[3]float32{2, 3, 1}, uint16(65535), uint16(0), float32(.5)} {
		if err := binary.Write(&b, binary.BigEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	r, err := DecodePLY(context.Background(), b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	p := r.children[0]
	if p.Geometry.point(0) != (Vec3{2, 3, 1}) || p.Geometry.Points() != 1 || colorHex(p.Geometry.colors[0]) != 0xff8000 {
		t.Fatal("endian or normalization error")
	}
	p.Position = Vec3{2, -3, 1}
	b.Reset()
	if err := p.WritePLY(&b); err != nil {
		t.Fatal(err)
	}
	o, err := DecodePLY(context.Background(), b.Bytes())
	if err != nil || o.children[0].Geometry.point(0) != (Vec3{4, 0, 2}) {
		t.Fatal("world-space point", err)
	}
	if modelFormat("scan.PLY?version=2") != "ply" {
		t.Fatal("loader dispatch")
	}
}

func TestPLYInvalid(t *testing.T) {
	valid := []byte(plyTestHeader + "end_header\n0 0 0")
	for i := range len(valid) {
		if _, err := DecodePLY(context.Background(), valid[:i]); err == nil {
			t.Fatalf("accepted %d-byte prefix", i)
		}
	}
	for _, bad := range []string{
		"end_header\n0 NaN 0", "end_header\n0 0 1e80", "property uchar x\nend_header\n1 2 3 4",
		"element face 1\nproperty list uint int vertex_index\nend_header\n1 2 3 4294967295",
		"element face 1\nproperty list uchar uint vertex_indices\nend_header\n1 2 3 3 0 0 1",
		"element edge 1\nproperty int vertex1\nproperty int vertex2\nend_header\n1 2 3 -1 0",
		"element edge 2147483648\nend_header\n1 2 3",
		"element vertex 1\nproperty float x\nend_header\n1 2 3 4",
		"property invalid value\nend_header\n1 2 3 4",
		"property list float int values\nend_header\n1 2 3 0",
	} {
		if _, err := DecodePLY(context.Background(), []byte(plyTestHeader+bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := DecodePLY(ctx, valid); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := Group("empty").WritePLY(io.Discard); err == nil {
		t.Fatal("empty PLY")
	}
}
