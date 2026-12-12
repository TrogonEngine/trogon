package ui

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/contracts/ui"
)

func chromePacket(w, h int) ui.Editor {
	p := hierarchyPage(0)
	p.Menu.Groups = []string{"File", "Edit", "Tools", "View", "Play"}
	p.Width, p.Height = w, h
	p.Status = "Saved    /    waterworks.scene"
	p.Name = "pump discharge"
	p.TransformLabel = "LOCAL ROTATION    /    deg"
	p.ActiveIcon = ui.EntityMesh
	p.ID = "605d5733-5305"
	p.Tool = "Rotate   /   Local"
	p.ToolIndex = 2
	p.Icons = []ui.EntityIcon{ui.EntityMesh, ui.EntityModel, ui.EntityLight}
	p.Rows = p.Rows[:min(len(p.Rows), (h-ui.EditorBottom-ui.EditorFirst)/ui.EditorRow)]
	return p
}
func TestEditorChrome(t *testing.T) {
	var painter EditorPainter
	for _, size := range []image.Point{{1440, 900}, {1024, 720}, {800, 600}} {
		p := chromePacket(size.X, size.Y)
		for step := range 3 {
			p.HasLight = step == 1
			p.XYZ[0] = float32(step)
			p.Dirty = step > 0
			p.Revision = uint64(step)
			p.LightRGB = [3]byte{255, 171, 32}
			if step == 2 {
				p.Dock = ui.Dock{Left: 1800, Right: 1900, Bottom: 2300}
			}
			img := painter.Overlay(p)
			ref := EditorOverlay(p)
			if !bytes.Equal(img.Pix, ref.Pix) {
				for i, b := range img.Pix {
					if ref.Pix[i] != b {
						x, y := i%img.Stride/4, i/img.Stride
						t.Fatalf("stale label at %v, step %d pixel %d,%d got %v want %v", size, step, x, y, img.RGBAAt(x, y), ref.RGBAAt(x, y))
					}
				}
			}
			for k, cell := range painter.labels.previous {
				if len(k.txt) < 2 || k.width < 24 {
					continue
				}
				// Letters and shortcuts must fit vertically in the captured text cell.
				for x := range cell.Rect.Dx() {
					for _, y := range []int{0, cell.Rect.Dy() - 1} {
						if cell.RGBAAt(x, y) != solid(k.bg).At(0, 0) {
							t.Fatalf("clipped label %q at %v", k.txt, size)
						}
					}
				}
			}
			if dir := os.Getenv("GOD3_TEST_CHROME_DIR"); dir != "" {
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("dock-%dx%d-%d.png", p.Width, p.Height, step)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, img)
				if closeErr := f.Close(); closeErr != nil {
					t.Fatal(closeErr)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func BenchmarkEditorChrome(b *testing.B) {
	var painter EditorPainter
	p := chromePacket(1440, 900)
	painter.Overlay(p)
	b.ReportAllocs()
	for b.Loop() {
		p.XYZ[0] += .001
		painter.Overlay(p)
	}
}
