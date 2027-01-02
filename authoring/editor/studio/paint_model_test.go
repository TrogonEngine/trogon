package studio

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/sculpt"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestPaintImportedMesh(t *testing.T) {
	e, app := libraryStudio(t, map[string][]byte{"cube.glb": glbtest.Cube()})
	until(t, e, app, "cube in asset panel", func() bool {
		return slices.ContainsFunc(e.buttons, func(b button) bool { return b.field == "model/cube.glb" && b.do != nil })
	})
	for _, b := range e.buttons {
		if b.field == "model/cube.glb" {
			e.hit(center(b.bounds), testSize, false)
			break
		}
	}
	at := -1
	until(t, e, app, "mesh in the scene", func() bool {
		at = slices.IndexFunc(e.nodes, func(n node) bool { return n.name == "Cube" })
		return at >= 0 && e.view.meshes.get(e.nodes[at].mesh.Mesh).ok
	})
	e.selected = at
	name := "paint-" + e.current().mesh.Mesh.String()
	e.paintModel()
	e.paint(testSize)
	s := e.sheet
	if s == nil || s.canvas.Empty() {
		t.Fatal("no paint area", e.status)
	}
	mid := center(s.canvas)
	s.stroke(mid.Sub(image.Pt(44, 25)), true)
	s.stroke(mid.Add(image.Pt(36, -10)), false)
	s.stroke(mid.Add(image.Pt(4, -39)), false)
	s.stroke(mid.Add(image.Pt(48, -2)), false)
	e.sheetKey(platform.KeyZ, true)
	e.sheetKey(platform.KeyY, true)
	e.paint(testSize)
	saveLayer(t, e, "studio-mask.png")
	e.sheetKey(platform.KeyS, true)
	if e.sheet != nil {
		t.Fatalf("failed to save: %s", s.problem)
	}
	until(t, e, app, "both material textures", func() bool {
		e.pollAssetPanel()
		for _, suffix := range []string{"-mask.png", "-ramp.png"} {
			if _, err := os.Stat(filepath.Join(e.root, "assets", name+suffix)); err != nil {
				return false
			}
		}
		return true
	})
	var doc sculpt.Paint
	if err := readArt(filepath.Join(e.root, ".author"), name+".json", &doc); err != nil || len(doc.Edits) != 1 || len(doc.Edits[0].Dabs) < 10 {
		t.Fatalf("stroke grouping: %d edits, %v", len(doc.Edits), err)
	}
	check := func(suffix string, width, height int) {
		t.Helper()
		f, err := os.Open(filepath.Join(e.root, "assets", name+suffix))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		im, err := png.Decode(f)
		if err != nil {
			t.Fatal(err)
		}
		if im.Bounds() != image.Rect(0, 0, width, height) {
			t.Fatal(im.Bounds())
		}
		var black, white bool
		for y := range height {
			for x := range width {
				c, _, _, _ := im.At(x, y).RGBA()
				black = black || c == 0
				white = white || c == 65535
			}
		}
		if !black || !white {
			t.Fatal("missing painted or unpainted pixels", suffix)
		}
	}
	check("-mask.png", 512, 512)
	check("-ramp.png", 256, 1)
}
