package browser

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
)

// twoPlates is a model with a red plate at the left and a green one at the
// right, each a mesh of its own under a node of its own.
func twoPlates(t *testing.T) []byte {
	t.Helper()
	var bin bytes.Buffer
	for _, p := range [][3]float32{{-.5, -.5, 0}, {.5, -.5, 0}, {.5, .5, 0}, {-.5, .5, 0}} {
		if err := binary.Write(&bin, binary.LittleEndian, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := binary.Write(&bin, binary.LittleEndian, []uint16{0, 1, 2, 0, 2, 3}); err != nil {
		t.Fatal(err)
	}
	type m = map[string]any
	mesh := func(material int) m {
		return m{"primitives": []any{m{"attributes": m{"POSITION": 0}, "indices": 1, "material": material}}}
	}
	paint := func(r, g, b float32) m {
		return m{"pbrMetallicRoughness": m{"baseColorFactor": []float32{r, g, b, 1}}}
	}
	js, err := json.Marshal(m{
		"asset": m{"version": "2.0"}, "scene": 0, "scenes": []any{m{"nodes": []int{0, 1}}},
		"nodes":     []any{m{"name": "Left", "mesh": 0, "translation": []float32{-2, 0, 0}}, m{"name": "Right", "mesh": 1, "translation": []float32{2, 0, 0}}},
		"meshes":    []any{mesh(0), mesh(1)},
		"materials": []any{paint(1, 0, 0), paint(0, 1, 0)},
		"accessors": []any{m{"bufferView": 0, "componentType": 5126, "count": 4, "type": "VEC3", "min": []float32{-.5, -.5, 0}, "max": []float32{.5, .5, 0}},
			m{"bufferView": 1, "componentType": 5123, "count": 6, "type": "SCALAR"}},
		"bufferViews": []any{m{"buffer": 0, "byteLength": 48}, m{"buffer": 0, "byteOffset": 48, "byteLength": 12}},
		"buffers":     []any{m{"byteLength": bin.Len()}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return glbtest.GLB(js, bin.Bytes())
}

// TestModelPicture: the picture of a model holds every mesh where the model
// puts it, in the colour of its material.
func TestModelPicture(t *testing.T) {
	root, _ := setup(t)
	item, err := Import(t.Context(), root, "plates.glb", twoPlates(t))
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := Preview(t.Context(), root, item, nil)
	if err != nil {
		t.Fatal(err)
	}
	var red, green, left, right int
	for y := range Size {
		for x := range Size {
			switch c := img.RGBAAt(x, y); {
			case c.A == 0:
			case c.R > 2*c.G:
				red++
				left += x
			case c.G > 2*c.R:
				green++
				right += x
			default:
				t.Fatal("a colour of neither plate", c)
			}
		}
	}
	if red < 50 || green < 50 || left/red >= Size/2 || right/green <= Size/2 {
		t.Fatal("plates", red, green)
	}
}
