package studio

import (
	"crypto/sha256"
	"image"
	"image/color"
	"os"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
)

func TestMeshLighting(t *testing.T) {
	const root = "../panels/character/testdata"
	raw, err := os.ReadFile(root + "/mesh.character")
	if err != nil {
		t.Fatal(err)
	}
	preset, err := character.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	asm, err := character.Assemble(os.DirFS(root), preset)
	if err != nil {
		t.Fatal(err)
	}
	r := image.Rect(0, 0, 240, 300)
	p := painter{size: r.Max, out: r.Max, dst: &recorder{}}
	var m characterMesh
	paint := func() [32]byte {
		t.Helper()
		if !m.paint(root, asm, nil, preset.Weights, p, r) {
			t.Fatal("missing preview")
		}
		return sha256.Sum256(m.img.Pix)
	}
	baseline := paint()
	settings := defaultMeshLighting()
	lamp := settings.light()
	if lamp.key != (vec{-.48, -.64, .60}) || lamp.ambient != .45 {
		t.Fatal("changed default light", lamp)
	}
	m.lighting = &settings
	if paint() != baseline || m.version != 1 {
		t.Fatal("explicit default changed preview")
	}
	settings.yaw = 0
	front := paint()
	if front == baseline || m.version != 2 {
		t.Fatal("yaw did not invalidate paused image")
	}
	settings.pitch = 0
	level := paint()
	if level == front || m.version != 3 {
		t.Fatal("pitch did not invalidate paused image")
	}
	settings.ambient = .1
	dim := paint()
	if dim == level || m.version != 4 {
		t.Fatal("ambient did not invalidate paused image")
	}
	same := settings
	m.lighting = &same
	if paint() != dim || m.version != 4 {
		t.Fatal("equivalent lighting missed cache")
	}
	// Undo or a swap supplies another assembly and rebuilds render storage.
	next := *asm
	asm = &next
	if paint() != dim || m.lighting != &same {
		t.Fatal("assembly reset lighting")
	}
	m.lighting = nil
	if paint() != baseline {
		t.Fatal("reset did not restore lighting")
	}
}

func TestMeshLightingMaterials(t *testing.T) {
	unlit := blendQuad(t, gltf.AlphaOpaque, [4]float64{1, 1, 1, 1}, 0, 0, nil)
	mat := &gltf.Material{Extensions: gltf.Extensions{"KHR_materials_unlit": map[string]any{}}, PBRMetallicRoughness: &gltf.PBRMetallicRoughness{BaseColorFactor: &[4]float64{.25, 1, 0, 1}}}
	var b meshBudget
	if err := b.material(gltf.NewDocument(), &gltf.Primitive{}, mat, &unlit); err != nil {
		t.Fatal(err)
	}
	// A translucent red texture should react to the key. Its alpha and
	// the unlit green below it should stay fixed.
	overlay := blendQuad(t, gltf.AlphaBlend, [4]float64{1, 1, 1, .5}, 1, 1, []byte{255, 0, 0, 255, 255, 0, 0, 0})
	m := blendPreview(unlit, overlay)
	settings := meshLighting{yaw: 180}
	m.lighting = &settings
	render := func() color.RGBA {
		t.Helper()
		if !m.pose(nil, nil, true) || !m.draw() {
			t.Fatal("missing preview")
		}
		if c := m.img.RGBAAt(75, 50); c != (color.RGBA{137, 255, 0, 255}) {
			t.Fatal("unlit color changed", c)
		}
		return m.img.RGBAAt(25, 50)
	}
	dark := render()
	settings.yaw = 0
	bright := render()
	if dark.R >= bright.R || dark.G != bright.G || dark.B != bright.B || dark.A != bright.A {
		t.Fatal("unexpected light response", dark, bright)
	}
}

func TestMeshLightingDirection(t *testing.T) {
	positive := meshLighting{yaw: 45, pitch: 45}
	v := positive.light().key
	if v[0] <= 0 || v[1] >= 0 || v[2] <= 0 {
		t.Fatal("expected upper right front", v)
	}
	outside := meshLighting{yaw: 405, pitch: -95, ambient: 2}
	if got := outside.settings(); got != (meshLighting{yaw: 45, pitch: -90, ambient: 1}) {
		t.Fatal(got)
	}
}
