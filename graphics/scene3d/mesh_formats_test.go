package scene3d

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestOBJParts(t *testing.T) {
	const shape = `mtllib lib/paint.mtl
v 0 0 0 1 0 0
v 2 0 0 0 1 0
v 2 2 0
v 1 1 0
v 0 2 0
vt .25 .75
vn 0 0 -1
o Concave
usemtl Gloss
f -5/1 -4/1 -3/1 -2/1 -1/1
g Back
usemtl Clear
f 5//1 2//1 1//1`
	_, files := splitGLTF(t)
	files["lib/paint.mtl"] = []byte("newmtl Gloss\nKd .25 .5 1\nPr .25\nPm .8\nmap_Kd ../maps/a b.png\nnewmtl Clear\nTr .75\nKe 0 .2 .5\n")
	root, err := DecodeOBJ(context.Background(), []byte(shape), func(_ context.Context, name string) ([]byte, error) {
		return files[name], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(root.children) != 2 {
		t.Fatal("grouping")
	}
	a, b := root.children[0], root.children[1]
	g := a.Geometry
	if a.Name != "Concave" || b.Name != "Back" || g.Triangles() != 3 || b.Geometry.Triangles() != 1 {
		t.Fatal("groups or faces lost")
	}
	var area float32
	for j := 0; j < len(g.indices); j += 3 {
		i := g.indices[j : j+3]
		p := g.point(i[0])
		z := g.point(i[1]).Sub(p).Cross(g.point(i[2]).Sub(p))[2]
		if z <= 0 {
			t.Fatal("wrong winding or degenerate ear")
		}
		area += z * .5
	}
	if area != 3 || g.vertices[5] != 1 || g.vertices[6] != .25 || g.vertices[7] != .25 || g.colors[0] != ([4]float32{1, 0, 0, 1}) || b.Geometry.vertices[5] != -1 {
		t.Fatal("polygon attributes")
	}
	m := a.Material
	if m.BaseMap == nil || m.BaseMap.Pix[0] != 92 || m.Roughness != .25 || m.Metallic != .8 || m.Base[0] != .25 || !b.Material.Blend || b.Material.Base[3] != .25 || b.Material.Emissive[2] != .5 {
		t.Fatal("MTL")
	}
}

func TestOBJSmoothingAndErrors(t *testing.T) {
	const points = "v 0 0 0\nv 1 0 0\nv 0 1 0\nv 0 0 1\n"
	ctx := context.Background()
	for group, want := range map[string]int{"s off": 6, "s 2": 4} {
		m, err := DecodeOBJ(ctx, []byte(points+group+"\nf 1 2 3\nf 1 4 2"), nil)
		if err != nil {
			t.Fatal(err)
		}
		g := m.children[0].Geometry
		if len(g.vertices) != stride*want || (g.vertices[4] > .7) != (want == 4) {
			t.Fatal("smoothing", group)
		}
	}
	for _, bad := range []string{"", "f 0 2 3", "f 1 2", "f -5 3 2", "f 1/2 2 3", "f 1//1 2 3", "v 1 3 NaN", "v x", "s -2", "f 1 1 1 1"} {
		if _, err := DecodeOBJ(ctx, []byte(points+bad), nil); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestSTLAndMeshExports(t *testing.T) {
	ctx := context.Background()
	ascii := []byte("solid Test shape\nfacet normal 0 0 0\nouter loop\nvertex 0 0 0\nvertex 1 0 0\nvertex 0 1 0\nendloop\nendfacet\nendsolid\n")
	o, err := DecodeSTL(ctx, ascii)
	if err != nil || o.Name != "Test shape" || o.Geometry.vertices[5] != 1 {
		t.Fatal("ASCII STL", err)
	}
	shape := Mesh(Box(1, 2, 3), Paint(0xab8690))
	shape.Position = Vec3{2, 4, 6}
	lo, hi, _ := shape.Bounds()
	var l Loader
	var buf bytes.Buffer
	for _, kind := range []string{"obj", "stl"} {
		buf.Reset()
		if err = l.Export(shape, kind, &buf); err != nil {
			t.Fatal(err)
		}
		data := buf.Bytes()
		if kind == "stl" {
			copy(data, "solid")
		}
		decoder := l.codec(kind, nil).Decode
		clone, err := decoder(ctx, data)
		if err != nil {
			t.Fatal(err)
		}
		if a, b, ok := clone.Bounds(); !ok || a != lo || b != hi {
			t.Fatal(kind, "bounds")
		}
		stop, cancel := context.WithCancel(ctx)
		cancel()
		if _, err = decoder(stop, data); !errors.Is(err, context.Canceled) {
			t.Fatal("cancel", err)
		}
	}
	b := buf.Bytes()
	binary.LittleEndian.PutUint32(b[96:], math.Float32bits(float32(math.NaN())))
	for _, bad := range [][]byte{b, b[:len(b)-1], ascii[:len(ascii)-10], []byte(strings.Replace(string(ascii), "vertex", "x", 1))} {
		if _, err := DecodeSTL(ctx, bad); err == nil {
			t.Fatal("accepted invalid STL")
		}
	}
}
