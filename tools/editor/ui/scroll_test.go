package ui

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

func hierarchyPage(top int) ui.Editor {
	p := ui.Editor{Width: 1440, Height: 900, Selected: 7 - top, Document: "waterworks.scene"}
	for i := top; i < top+(900-ui.EditorBottom-ui.HierarchyFirst)/ui.EditorRow; i++ {
		p.Rows = append(p.Rows, fmt.Sprintf("Rack %02d / Shelf 8 / bottle # %04d", i/100, i))
		if i%6 == 2 {
			p.Rows[i-top] = "Válvula de pressão"
		}
		p.Marked = append(p.Marked, i%5 == 2)
	}
	return p
}
func TestScrollMatchesRepaint(t *testing.T) {
	var painter EditorPainter
	layer := painter.Overlay(hierarchyPage(0))
	top := 0
	for _, next := range []int{3, 7, 4, 0, 19, 1} {
		p := hierarchyPage(next)
		if painter.ScrollHierarchy(layer, p, next-top).Empty() {
			t.Fatal("unexpected full repaint")
		}
		want := EditorOverlay(p)
		if !bytes.Equal(layer.Pix, want.Pix) {
			for j, b := range layer.Pix {
				if b != want.Pix[j] {
					t.Fatalf("scroll %d to %d mismatch at (%d,%d) %d vs %d", top, next, j%layer.Stride/4, j/layer.Stride, b, want.Pix[j])
				}
			}
		}
		top = next
	}
}
func BenchmarkScrollHierarchy(b *testing.B) {
	var painter EditorPainter
	layer := painter.Overlay(hierarchyPage(0))
	pages := [2]ui.Editor{hierarchyPage(0), hierarchyPage(3)}
	i := 0
	b.ReportAllocs()
	for b.Loop() {
		i = 1 - i
		painter.ScrollHierarchy(layer, pages[i], 6*i-3)
	}
}
