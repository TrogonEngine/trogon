package render

import (
	"bytes"
	"testing"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/canvas/scene"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// TestSceneCanvasRoundClip: a rounded clip leaves its corners clear and
// fills its middle; a square clip fills the corner.
func TestSceneCanvasRoundClip(t *testing.T) {
	draw := func(radius float32) *gg.Pixmap {
		sc := scene.NewScene()
		c := NewSceneCanvas(sc, 100, 100)
		defer c.Close()
		c.PushClipRoundRect(geometry.NewRect(10, 10, 80, 80), radius)
		c.DrawRect(geometry.NewRect(0, 0, 100, 100), widget.ColorRed)
		c.PopClip()
		pm := gg.NewPixmap(100, 100)
		r := scene.NewRenderer(100, 100)
		defer r.Close()
		if err := r.Render(pm, sc); err != nil {
			t.Fatal(err)
		}
		return pm
	}
	round, square := draw(30), draw(0)
	if a := draw(-1).GetPixel(12, 12).A; a < 0.9 {
		t.Errorf("negative radius must preserve the square corner, alpha %v", a)
	}
	// Compare the entire clip against the largest possible circle.
	if !bytes.Equal(draw(100).Data(), draw(40).Data()) {
		t.Error("oversized clip radius differed from half the shorter side")
	}
	if a := round.GetPixel(12, 12).A; a > 0.1 {
		t.Errorf("rounded corner covered, alpha %v", a)
	}
	if a := square.GetPixel(12, 12).A; a < 0.9 {
		t.Errorf("square corner not covered, alpha %v", a)
	}
	for _, p := range [][2]int{{50, 50}, {50, 12}, {12, 50}} {
		if a := round.GetPixel(p[0], p[1]).A; a < 0.9 {
			t.Errorf("rounded clip edge %v not covered, alpha %v", p, a)
		}
	}
	if a := round.GetPixel(5, 50).A; a > 0.1 {
		t.Errorf("outside the clip covered, alpha %v", a)
	}
}
