package studio

import (
	"bytes"
	"image"
	"testing"
)

func TestRasterRepaint(t *testing.T) {
	s := benchStudio(t, 12)
	s.paint(testSize)
	first := s.layer
	pixels := &first.Pix[0]
	want := bytes.Clone(first.Pix)
	for i := range first.Pix {
		first.Pix[i] = 0xff
	}
	// A full repaint must supersede any pending partial upload.
	s.changed = image.Rect(1, 1, 7, 7)
	s.paint(testSize)
	if s.layer != first || &s.layer.Pix[0] != pixels {
		t.Fatal("reallocated the overlay at the same size")
	}
	if s.changed != first.Rect {
		t.Fatalf("upload region %v, want %v", s.changed, first.Rect)
	}
	if !bytes.Equal(want, s.layer.Pix) {
		t.Fatal("repainting left stale pixels or changed the image")
	}

	// The same logical size may need a new physical backing at a different DPI.
	out := image.Pt(1440, 900)
	s.paintAt(testSize, out)
	if s.layer == first || s.layer.Rect.Size() != out || !s.changed.Empty() {
		t.Fatalf("resized overlay %v, upload region %v", s.layer.Rect, s.changed)
	}
	scaled := s.layer
	s.paintAt(testSize, out)
	if s.layer != scaled || s.changed != scaled.Rect {
		t.Fatal("scaled repaint did not reuse and refresh the overlay")
	}
}
