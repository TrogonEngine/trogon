package motion

import (
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFrame(t *testing.T) {
	l := Layer{Kind: "box", Width: 24, Height: 20, Color: color.NRGBA{R: 255, A: 255}}
	l.Set(Key{Frame: 2, X: 48, Y: 32, Scale: 1, Opacity: 1})
	l.Set(Key{Frame: 0, X: 16, Y: 32, Scale: 1, Opacity: 0})
	d := Document{Width: 64, Height: 64, FPS: 12, Frames: 3, Layers: []Layer{l}}
	c, err := d.Compile(nil)
	if err != nil {
		t.Fatal(err)
	}
	p := c.Frame(1)
	if a := p.RGBAAt(32, 32).A; a != 128 || p.RGBAAt(0, 0).A != 0 {
		t.Fatal(a)
	}
	dir := t.TempDir()
	for _, kind := range []string{"still", "sequence", "webm", "mp4"} {
		if kind == "webm" || kind == "mp4" {
			if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
				continue
			}
		}
		path := filepath.Join(dir, kind)
		if err := c.Export(t.Context(), path, kind, 1, nil); err != nil {
			t.Fatal(err)
		}
		files, err := os.ReadDir(path)
		if err != nil || len(files) == 0 || kind == "sequence" && len(files) != 3 {
			t.Fatal(kind, err)
		}
	}
	d.Layers = append(d.Layers, Layer{Kind: "text", Text: "Test", Size: 12, Keys: l.Keys}, Layer{Kind: "path", Width: 8, Height: 8, Path: [][2]float32{{0, 0}, {8, 8}, {0, 8}}, Keys: l.Keys}, Layer{Kind: "image", File: "still/frame-00001.png", Keys: l.Keys})
	if _, err := d.Compile(os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
}
