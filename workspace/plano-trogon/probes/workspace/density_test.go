package studio

import (
	"image"
	"os"
	"path/filepath"
	"testing"
)

// Exercise the editor's settings parser, dock layout, CPU painting and
// logical hit regions at simulated monitor densities. No window is opened.
func TestWorkspaceDensity(t *testing.T) {
	file := filepath.Join(t.TempDir(), "studio.json")
	saved := DefaultSettings()
	saved.HierarchyWidth, saved.InspectorWidth = 360, 400
	if err := saved.Write(file); err != nil {
		t.Fatal(err)
	}
	opts, err := ReadSettings(file)
	if err != nil || opts != saved {
		t.Fatal("settings changed", opts, err)
	}
	root := sampleProject(t)
	if err := os.CopyFS(root, os.DirFS("../character/testdata")); err != nil {
		t.Fatal(err)
	}
	e := settingsProject(t, root, "scenes/marker.scene", opts)
	var snapshot AccessibilitySnapshot
	e.access.publish = func(s AccessibilitySnapshot) { snapshot = s }
	for _, d := range []struct {
		w, h  int
		scale float64
	}{
		{2560, 1600, 2}, {1920, 1200, 1.5}, {1280, 800, 1}, {960, 600, 1}, {2560, 1600, 2},
	} {
		out := image.Pt(d.w, d.h)
		size := e.displaySize(d.w, d.h, d.scale)
		e.paintAt(size, out)
		left, _, right := e.docks(size)
		view := e.viewRect(size)
		if left.Dx() < 208 || right.Dx() < 236 || view.Dx() < 350 || view.Overlaps(left) || view.Overlaps(right) || left.Overlaps(right) {
			t.Fatal("inaccessible panel", left, view, right)
		}
		if size.X >= 1280 && (left.Dx() != 360 || right.Dx() != 400) {
			t.Fatal("lost widths", left, right)
		}
		var checked int
		for _, c := range snapshot.Controls {
			if c.ReadOnly || c.Disabled {
				continue
			}
			drawn := image.Rectangle{Min: toPixels(c.Bounds.Min, size, out), Max: toPixels(c.Bounds.Max, size, out)}
			if drawn.Empty() || !drawn.In(e.layer.Rect) {
				t.Fatal("clipped control", c.ID, drawn)
			}
			pos := center(drawn)
			logical := image.Pt(pos.X*size.X/out.X, pos.Y*size.Y/out.Y)
			if !logical.In(c.Bounds) {
				t.Fatal("missed target", c.ID, logical, c.Bounds)
			}
			checked++
		}
		if checked == 0 || snapshot.Size != size {
			t.Fatal("no controls")
		}
		t.Logf("scale %.1f physical %v logical %v widths %d/%d, %d control centers", d.scale, out, size, left.Dx(), right.Dx(), checked)
	}
	if reopened, err := ReadSettings(file); err != nil || reopened != saved {
		t.Fatal("resize overwrote settings", err)
	}
	for _, bad := range []string{"{", `{"hierarchy_width":9000}`, `{"inspector_width":-1}`, `{"scale_percent":-100}`} {
		if err := os.WriteFile(file, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		recovered, err := ReadSettings(file)
		if err == nil || recovered.HierarchyWidth != 0 || recovered.InspectorWidth != 0 || recovered.ScalePercent != 100 || recovered.Autosave {
			t.Fatal("bad fallback", bad, recovered, err)
		}
	}
}
