package gamepreview

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/editor/internal/framepipe"
)

// Use Studio's actual build, child lifetime and frame transport. The room
// fixture belongs to the SDK workspace. Regular editor runs need no SDK.
func TestLightRoomPreview(t *testing.T) {
	root := os.Getenv("TROGON_LIGHTROOM_CAPTURE")
	if root == "" {
		t.Skip("run the graphics parity script with a Vulkan device")
	}
	if !filepath.IsAbs(root) {
		t.Fatal("capture directory must be absolute")
	}
	dir, err := filepath.Abs("../../../trogon/examples/lightroom")
	if err != nil {
		t.Fatal(err)
	}
	size := image.Pt(256, 160)
	game, img, _, err := launch(t.Context(), Config{Dir: dir, Project: root, Scene: "assets/room.pak"}, size)
	if err != nil {
		t.Fatal(err)
	}
	defer game.close()
	if err = os.MkdirAll(filepath.Join(root, "studio"), 0755); err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		if i > 0 {
			img, _, err = game.frame(size, nil, img, framepipe.Command{})
			if err != nil {
				t.Fatal(err)
			}
		}
		name := fmt.Sprintf("frame-%02d.png", i)
		var out bytes.Buffer
		if err = png.Encode(&out, img); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, "studio", name), out.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
		ref, err := os.ReadFile(filepath.Join(root, "sdk", name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(ref, out.Bytes()) {
			t.Errorf("Studio preview differs from SDK at camera %d", i)
		}
	}
}
