package studio

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// TestCaptureViews writes every Studio view as a PNG for visual review. The
// 3D viewport is transparent, so the captures show its clear colour instead.
func TestCaptureViews(t *testing.T) {
	dir := os.Getenv("STUDIO_CAPTURE_DIR")
	if dir == "" {
		t.Skip("set STUDIO_CAPTURE_DIR to write the captures")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	must(os.CopyFS(root, os.DirFS("../examples/minimal")))
	must(os.CopyFS(root, os.DirFS("../panels/character/testdata")))
	must(os.WriteFile(filepath.Join(root, "empty.scene"), []byte(`{"schema_version": 1, "entities": []}`+"\n"), 0600))
	must(os.WriteFile(filepath.Join(root, "empty.scene.meta"), []byte(`{"schema_version": 1, "guid": "5d6e2f40-6a0b-4c1e-9f3a-2b7c8d9e0f13", "importer": "world.scene"}`+"\n"), 0600))
	type press struct {
		key  platform.Key
		ctrl bool
	}
	for _, v := range []struct {
		name, scene string
		keys        []press
	}{
		{"error", "scenes/marker.scene", []press{{keyPlay, false}, {platform.KeyN, true}}},
		{"screenplay", "scenes/marker.scene", []press{{keyCanvas, false}, {keyPlay, false}}},
		{"glasses", "scenes/marker.scene", []press{{keyCharacter, false}, {platform.KeyUp, false}, {platform.KeyRightBracket, false}, {platform.KeyRightBracket, false}}},
		{"scene", "scenes/marker.scene", []press{{platform.KeyN, true}, {platform.KeyN, true}}},
		{"rooms", "scenes/marker.scene,scenes/platform.scene", nil},
		{"play", "scenes/marker.scene", []press{{keyPlay, false}}},
		{"flat", "scenes/platform.scene", []press{{keyFlat, false}, {platform.KeyTab, false}}},
		{"ledge", "scenes/ledge.scene", []press{{keyFlat, false}, {platform.KeyTab, false}, {platform.KeyTab, false}}},
		{"graph", "scenes/grove.scene", nil},
		{"layout", "empty.scene", []press{{keyRegenerate, true}}},
		{"layout2d", "empty.scene", []press{{keyRegenerate, true}, {keyFlat, false}}},
		{"empty", "empty.scene", nil},
		{"screen", "scenes/marker.scene", []press{{keyCanvas, false}}},
		{"beacon", "scenes/marker.scene", []press{{keyCharacter, false}}},
		{"clips", "scenes/marker.scene", []press{{keyCharacter, false}, {platform.KeyI, false}}},
		{"motion", "scenes/marker.scene", []press{{keyCharacter, false}, {platform.KeyI, false}, {keyPlay, false}}},
		{"rig", "scenes/marker.scene", []press{{keyCharacter, false}, {platform.KeyR, false}, {platform.KeyDown, false}}},
		{"lighting", "scenes/marker.scene", []press{{keyCharacter, false}, {platform.KeyH, false}}},
		{"face", "scenes/marker.scene", []press{{keyCharacter, false}, {platform.KeyF, false}, {platform.KeyPageDown, false}, {platform.KeyPageDown, false}, {platform.KeyPageDown, false}}},
		{"polygon", "scenes/slope.scene", []press{{keyFlat, false}}},
		{"crate", "scenes/push-crate.scene", []press{{keyFlat, false}}},
		{"translation", "scenes/marker.scene", []press{{keyCharacter, false}, {platform.KeyI, false}, {platform.KeyDown, false}, {platform.KeyEnter, false}, {platform.KeyK, false}, {platform.KeyDown, false}, {platform.KeyDown, false}, {platform.KeyPageDown, false}}},
		{"keys", "scenes/marker.scene", []press{{keyCharacter, false}, {platform.KeyI, false}, {platform.KeyEnter, false}, {platform.KeyK, false}, {platform.KeyPageDown, false}}},
		{"dialogue", "scenes/marker.scene", []press{{keyCharacter, false}, {platform.KeyEnter, false}}},
		{"character", "scenes/marker.scene", []press{{keyCharacter, false}}},
		{"audition", "scenes/marker.scene", []press{{keyCharacter, false}, {keyPlay, false}}},
	} {
		a := core.NewApp(store.NewPlugin(), previewTypes{}, &lift{})
		must(a.Start())
		s := &studio{root: root, path: v.scene, screenPath: "screens/hud.screen", charPath: "guide.character"}
		if v.name == "translation" || v.name == "rig" || v.name == "lighting" || v.name == "face" || v.name == "keys" || v.name == "beacon" || v.name == "dialogue" || v.name == "motion" || v.name == "clips" {
			s.charPath = "mesh.character"
		}
		must(s.Init(a))
		for _, size := range []image.Point{{1440, 900}, {960, 600}, {1280, 800}} {
			s.mouse = image.Pt(60, 160) // hovers a list row
			s.paint(size)
			if size.X == 1440 {
				for _, k := range v.keys {
					s.execute(k.key, k.ctrl)
					s.paint(size)
				}
			}
			if v.name == "motion" && size.X == 1440 {
				s.advance(24)
				s.paint(size)
			}
			if size.X == 1280 { // a window on a scaled display
				s.paintAt(size, size.Mul(2))
			}
			out := image.NewRGBA(s.layer.Rect)
			draw.Draw(out, out.Rect, image.NewUniform(color.RGBA{32, 35, 38, 255}), image.Point{}, draw.Src)
			draw.Draw(out, out.Rect, s.layer, image.Point{}, draw.Over)
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%d.png", v.name, size.X)))
			must(err)
			must(png.Encode(f, out))
			must(f.Close())
		}
		must(a.Shutdown())
		must(os.RemoveAll(filepath.Join(root, ".engine")))
	}
}
