package bake_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// glb collects accessors for a test file.
type glb struct {
	bin              bytes.Buffer
	views, accessors []any
}

func (g *glb) view(v any) int {
	for g.bin.Len()%4 != 0 {
		g.bin.WriteByte(0)
	}
	at := g.bin.Len()
	_ = binary.Write(&g.bin, binary.LittleEndian, v)
	g.views = append(g.views, map[string]any{"buffer": 0, "byteOffset": at, "byteLength": g.bin.Len() - at})
	return len(g.views) - 1
}

func (g *glb) add(a map[string]any) int {
	g.accessors = append(g.accessors, a)
	return len(g.accessors) - 1
}

func (g *glb) floats(typ string, per int, v ...float32) int {
	return g.add(map[string]any{"bufferView": g.view(v), "componentType": 5126, "count": len(v) / per, "type": typ})
}
func (g *glb) vec3(v ...float32) int   { return g.floats("VEC3", 3, v...) }
func (g *glb) scalar(v ...float32) int { return g.floats("SCALAR", 1, v...) }

// sparse is count zero vectors but for those at the indices.
func (g *glb) sparse(count int, at []uint16, v ...float32) int {
	return g.add(map[string]any{"componentType": 5126, "count": count, "type": "VEC3", "sparse": map[string]any{
		"count":   len(at),
		"indices": map[string]any{"bufferView": g.view(at), "componentType": 5123},
		"values":  map[string]any{"bufferView": g.view(v)},
	}})
}

func (g *glb) file(t testing.TB, doc map[string]any) []byte {
	doc["asset"] = map[string]any{"version": "2.0"}
	doc["accessors"], doc["bufferViews"] = g.accessors, g.views
	doc["buffers"] = []any{map[string]any{"byteLength": g.bin.Len()}}
	return glbtest.GLB(mustJSON(t, doc), g.bin.Bytes())
}

// face is a file with a mesh of two triangles in two primitives: one with
// normals and tangents, and a flat shaded one that shares a vertex between
// nothing. Its targets are "lift", which raises the first vertex of each, and
// "lean", which only turns the first primitive's normals and tangents.
func face(t testing.TB, edit func(g *glb, doc map[string]any)) []byte {
	g := &glb{}
	tri := []float32{0, 0, 0, 1, 0, 0, 0, 1, 0}
	smooth := map[string]any{
		"attributes": map[string]any{"POSITION": g.vec3(tri...), "NORMAL": g.vec3(0, 0, 1, 0, 0, 1, 0, 0, 1),
			"TANGENT": g.floats("VEC4", 4, 1, 0, 0, 1, 1, 0, 0, 1, 1, 0, 0, 1)},
		"targets": []any{
			map[string]any{"POSITION": g.sparse(3, []uint16{0}, 0, 0, 0.5)},
			map[string]any{"NORMAL": g.vec3(0, 0.5, 0, 0, 0, 0, 0, 0, 0), "TANGENT": g.vec3(0, 0, 0, 0, 0, 0.25, 0, 0, 0)},
		},
	}
	flat := map[string]any{
		"attributes": map[string]any{"POSITION": g.vec3(tri...)},
		"indices":    g.add(map[string]any{"bufferView": g.view([]uint16{1, 2, 0}), "componentType": 5123, "count": 3, "type": "SCALAR"}),
		"targets": []any{
			map[string]any{"POSITION": g.vec3(0, 0, 1, 0, 0, 0, 0, 0, 0), "NORMAL": g.vec3(9, 9, 9, 9, 9, 9, 9, 9, 9)},
			map[string]any{},
		},
	}
	doc := map[string]any{
		"nodes": []any{
			map[string]any{"mesh": 0},
			map[string]any{"mesh": 0, "weights": []float64{0, -0.5}},
		},
		"meshes": []any{map[string]any{"name": "Face", "primitives": []any{smooth, flat},
			"weights": []float64{0.25, 1}, "extras": map[string]any{"targetNames": []string{"lift", "lean"}}}},
	}
	if edit != nil {
		edit(g, doc)
	}
	return g.file(t, doc)
}

func dense(m *assets.Mesh, k int, d assets.MorphDeltas) [][3]float32 {
	out := make([][3]float32, m.VertexCount)
	if len(d.Q) > 0 {
		for i, v := range m.Morphs[k].Vertices {
			out[v] = d.At(i)
		}
	}
	return out
}

func near(a, b [3]float32, tol float64) bool {
	for i := range a {
		if math.Abs(float64(a[i])-float64(b[i])) > tol {
			return false
		}
	}
	return true
}

func TestImportMorphTargets(t *testing.T) {
	src := face(t, nil)
	in := bake.NewImportContext("face.glb", testGUID, src, []byte(`{"scale":2}`), assets.Limits{}, nil)
	if err := (bake.GLTFImporter{}).Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	bake.CheckListing(t, bake.GLTFImporter{}, in)
	if w := in.Warnings(); len(w) != 0 {
		t.Errorf("warnings %q", w)
	}
	got := decoded(t, in)
	m := got["mesh/0"].(*assets.Mesh)
	if len(m.Morphs) != 2 || m.Morphs[0].Name != "lift" || m.Morphs[1].Name != "lean" || m.Morphs[0].Weight != 0.25 || m.Morphs[1].Weight != 1 {
		t.Fatalf("targets %+v", m.Morphs)
	}
	if b := m.Bounds; b.Max != [3]float32{2, 2, 0} {
		t.Errorf("the bounds %v are not the base shape's", b)
	}
	// Vertices 0-2 are the first primitive's. The second is split at its
	// indices 1, 2, 0, so the vertex that rises is the last one.
	lift := dense(m, 0, m.Morphs[0].Position)
	for v, want := range [][3]float32{{0, 0, 1}, {}, {}, {}, {}, {0, 0, 2}} {
		if !near(lift[v], want, 2.0/65534+1e-6) {
			t.Errorf("lift moves vertex %d by %v, want %v", v, lift[v], want)
		}
	}
	// The raised corner at 2 turns the flat triangle's normal from +Z to
	// that of (2,0,0), (0,2,0), (0,0,2).
	s := float32(1 / math.Sqrt(3))
	turned := dense(m, 0, m.Morphs[0].Normal)
	for v := range 6 {
		want := [3]float32{}
		if v >= 3 {
			want = [3]float32{s, s, s - 1}
		}
		if !near(turned[v], want, 1e-4) {
			t.Errorf("lift turns normal %d by %v, want %v", v, turned[v], want)
		}
	}
	if len(m.Morphs[1].Position.Q) != 0 || !slices.Equal(m.Morphs[1].Vertices, []uint32{0, 1}) {
		t.Errorf("lean moves vertices %v", m.Morphs[1].Vertices)
	}
	if n, g := dense(m, 1, m.Morphs[1].Normal), dense(m, 1, m.Morphs[1].Tangent); !near(n[0], [3]float32{0, 0.5, 0}, 1e-6) || !near(g[1], [3]float32{0, 0, 0.25}, 1e-6) {
		t.Errorf("lean turns normal 0 by %v and tangent 1 by %v", n[0], g[1])
	}

	model := got[""].(*assets.Model)
	want := [][]assets.NodeMorph{{{Name: "lift", Weight: 0.25}, {Name: "lean", Weight: 1}}, {{Name: "lift"}, {Name: "lean", Weight: -0.5}}}
	for i, n := range model.Nodes {
		if !slices.Equal(n.Morphs, want[i]) {
			t.Errorf("node %d has %v, want %v", i, n.Morphs, want[i])
		}
	}
}

func TestMorphTargetNames(t *testing.T) {
	long := strings.Repeat("x", 257)
	for _, c := range []struct {
		extras any
		want   []string
		warns  int
	}{
		{map[string]any{"targetNames": []any{"a", "b"}}, []string{"a", "b"}, 0},
		{nil, []string{"target/0", "target/1"}, 1},
		{"text", []string{"target/0", "target/1"}, 1},
		{map[string]any{"targetNames": "a"}, []string{"target/0", "target/1"}, 1},
		{map[string]any{"targetNames": []any{"a"}}, []string{"a", "target/1"}, 1},
		{map[string]any{"targetNames": []any{"a", "b", "c"}}, []string{"a", "b"}, 1},
		{map[string]any{"targetNames": []any{"a", "a"}}, []string{"a", "target/1"}, 1},
		{map[string]any{"targetNames": []any{3, "target/0"}}, []string{"target/0'", "target/0"}, 1},
		{map[string]any{"targetNames": []any{"", long}}, []string{"target/0", "target/1"}, 2},
	} {
		in, err := importBytes(t, "face.glb", face(t, func(_ *glb, d map[string]any) { at(d, "meshes", 0)["extras"] = c.extras }), nil)
		if err != nil {
			t.Fatalf("%v: %v", c.extras, err)
		}
		var names []string
		for _, m := range decoded(t, in)["mesh/0"].(*assets.Mesh).Morphs {
			names = append(names, m.Name)
		}
		if !slices.Equal(names, c.want) || len(in.Warnings()) != c.warns {
			t.Errorf("%v: names %q with warnings %q, want %q with %d", c.extras, names, in.Warnings(), c.want, c.warns)
		}
	}
}

// A mesh with LODs and meshlets keeps its targets: every level's triangles
// use the vertices that the targets move.
func TestMorphsSurviveLODs(t *testing.T) {
	const n = 48
	doc, bin := splitGLB(t, gridGLB(n))
	at := len(bin)
	verts := (n + 1) * (n + 1)
	lift := func(v int) float32 { return float32(v%7) * 0.01 }
	for v := range verts {
		for _, f := range []float32{0, lift(v), 0} {
			bin = binary.LittleEndian.AppendUint32(bin, math.Float32bits(f))
		}
	}
	doc["bufferViews"] = append(doc["bufferViews"].([]any), map[string]any{"buffer": 0, "byteOffset": at, "byteLength": len(bin) - at})
	doc["accessors"] = append(doc["accessors"].([]any), map[string]any{"bufferView": 3, "componentType": 5126, "count": verts, "type": "VEC3"})
	doc["buffers"] = []any{map[string]any{"byteLength": len(bin)}}
	mesh := doc["meshes"].([]any)[0].(map[string]any)
	mesh["primitives"].([]any)[0].(map[string]any)["targets"] = []any{map[string]any{"POSITION": 3}}
	mesh["extras"] = map[string]any{"targetNames": []string{"ripple"}}
	src := glbtest.GLB(mustJSON(t, doc), bin)

	in, err := importBytes(t, "grid.glb", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := decoded(t, in)["mesh/0"].(*assets.Mesh)
	if len(m.LODs) == 0 || len(m.Meshlets) == 0 || len(m.Morphs) != 1 {
		t.Fatalf("%d LODs, %d meshlets, %d targets", len(m.LODs), len(m.Meshlets), len(m.Morphs))
	}
	if moving := len(m.Morphs[0].Vertices); moving != verts-(verts+6)/7 {
		t.Errorf("%d of %d vertices move", moving, verts)
	}
	for v, d := range dense(m, 0, m.Morphs[0].Position) {
		if !near(d, [3]float32{0, lift(v), 0}, 0.06/65534+1e-9) {
			t.Fatalf("vertex %d moves by %v, want %v", v, d, lift(v))
		}
	}
	again, err := importBytes(t, "grid.glb", src, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, o := range in.Outputs() {
		if !bytes.Equal(o.Data, again.Outputs()[i].Data) {
			t.Errorf("%s differs on a second import", o.Name)
		}
	}
}

// animate adds a weights channel of node 1 to face.
func animate(mode string, times func(*glb) int, values func(*glb) int) func(*glb, map[string]any) {
	return func(g *glb, d map[string]any) {
		d["animations"] = []any{map[string]any{"name": "talk",
			"channels": []any{map[string]any{"sampler": 0, "target": map[string]any{"node": 1, "path": "weights"}}},
			"samplers": []any{map[string]any{"input": times(g), "output": values(g), "interpolation": mode}}}}
	}
}

func scalars(v ...float32) func(*glb) int { return func(g *glb) int { return g.scalar(v...) } }

func normalised(component int, v any, n int) func(*glb) int {
	return func(g *glb) int {
		return g.add(map[string]any{"bufferView": g.view(v), "componentType": component, "normalized": true, "count": n, "type": "SCALAR"})
	}
}

func TestImportMorphTracks(t *testing.T) {
	key := func(tick, w float32) assets.MorphKey { return assets.MorphKey{Tick: tick, Weight: w} }
	for _, c := range []struct {
		name       string
		edit       func(*glb, map[string]any)
		step       bool
		lift, lean []assets.MorphKey
		duration   uint16
	}{
		// Values alternate between the two targets.
		{"linear", animate("LINEAR", scalars(0, 0.5, 1), scalars(0, 7, 1, 7, 0, 7)), false,
			[]assets.MorphKey{key(0, 0), key(30, 1), key(60, 0)}, []assets.MorphKey{key(0, 7)}, 60},
		{"keys between equal ones go", animate("LINEAR", scalars(0, 1, 2, 3, 4), scalars(1, 0, 1, 0, 1, 1, 1, 1, 0, 1)), false,
			[]assets.MorphKey{key(0, 1), key(180, 1), key(240, 0)}, []assets.MorphKey{key(0, 0), key(60, 0), key(120, 1), key(240, 1)}, 240},
		{"step", animate("STEP", scalars(0, 0.25), scalars(0, 1, 1, 0)), true,
			[]assets.MorphKey{key(0, 0), key(15, 1)}, []assets.MorphKey{key(0, 1), key(15, 0)}, 15},
		{"bytes", animate("LINEAR", scalars(0, 1), normalised(5121, []uint8{0, 255, 255, 51}, 4)), false,
			[]assets.MorphKey{key(0, 0), key(60, 1)}, []assets.MorphKey{key(0, 1), key(60, 0.2)}, 60},
		{"signed bytes", animate("LINEAR", scalars(0, 1), normalised(5120, []int8{0, 127, -127, -128}, 4)), false,
			[]assets.MorphKey{key(0, 0), key(60, -1)}, []assets.MorphKey{key(0, 1), key(60, -1)}, 60},
		{"shorts", animate("LINEAR", scalars(0, 1), normalised(5123, []uint16{0, 65535, 65535, 13107}, 4)), false,
			[]assets.MorphKey{key(0, 0), key(60, 1)}, []assets.MorphKey{key(0, 1), key(60, 0.2)}, 60},
		{"signed shorts", animate("LINEAR", scalars(0, 1), normalised(5122, []int16{0, 32767, -32767, -32768}, 4)), false,
			[]assets.MorphKey{key(0, 0), key(60, -1)}, []assets.MorphKey{key(0, 1), key(60, -1)}, 60},
	} {
		t.Run(c.name, func(t *testing.T) {
			in, err := importBytes(t, "face.glb", face(t, c.edit), nil)
			if err != nil || len(in.Warnings()) != 0 {
				t.Fatalf("%v, warnings %q", err, in.Warnings())
			}
			model := decoded(t, in)[""].(*assets.Model)
			if len(model.Animations) != 1 {
				t.Fatalf("%d clips", len(model.Animations))
			}
			clip := model.Animations[0]
			if clip.Name != "talk" || clip.Duration != c.duration || len(clip.Channels) != 0 || len(clip.Morphs) != 2 {
				t.Fatalf("clip %+v", clip)
			}
			for i, want := range [][]assets.MorphKey{c.lift, c.lean} {
				tr := clip.Morphs[i]
				if tr.Node != 1 || tr.Target != uint32(i) || tr.Step != c.step || !slices.Equal(tr.Keys, want) {
					t.Errorf("track %d is %+v, want keys %v", i, tr, want)
				}
			}
		})
	}
}

// A spline becomes lines that stay within 2e-5 of it.
func TestImportMorphSpline(t *testing.T) {
	// Per key: both targets' incoming tangents, values, outgoing tangents.
	values := scalars(0, 0, 0, 1, 4, 0, -2, 0, 1, 1, 0, 0)
	in, err := importBytes(t, "face.glb", face(t, animate("CUBICSPLINE", scalars(0, 2), values)), nil)
	if err != nil {
		t.Fatal(err)
	}
	clip := decoded(t, in)[""].(*assets.Model).Animations[0]
	if n := len(clip.Morphs[1].Keys); n != 1 {
		t.Errorf("a flat spline has %d keys", n)
	}
	keys := clip.Morphs[0].Keys
	for i := range 481 {
		tick := float64(i) / 4
		s := tick / 120
		want := (s*s*s-2*s*s+s)*2*4 + (3*s*s - 2*s*s*s) + (s*s*s-s*s)*2*-2
		k := slices.IndexFunc(keys, func(k assets.MorphKey) bool { return float64(k.Tick) >= tick })
		got := float64(keys[k].Weight)
		if k > 0 {
			a, b := keys[k-1], keys[k]
			got = float64(a.Weight) + (tick-float64(a.Tick))/float64(b.Tick-a.Tick)*float64(b.Weight-a.Weight)
		}
		if math.Abs(got-want) > 5e-5 {
			t.Fatalf("at tick %v the weight is %v, want %v", tick, got, want)
		}
	}
}

// A clip's bounds hold the mesh at every weight it plays.
func TestClipBoundsHoldMorphs(t *testing.T) {
	in, err := importBytes(t, "face.glb", face(t, animate("LINEAR", scalars(0, 1), scalars(0, 0, 40, 0))), nil)
	if err != nil {
		t.Fatal(err)
	}
	b := decoded(t, in)[""].(*assets.Model).Animations[0].Bounds
	if b.Max[2] < 40 || b.Max[2] > 50 { // "lift" raises a vertex at the origin by 1
		t.Errorf("bounds %v for a vertex that rises to 40", b)
	}
}

func TestImportRejectsMorphs(t *testing.T) {
	nan := float32(math.NaN())
	target := func(prim, k int, name string, a func(*glb) int) func(*glb, map[string]any) {
		return func(g *glb, d map[string]any) {
			p := at(d, "meshes", 0)["primitives"].([]any)[prim].(map[string]any)
			p["targets"].([]any)[k].(map[string]any)[name] = a(g)
		}
	}
	vec3 := func(v ...float32) func(*glb) int { return func(g *glb) int { return g.vec3(v...) } }
	for _, c := range []struct {
		want string
		is   error
		edit func(*glb, map[string]any)
	}{
		{"primitive 0 has 2 morph targets, primitive 1 has 1", assets.ErrCorrupt, func(_ *glb, d map[string]any) {
			p := at(d, "meshes", 0)["primitives"].([]any)[1].(map[string]any)
			p["targets"] = p["targets"].([]any)[:1]
		}},
		{`primitive 0 morph target 0 "lift": assets: corrupt baked data: POSITION: want 3 VEC3 deltas`, assets.ErrCorrupt, target(0, 0, "POSITION", vec3(1, 2, 3))},
		{`"lean": assets: corrupt baked data: NORMAL: want 3`, assets.ErrCorrupt, target(0, 1, "NORMAL", scalars(1, 2, 3))},
		{`TANGENT of vertex 2 is [NaN 0 0]`, assets.ErrCorrupt, target(0, 1, "TANGENT", vec3(0, 0, 0, 0, 0, 0, nan, 0, 0))},
		{`POSITION of vertex 1 is [0 NaN 0]`, assets.ErrCorrupt, target(1, 0, "POSITION", vec3(0, 0, 0, 0, nan, 0, 0, 0, 0))},
		{"accessor 99", assets.ErrCorrupt, target(0, 0, "POSITION", func(*glb) int { return 99 })},
		{"POSITION:", assets.ErrCorrupt, target(0, 0, "POSITION", func(g *glb) int { return g.sparse(3, []uint16{3}, 1, 1, 1) })},
		{"POSITION:", assets.ErrLimit, target(0, 0, "POSITION", func(g *glb) int { return g.sparse(1<<24, []uint16{0}, 1, 1, 1) })},
		{"3 weights for 2 morph targets", assets.ErrCorrupt, func(_ *glb, d map[string]any) { at(d, "meshes", 0)["weights"] = []float64{1, 2, 3} }},
		{"node 1: assets: corrupt baked data: 1 weights", assets.ErrCorrupt, func(_ *glb, d map[string]any) { at(d, "nodes", 1)["weights"] = []float64{1} }},
		{`target 0 "lift" has weight 1e+300`, assets.ErrCorrupt, func(_ *glb, d map[string]any) { at(d, "nodes", 1)["weights"] = []float64{1e300, 0} }},
		{"morph weights: ", assets.ErrCorrupt, animate("LINEAR", scalars(0, 1), scalars(0, 0, 0))},
		{"morph weights: ", assets.ErrCorrupt, animate("LINEAR", scalars(0, 1), vec3(0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0))},
		{"number 2 is not finite", assets.ErrCorrupt, animate("LINEAR", scalars(0, 1), scalars(0, 0, nan, 0))},
		{"cannot hold", assets.ErrCorrupt, animate("LINEAR", scalars(0, 1), normalised(5125, []uint32{0, 0, 0, 0}, 4))},
		{"unordered key time", assets.ErrCorrupt, animate("LINEAR", scalars(1, 0), scalars(0, 0, 0, 0))},
		{"there twice", assets.ErrCorrupt, func(g *glb, d map[string]any) {
			animate("LINEAR", scalars(0, 1), scalars(0, 0, 0, 0))(g, d)
			a := at(d, "animations", 0)
			a["channels"] = append(a["channels"].([]any), a["channels"].([]any)[0])
		}},
	} {
		_, err := importBytes(t, "face.glb", face(t, c.edit), nil)
		if err == nil || !strings.Contains(err.Error(), c.want) || !errors.Is(err, c.is) {
			t.Errorf("want %q: %v", c.want, err)
		}
	}

	for name, limit := range map[string]func(*assets.Limits){
		"morph targets (limit": func(l *assets.Limits) { l.MaxMorphTargets = 1 },
		"move over 5 vertices": func(l *assets.Limits) { l.MaxMorphDeltas = 5 },
		"animation keys":       func(l *assets.Limits) { l.MaxVertices = 6 },
	} {
		lim := assets.DefaultLimits()
		limit(&lim)
		in := bake.NewImportContext("face.glb", testGUID, face(t, animate("LINEAR", scalars(0, 1, 2, 3), scalars(0, 0, 0, 0, 0, 0, 0, 0))), nil, lim, nil)
		if err := (bake.GLTFImporter{}).Import(context.Background(), in); !errors.Is(err, assets.ErrLimit) || !strings.Contains(err.Error(), name) {
			t.Errorf("want %q: %v", name, err)
		}
	}
}

func TestMorphWarnings(t *testing.T) {
	for want, edit := range map[string]func(*glb, map[string]any){
		"morph weights but no morph targets": func(_ *glb, d map[string]any) {
			for _, p := range at(d, "meshes", 0)["primitives"].([]any) {
				delete(p.(map[string]any), "targets")
			}
		},
		`animation "talk": node 1 has no morph targets`: func(g *glb, d map[string]any) {
			animate("LINEAR", scalars(0, 1), scalars(0, 0, 0, 0))(g, d)
			d["nodes"].([]any)[1] = map[string]any{}
		},
	} {
		in, err := importBytes(t, "face.glb", face(t, edit), nil)
		if err != nil || !strings.Contains(fmt.Sprint(in.Warnings()), want) {
			t.Errorf("want %q: %v, %q", want, err, in.Warnings())
		}
	}
}
