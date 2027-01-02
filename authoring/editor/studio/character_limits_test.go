package studio

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
)

func checkMeshBoundary(t *testing.T, what string, limit int, check func(int) error) {
	t.Helper()
	t.Run(what, func(t *testing.T) {
		for _, count := range []int{limit - 1, limit, limit + 1} {
			err := check(count)
			if count <= limit && err != nil {
				t.Fatalf("rejected %d: %s", count, err)
			}
			if count > limit && !strings.Contains(fmt.Sprint(err), fmt.Sprintf("%s %d / %d", what, count, limit)) {
				t.Fatalf("count %d, wrong reason: %v", count, err)
			}
		}
	})
}

func TestMeshGeometryLimits(t *testing.T) {
	d := gltf.NewDocument()
	pos := modeler.WritePosition(d, [][3]float32{{0, 0, 0}, {1, 0, 0}, {1, 1, 0}})
	prim := gltf.Primitive{Attributes: gltf.PrimitiveAttributes{gltf.POSITION: pos}, Targets: []gltf.PrimitiveAttributes{{gltf.POSITION: pos}}}
	// Exercise the final primitive at each boundary with counts carried from other parts.
	decode := func(b meshBudget) error { return b.primitive(d, &prim, []string{"blink"}, new(meshPart)) }
	checkMeshBoundary(t, "vertices", 500000, func(n int) error { return decode(meshBudget{vertices: n - 3}) })
	checkMeshBoundary(t, "position deltas", 4000000, func(n int) error { return decode(meshBudget{deltas: n - 3}) })
	for _, indexed := range []bool{false, true} {
		if indexed {
			prim.Indices = gltf.Index(modeler.WriteIndices(d, []uint16{0, 1, 2}))
		}
		checkMeshBoundary(t, "triangles", 500000, func(n int) error { return decode(meshBudget{triangles: n - 1}) })
	}
	checkMeshBoundary(t, "nodes", 16384, func(n int) error {
		b := meshBudget{nodes: n - 1}
		_, err := b.source(&gltf.Document{Nodes: []*gltf.Node{{}}}, "x", nil, &character.Skeleton{Nodes: make([]character.RigNode, 1)})
		if fmt.Sprint(err) == "no preview triangles" {
			return nil
		}
		return err
	})
	checkMeshBoundary(t, "skin joints", 4096, func(n int) error {
		var b meshBudget
		doc := &gltf.Document{Nodes: []*gltf.Node{{Name: "Body", Mesh: gltf.Index(0), Skin: gltf.Index(0)}}, Meshes: []*gltf.Mesh{{}}, Skins: []*gltf.Skin{{Joints: make([]int, n)}}}
		_, err := b.source(doc, "a.gltf", []characters.Part{{ID: "a.gltf#Body", Source: "a.gltf"}}, &character.Skeleton{Nodes: make([]character.RigNode, 1)})
		if fmt.Sprint(err) == "no preview triangles" {
			return nil
		}
		return err
	})
}

func TestMeshImageLimits(t *testing.T) {
	d := gltf.NewDocument()
	data := meshTestImage(t, image.NewGray(image.Rect(0, 0, 1, 1)))
	load := func(b meshBudget, data []byte) error {
		_, err := b.textureImage(d, &gltf.Image{URI: "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)})
		return err
	}
	checkMeshBoundary(t, "image bytes", 16<<20, func(n int) error {
		doc := gltf.NewDocument()
		buf := make([]byte, n)
		copy(buf, data)
		if _, err := modeler.WriteImage(doc, "test", "image/png", bytes.NewReader(buf)); err != nil {
			t.Fatal(err)
		}
		var b meshBudget
		_, err := b.textureImage(doc, doc.Images[0])
		return err
	})
	checkMeshBoundary(t, "images", 128, func(n int) error {
		b := meshBudget{images: make(map[*gltf.Image]*image.NRGBA)}
		for range n - 1 {
			b.images[new(gltf.Image)] = new(image.NRGBA)
		}
		return load(b, data)
	})
	checkMeshBoundary(t, "image side", 4096, func(n int) error {
		return load(meshBudget{}, meshTestImage(t, image.NewGray(image.Rect(0, 0, 1, n))))
	})
	checkMeshBoundary(t, "texture pixels", 16777216, func(n int) error { return load(meshBudget{pixels: n - 1}, data) })
	checkMeshBoundary(t, "total image bytes", 32<<20, func(n int) error { return load(meshBudget{compressed: n - len(data)}, data) })
}

func TestMeshFrameLimits(t *testing.T) {
	// 11,999,999 has no factorization with both dimensions <= 8192.
	// Use the nearest representable rectangle below twelve megapixels.
	for _, size := range []image.Point{{2026, 5923}, {3000, 4000}, {2557, 4693}} {
		err := panelIssue(size)
		if size.X*size.Y <= 12000000 && err != nil || size.X*size.Y > 12000000 && fmt.Sprint(err) != "Panel pixels 12000001 / 12000000" {
			t.Fatal(size, err)
		}
	}
	checkMeshBoundary(t, "Panel side", 8192, func(n int) error { return panelIssue(image.Pt(n, 1)) })
	checkMeshBoundary(t, "layers per pixel", 32, func(n int) error {
		part := blendQuad(t, gltf.AlphaBlend, [4]float64{1, 1, 1, .25}, 0, 0, nil)
		part.indices = slices.Repeat(part.indices, n)
		part.source = "glass.gltf#Rim"
		m := blendPreview(part)
		if !m.pose(nil, nil, true) {
			t.Fatal("invalid fixture")
		}
		if !m.draw() && !strings.Contains(fmt.Sprint(m.issue), part.source) {
			t.Fatal("no offending part", m.issue)
		}
		return m.issue
	})
	var b meshBlend
	b.reset(1)
	b.fragments = make([]meshFragment, maxBlendFragments)
	checkMeshBoundary(t, "visible fragments", 2097152, func(n int) error {
		b.fragments = b.fragments[:n-1]
		return b.add(0, 0, color.NRGBA{}, 1)
	})
	checkMeshBoundary(t, "raster samples", 100, func(n int) error {
		// A one-pixel triangle bounding box charged to a partially spent frame.
		m := characterMesh{img: image.NewRGBA(image.Rect(0, 0, 1, 1)), depth: []float32{-1}}
		part := meshPart{source: "a#b", posed: []vec{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}}, indices: []uint32{0, 1, 2}}
		remaining := 100 - (n - 1)
		m.drawPart(&part, meshLight{}, &remaining, 100)
		return m.issue
	})
}
