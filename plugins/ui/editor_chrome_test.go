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

// GOD3_TEST_CHROME_DIR also keeps the empty-scene shell for review.
func TestEmptyChromeCapture(t *testing.T) {
	dir := os.Getenv("GOD3_TEST_CHROME_DIR")
	if dir == "" {
		t.Skip("set GOD3_TEST_CHROME_DIR to write the capture")
	}
	for _, size := range []image.Point{{1440, 900}, {800, 600}} {
		p := chromePacket(size.X, size.Y)
		p.Empty, p.Rows, p.RowCount, p.Icons = true, nil, 0, nil
		p.Name, p.ID, p.TransformLabel, p.Document, p.Tool = "", "", "", "blank.scene", "Move   /   World"
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("empty-%dx%d.png", size.X, size.Y)))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, EditorOverlay(p))
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil {
			t.Fatal(err)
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

// Check both the hit areas and the actual shaped text at narrow splits.
func TestBlockChrome(t *testing.T) {
	for _, left := range []int{174, 216, 238, 240} {
		p := chromePacket(800, 600)
		p.Dock = ui.Dock{Left: left * 10000 / p.Width, Right: 2700, SelectionTab: true}
		p.RowCount = 12345
		p.Name, p.TransformLabel = "Block 7", "Position"
		var painter EditorPainter
		for _, empty := range []bool{false, true} {
			p.Empty = empty
			if empty {
				p.Rows, p.RowCount = nil, 0
			}
			c := p.Controls()
			if c.Play.Empty() || (empty && c.Palette.Empty()) || c.Rooms.Empty() ||
				c.AddBlock.Dy() != 28 || c.AddBlock.Dx() < 28 || c.AddBlock.Overlaps(c.Rooms) ||
				!c.AddBlock.In(image.Rect(0, ui.EditorTop, left-6, ui.EditorFirst)) {
				t.Fatalf("left %d, empty %t: missing or overlapping controls %+v", left, empty, c)
			}
			// Tools only change the mode, so the toolbar keeps them.
			if empty && (!c.Fields.Empty() || !c.Light.Empty() || c.Tools[0].Empty()) {
				t.Fatal("actions enabled without a target", c)
			}
			img := painter.Overlay(p)
			a := c.AddBlock
			if img.RGBAAt(a.Min.X+5, a.Min.Y+5) != solid(orange).At(0, 0) ||
				img.RGBAAt(a.Min.X+16, a.Min.Y+16) == solid(orange).At(0, 0) {
				t.Fatal("missing orange plus", a)
			}
			want := map[string]bool{"Hierarchy": true, "12345 items": !empty, "0 items": empty,
				"Fields": !empty, p.TransformLabel: !empty, p.Name: !empty, "Empty scene": empty,
				"Add block": empty, "Ctrl+Shift+N": empty, "No selection": empty}
			for k, cell := range painter.labels.previous {
				expected, ok := want[k.txt]
				if !ok {
					continue
				}
				if !expected {
					t.Fatalf("empty %t showed %q", empty, k.txt)
				}
				delete(want, k.txt)
				if !empty && k.txt != "Hierarchy" && k.txt != "12345 items" {
					continue
				}
				// Compare against an unconstrained label. Checking the final
				// column alone misses a word wrapped off the bottom.
				ref := chrome{image.NewRGBA(image.Rect(0, 0, len(k.txt)*k.sz+4, k.sz+6)), new(EditorPainter)}
				ref.label(0, 0, ref.Rect.Dx(), k.txt, k.sz, k.fg, k.bg, k.bold)
				ref.flushLabels()
				for y := range ref.Rect.Dy() {
					for x := range ref.Rect.Dx() {
						if ink := ref.RGBAAt(x, y); ink != solid(k.bg).At(0, 0) && ink != cell.RGBAAt(x, y) {
							t.Fatalf("clipped %q at left width %d (%d px cell)", k.txt, left, k.width)
						}
					}
				}
			}
			for txt, missing := range want {
				if missing {
					t.Fatalf("empty %t missing %q", empty, txt)
				}
			}
		}
		p.Playing = true
		if !p.Controls().AddBlock.Empty() {
			t.Fatal("add during play")
		}
	}
}
