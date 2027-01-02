package sculpt

import (
	"bytes"
	"encoding/json"
	"image"
	"testing"
)

func TestDragContinuityAndSeams(t *testing.T) {
	const y = 64
	v := Preview{Width: 6, Height: 1, Pixels: make([]Hit, 6)}
	for i, u := range []float32{.1, .3, .35, .75, .8, .92} {
		v.Pixels[i] = Hit{Covered: true, UV: [2]float32{u, .5}}
		if i >= 3 {
			v.Pixels[i].triangle = 1
		}
	}
	doc := Paint{}
	mask := image.NewGray(image.Rect(0, 0, 128, 128))
	brush := Stroke{Radius: .03, Strength: 1}
	var d Drag
	d.Paint(&doc, mask, v, image.Pt(0, 0), brush)
	d.Paint(&doc, mask, v, image.Pt(5, 0), brush)
	if len(doc.Edits) != 1 {
		t.Fatal("more than one edit per drag")
	}
	for x := 13; x < 118; x++ {
		painted := mask.GrayAt(x, y).Y > 0
		if (x <= 44 || x >= 96) && !painted {
			t.Fatalf("gap at %d", x)
		}
		if x >= 50 && x <= 90 && painted {
			t.Fatalf("painted across UV seam at %d", x)
		}
	}
	want := bytes.Clone(mask.Pix)
	doc.SetBoundary(.45, true)
	doc.SetBoundary(.95, false)
	d = Drag{}
	brush.Erase = true
	d.Paint(&doc, mask, v, image.Pt(0, 0), brush)
	if mask.GrayAt(13, y).Y != 0 {
		t.Fatal("erase")
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var loaded Paint
	if err = json.Unmarshal(data, &loaded); err != nil {
		t.Fatal(err)
	}
	if !loaded.Undo() || loaded.Boundary() != .95 {
		t.Fatal("saved brush grouping")
	}
	loaded.Replay(mask)
	if !bytes.Equal(mask.Pix, want) {
		t.Fatal("mask replay differs")
	}
	if !loaded.Undo() || loaded.Boundary() != .6 || !loaded.Undo() || loaded.Undo() {
		t.Fatal("undo gestures")
	}
	loaded.Replay(mask)
	if !bytes.Equal(mask.Pix, make([]byte, len(mask.Pix))) {
		t.Fatal("mask did not clear")
	}
	if !loaded.Redo() || !loaded.Redo() || loaded.Boundary() != .95 {
		t.Fatal("redo")
	}
	loaded.SetBoundary(.8, true)
	if loaded.Redo() {
		t.Fatal("new gesture should clear redo")
	}
}

func TestDragMissAndInvalidUV(t *testing.T) {
	var doc Paint
	var drag Drag
	mask := image.NewGray(image.Rect(0, 0, 64, 64))
	v := Preview{Width: 4, Height: 1, Pixels: []Hit{{Covered: true, UV: [2]float32{.1, .5}}, {}, {Covered: true, UV: [2]float32{.9, .5}}, {Covered: true, UV: [2]float32{-.1, .5}}}}
	brush := Stroke{Radius: .05, Strength: .25}
	drag.Paint(&doc, mask, v, image.Pt(0, 0), brush)
	if !drag.Paint(&doc, mask, v, image.Pt(3, 0), brush) || len(doc.Edits[0].Dabs) != 2 || mask.GrayAt(32, 32).Y != 0 || mask.GrayAt(6, 32).Y != 64 {
		t.Fatal("invalid UVs and background must interrupt the stroke")
	}
}
