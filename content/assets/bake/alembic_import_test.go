package bake_test

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/alembic/abctest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func importABC(t testing.TB, b []byte, settings string) (*assets.Mesh, []string, error) {
	t.Helper()
	in := bake.NewImportContext("props/flag.abc", assets.GUID{1}, b, []byte(settings), assets.Limits{}, nil)
	if err := (bake.AlembicImporter{}).Import(context.Background(), in); err != nil {
		return nil, nil, err
	}
	out := in.Outputs()
	if len(out) != 1 || out[0].Name != "" || out[0].GUID != in.GUID {
		t.Fatalf("emitted %d assets", len(out))
	}
	_, m, err := assets.DecodeMesh(out[0].Data, assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return m, in.Warnings(), nil
}

func fvr(name string, extent int, vals []byte, indices ...int32) abctest.Prop {
	meta := "geoScope=fvr;isGeomParam=true"
	v := abctest.Prop{Name: name, Metadata: meta, Array: true, Type: abctest.Float32, Extent: extent, Samples: [][]byte{vals}}
	if len(indices) == 0 {
		return v
	}
	v.Name = ".vals"
	return abctest.Prop{Name: name, Metadata: meta, Children: []abctest.Prop{v,
		{Name: ".indices", Array: true, Type: abctest.Uint32, Extent: 1, Samples: [][]byte{abctest.I32(indices...)}}}}
}

// sheetFaces is a square in the XY plane that faces +Z, clockwise as in the file.
var sheetFaces = []int32{0, 3, 2, 1}

func sheetAt(dx, dy float32) []byte {
	return abctest.F32(dx, dy, 0, dx+1, dy, 0, dx+1, dy+1, 0, dx, dy+1, 0)
}

func TestAlembicCache(t *testing.T) {
	uv := fvr("uv", 2, abctest.F32(0, 0, 1, 0, 1, 1, 0, 1), 0, 3, 2, 1)
	turned := func(deg float64) []byte { return abctest.F64(0, 0, 2, deg) }
	b := abctest.Write([]abctest.Times{{Step: .25}, {Step: .5}},
		abctest.Xform("place", 2, []byte{0x10, 0x60}, 4, [][]byte{turned(0), turned(90)},
			abctest.Mesh("sheet", 1, []int32{4}, sheetFaces, []abctest.Prop{uv}, sheetAt(0, 0), sheetAt(1, 0), sheetAt(1, 1))),
		abctest.Object{Name: "cam", Metadata: "schema=AbcGeom_Camera_v1"})
	m, warnings, err := importABC(t, b, `{"scale":2}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "AbcGeom_Camera_v1") {
		t.Errorf("warnings %q", warnings)
	}
	if m.VertexCount != 4 || m.IndexCount() != 6 || len(m.Submeshes) != 1 || m.Baked == nil {
		t.Fatalf("baked %d vertices, %d indices", m.VertexCount, m.IndexCount())
	}
	c := m.Baked.Clips[0]
	if c.Name != "cache" || c.Steps != 3 || c.Rate != 4 || c.Loop {
		t.Errorf("the clip is %+v", c)
	}
	rest, err := m.MeshData()
	if err != nil {
		t.Fatal(err)
	}
	// The middle step is halfway through the turn: 45 degrees.
	s := float32(math.Sqrt(.5))
	for _, w := range []struct {
		step   int
		corner mgl32.Vec2 // of the sheet
		at     mgl32.Vec3
	}{{0, mgl32.Vec2{0, 0}, mgl32.Vec3{0, 0, 4}}, {0, mgl32.Vec2{1, 1}, mgl32.Vec3{2, 2, 4}},
		{1, mgl32.Vec2{1, 0}, mgl32.Vec3{4 * s, 4 * s, 4}}, {2, mgl32.Vec2{0, 1}, mgl32.Vec3{-4, 2, 4}}} {
		found := false
		for v := range int(m.VertexCount) {
			f := rest.Vertices[12*v:]
			// V runs down.
			if f[6] != w.corner[0] || 1-f[7] != w.corner[1] {
				continue
			}
			found = true
			p, n := m.Baked.At(0, w.step, v)
			if p.Sub(w.at).Len() > 1e-3 || n.Sub(mgl32.Vec3{0, 0, 1}).Len() > 1e-3 {
				t.Errorf("step %d: corner %v is at %v with the normal %v, want %v", w.step, w.corner, p, n, w.at)
			}
		}
		if !found {
			t.Errorf("no vertex with the texture coordinates %v", w.corner)
		}
	}
	a, b1, c1 := m.Position(int(m.Index(0))), m.Position(int(m.Index(1))), m.Position(int(m.Index(2)))
	if n := mgl32.Vec3(b1).Sub(a).Cross(mgl32.Vec3(c1).Sub(a)); n[2] <= 0 {
		t.Errorf("the triangles face %v", n)
	}
	checkTangentFrames(t, m)

	// The same bytes again, and a lower rate.
	again, _, _ := importABC(t, b, `{"scale":2}`)
	if !bytes.Equal(assets.EncodeMesh(assets.GUID{}, m), assets.EncodeMesh(assets.GUID{}, again)) {
		t.Error("a second bake differs")
	}
	cut, _, err := importABC(t, b, `{"rate":2,"clips":[{"name":"all","start":0,"end":0.5},{"name":"end","start":0.5,"end":0.5}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if cut.ClipIndex("end") != 1 || cut.Baked.Clips[0].Steps != 2 || cut.Baked.Clips[1].Steps != 1 {
		t.Errorf("the clips are %+v", cut.Baked.Clips)
	}
}

// Corners share a vertex where their normals agree at all times. Normals pick
// the side that faces out, whatever the order of the corners.
func TestAlembicNormals(t *testing.T) {
	up, side := []float32{0, 0, 1}, []float32{0, 1, 0}
	list := func(n ...[]float32) (out []float32) {
		for _, v := range n {
			out = append(out, v...)
		}
		return out
	}
	// Two squares side by side over six points.
	pos := abctest.F32(0, 0, 0, 1, 0, 0, 2, 0, 0, 0, 1, 0, 1, 1, 0, 2, 1, 0)
	faces := []int32{0, 1, 4, 3, 1, 2, 5, 4} // anticlockwise, against the rule
	n := fvr("N", 3, abctest.F32(list(up, up, up, up, up, up, up, up)...))
	n.Sampling = 1
	n.Samples = append(n.Samples, abctest.F32(list(up, up, up, up, side, side, side, side)...))
	mesh := abctest.Mesh("m", 1, []int32{4, 4}, faces, []abctest.Prop{n}, pos)
	m, _, err := importABC(t, abctest.Write([]abctest.Times{{Step: 1. / 24}}, mesh), `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if m.VertexCount != 8 { // the shared edge parts later
		t.Errorf("%d vertices, want 8", m.VertexCount)
	}
	if m.Baked.Clips[0].Rate != 24 {
		t.Errorf("the rate is %v", m.Baked.Clips[0].Rate)
	}
	a, b, c := m.Position(int(m.Index(0))), m.Position(int(m.Index(1))), m.Position(int(m.Index(2)))
	if d := mgl32.Vec3(b).Sub(a).Cross(mgl32.Vec3(c).Sub(a)); d[2] <= 0 {
		t.Errorf("the triangles face away from their normals: %v", d)
	}
	n.Samples = n.Samples[:1]
	m, _, err = importABC(t, abctest.Write([]abctest.Times{{Step: 1}}, abctest.Mesh("m", 1, []int32{4, 4}, faces, []abctest.Prop{n}, pos)), `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if m.VertexCount != 6 || m.Baked != nil {
		t.Errorf("a smooth mesh that stands still has %d vertices and the motion %v", m.VertexCount, m.Baked)
	}
}

func TestAlembicMaterials(t *testing.T) {
	mesh := abctest.Mesh("m", 0, []int32{4, 4}, []int32{0, 3, 4, 1, 1, 4, 5, 2}, nil, abctest.F32(0, 0, 0, 1, 0, 0, 2, 0, 0, 0, 1, 0, 1, 1, 0, 2, 1, 0))
	mesh.Children = []abctest.Object{{Name: "gold", Metadata: "schema=AbcGeom_FaceSet_v1", Props: []abctest.Prop{{Name: ".faceset", Children: []abctest.Prop{
		{Name: ".faces", Array: true, Type: abctest.Int32, Extent: 1, Samples: [][]byte{abctest.I32(1)}}}}}}}
	g := assets.MustParseGUID("0191a5f0-7c00-7000-8000-000000000001")
	m, _, err := importABC(t, abctest.Write(nil, mesh), `{"materials":{"gold":"`+g.String()+`"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Submeshes) != 2 || m.Materials[1] != g || m.Submeshes[1].IndexCount != 6 || m.Submeshes[1].Bounds.Min[0] != 1 {
		t.Errorf("materials %v, parts %+v", m.Materials, m.Submeshes)
	}
}

func TestAlembicRefuses(t *testing.T) {
	changing := abctest.Mesh("m", 1, []int32{4}, sheetFaces, nil, sheetAt(0, 0), sheetAt(0, 1))
	changing.Props[0].Children[1].Samples = [][]byte{abctest.I32(0, 3, 2, 1), abctest.I32(0, 2, 3, 1)}
	for name, c := range map[string]struct {
		b        []byte
		settings string
		want     error
		text     string
	}{
		"changing faces": {abctest.Write([]abctest.Times{{Step: 1}}, changing), `{}`, assets.ErrUnsupported, "faces change"},
		"no mesh":        {abctest.Write(nil, abctest.Object{Name: "a"}), `{}`, assets.ErrUnsupported, "no polygon mesh"},
		"a stray corner": {abctest.Write(nil, abctest.Mesh("m", 0, []int32{4}, []int32{0, 1, 2, 9}, nil, sheetAt(0, 0))), `{}`, assets.ErrCorrupt, "point 9"},
		"a wrong clip":   {abctest.Write([]abctest.Times{{Step: 1}}, abctest.Mesh("m", 1, []int32{4}, sheetFaces, nil, sheetAt(0, 0), sheetAt(0, 1))), `{"clips":[{"name":"x","start":5,"end":6}]}`, assets.ErrUnsupported, `"x"`},
		"a NaN":          {abctest.Write(nil, abctest.Mesh("m", 0, []int32{4}, sheetFaces, nil, abctest.F32(0, 0, 0, 1, 0, 0, 1, float32(math.NaN()), 0, 0, 1, 0))), `{}`, assets.ErrCorrupt, "/m: point 2"},
		"a wrong name":   {nil, `{"rat":1}`, assets.ErrUnsupported, "rat"},
	} {
		_, _, err := importABC(t, c.b, c.settings)
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A file that Blender wrote (testdata/alembic/blender.py): a flag of 96 quads
// that waves, and a box on an arm that turns by half a circle.
func TestAlembicFromBlender(t *testing.T) {
	b, err := os.ReadFile("testdata/alembic/blender.abc")
	if err != nil {
		t.Fatal(err)
	}
	m, warnings, err := importABC(t, b, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings %q", warnings)
	}
	c := m.Baked.Clips[0]
	// The flag shares all its points except along the seam of its picture,
	// of which it has none. The box has three normals at each corner.
	if c.Steps != 25 || c.Rate != 24 || m.VertexCount != 13*9+24 || m.IndexCount() != 3*2*(96+6) {
		t.Fatalf("%+v, %d vertices, %d indices", c, m.VertexCount, m.IndexCount())
	}
	var moved, lifted float32
	for v := range int(m.VertexCount) {
		p, n := m.Baked.At(0, 0, v)
		q, n2 := m.Baked.At(0, 24, v)
		if v < 13*9 { // the wave is where it was after 24 frames
			if p.Sub(q).Len() > 1e-3 {
				t.Fatalf("vertex %d of the flag goes from %v to %v", v, p, q)
			}
			half, _ := m.Baked.At(0, 12, v)
			moved = max(moved, half.Sub(p).Len())
			continue
		}
		// Blender's Z is up, and so Y here. Half a turn about it.
		if q.Sub(mgl32.Vec3{-p[0], p[1], -p[2]}).Len() > 1e-3 || n2.Sub(mgl32.Vec3{-n[0], n[1], -n[2]}).Len() > 1e-3 {
			t.Fatalf("vertex %d of the box goes from %v %v to %v %v", v, p, n, q, n2)
		}
		quarter, _ := m.Baked.At(0, 12, v)
		lifted = max(lifted, mgl32.Abs(quarter[2]))
	}
	if moved < .4 || lifted < 1 {
		t.Errorf("the flag moves by %v and the box reaches %v", moved, lifted)
	}
	checkTangentFrames(t, m)
	d, err := m.MeshData()
	if err != nil || d.Baked.Validate(int(m.VertexCount)) != nil || d.Format != gfx.MeshPosNormalUVTangent {
		t.Errorf("the renderer gets %v, %v", d.Format, err)
	}
}
