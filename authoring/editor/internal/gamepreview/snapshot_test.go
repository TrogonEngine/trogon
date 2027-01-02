package gamepreview

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/framepipe"
)

// A snapshot belongs to the game. The editor passes its bytes through
// unchanged, including non-JSON content and embedded zeroes.
func TestPreviewSnapshot(t *testing.T) {
	dir := fixture(t)
	const child = `package main
import (
    "image"
    "os"
    "github.com/trogonengine/trogon/foundation/core"
    "github.com/trogonengine/trogon/authoring/editor/preview"
)
func main() {
    b, err := os.ReadFile(os.Getenv("TROGON_SNAPSHOT"))
    if err != nil { panic(err) }
    if err := preview.Run(core.NewApp(), func(img *image.RGBA) error {
        copy(img.Pix, b)
        return nil
    }); err != nil { panic(err) }
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(child), 0600); err != nil {
		t.Fatal(err)
	}
	data := []byte{201, 0, 83, 255}
	game, img, _, err := launch(t.Context(), Config{Dir: dir, Project: t.TempDir(), Snapshot: data}, image.Pt(32, 24))
	if err != nil {
		t.Fatal(err)
	}
	defer game.close()
	if string(img.Pix[:4]) != string(data) {
		t.Fatalf("preview returned %v, want %v", img.Pix[:4], data)
	}
}

// Exercise a real external preview when a caller supplies a trusted game,
// an exported snapshot and a directory for the captured frame.
func TestPreviewCapture(t *testing.T) {
	root := os.Getenv("TROGON_PREVIEW_CAPTURE")
	if root == "" {
		t.Skip("set TROGON_PREVIEW_CAPTURE to capture a real game")
	}
	dir, project := os.Getenv("TROGON_PREVIEW_DIR"), os.Getenv("TROGON_PREVIEW_PROJECT")
	scene := os.Getenv("TROGON_PREVIEW_SCENE")
	if !filepath.IsAbs(root) || !filepath.IsAbs(dir) || !filepath.IsAbs(project) {
		t.Fatal("expected absolute capture, preview and project directories")
	}
	data, err := os.ReadFile(os.Getenv("TROGON_PREVIEW_SNAPSHOT"))
	if err != nil {
		t.Fatal(err)
	}
	size := image.Pt(320, 180)
	game, img, _, err := launch(t.Context(), Config{Dir: dir, Project: project, Scene: scene, Snapshot: data}, size)
	if err != nil {
		t.Fatal(err)
	}
	defer game.close()
	img, _, err = game.frame(t.Context(), size, nil, img, framepipe.Command{})
	if err != nil {
		t.Fatal(err)
	}
	lo, hi := uint8(255), uint8(0)
	for i := 0; i < len(img.Pix); i += 4 {
		lo = min(lo, img.Pix[i])
		hi = max(hi, img.Pix[i])
	}
	if hi-lo < 64 {
		t.Fatalf("low contrast frame [%d,%d]", lo, hi)
	}
	f, err := os.Create(filepath.Join(root, "studio.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

// A preview entry point may import a game package outside its own directory.
func TestPreviewWatchSharedPackage(t *testing.T) {
	root := fixture(t)
	dir := filepath.Join(root, "preview")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	main := strings.Replace(source, "import (", "import (\n shared \"preview.test/game\"", 1)
	main = strings.Replace(main, "img.Pix[0]=11", "img.Pix[0]=shared.Value", 1)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(main), 0600); err != nil {
		t.Fatal(err)
	}
	write := func(value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "shared.go"), []byte("package shared\nconst Value = "+value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("33")
	size := image.Pt(32, 24)
	host, err := Start(t.Context(), Config{Dir: dir, WatchDir: root, Project: t.TempDir()}, size)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	var previous *image.RGBA
	for _, value := range []byte{33, 44} {
		deadline := time.Now().Add(30 * time.Second)
		for {
			status, frame := host.Poll(size, previous)
			if frame != nil {
				previous = frame
				if frame.Pix[0] == value {
					break
				}
			}
			if status.Problem != "" || time.Now().After(deadline) {
				t.Fatalf("waiting for shared value %d: %s", value, status.String())
			}
			time.Sleep(5 * time.Millisecond)
		}
		if value == 33 {
			write("44")
		}
	}
}
