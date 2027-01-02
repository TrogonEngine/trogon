package ui

import (
	"bytes"
	"fmt"
	"image"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
)

func TestPlaytestLabLayout(t *testing.T) {
	var painter EditorPainter
	for _, size := range []image.Point{{800, 600}, {1024, 720}, {1440, 900}} {
		p := chromePacket(size.X, size.Y)
		c := p.Controls()
		if c.Playtests.Empty() || c.Playtests.Overlaps(c.Play) || c.Playtests.Overlaps(c.Palette) || c.Playtests.Overlaps(c.Undo) {
			t.Fatal(size, c)
		}
		m := &ui.Lab{Sweep: true, Selected: 19, First: 15, Context: "Level", Summary: "216 runs", Primary: "Run suite", Secondary: "Sweep step height", Action: "Ask Codex", Copy: "Copy evidence", CanSend: true, Available: true, Details: []string{"Step height 39 cm", "Results"}}
		p.Lab = m
		for i := 20; i <= 55; i++ {
			status := "MISS"
			if i >= 29 && i <= 38 {
				status = "PASS"
			}
			m.Rows = append(m.Rows, ui.LabRow{Name: fmt.Sprintf("%d cm", i), Status: status})
		}
		for step := range 4 {
			if step == 1 {
				m.Selected--
			}
			if step == 2 {
				m.Editing = true
				m.Rows = nil
				m.Prompt = "Lift the step"
				m.Caret = 4
				m.Selected = 0
				m.First = 0
			}
			b := ui.LabBounds(size.X, size.Y, m.Editing)
			if b.List.Overlaps(b.Detail) || b.Detail.Overlaps(b.Action) || b.Copy.Overlaps(b.Back) || b.Lines() < 2 || b.Page() < 1 {
				t.Fatal(size, b)
			}
			if size.Y >= 900 && !m.Editing && b.RangeStrip(m).Empty() {
				t.Fatal("missing overview")
			}
			a := painter.Overlay(p)
			if !bytes.Equal(a.Pix, EditorOverlay(p).Pix) {
				t.Fatalf("stale lab pixels at %v step %d", size, step)
			}
		}
	}
}
