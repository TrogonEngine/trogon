package main

import (
	"image"
	"image/color"
	"testing"
)

func TestFrameComparison(t *testing.T) {
	a := image.NewGray(image.Rect(0, 0, 10, 10))
	b := image.NewGray(a.Bounds())
	if c := checkFrame(a, nil); !c.Blank || !c.Review {
		t.Fatal(c)
	}
	a.SetGray(1, 1, color.Gray{Y: 100})
	b.SetGray(1, 1, color.Gray{Y: 112})
	if c := checkFrame(a, b); c.Review || c.Changed != 0 {
		t.Fatal(c)
	}
	b.SetGray(1, 1, color.Gray{Y: 113})
	b.SetGray(1, 2, color.Gray{Y: 240})
	if c := checkFrame(a, b); !c.Review || c.Changed != .02 || c.Blank {
		t.Fatal(c)
	}
	if c := checkFrame(a, image.NewGray(image.Rect(0, 0, 20, 10))); !c.Review || !c.DifferentSize {
		t.Fatal(c)
	}
	if _, err := decodeFrame([]byte("bad")); err == nil {
		t.Fatal("invalid png accepted")
	}
}
