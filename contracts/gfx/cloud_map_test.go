package gfx

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestCloudMap(t *testing.T) {
	m := NewCloudMap(64, 32)
	storm := CloudTexel{Coverage: 1, Type: CloudCumulonimbus, Height: .8, Rain: 1}
	m.Paint(.5, .5, .2, storm, 1)
	c := CloudCover{Map: m, Size: mgl32.Vec2{6400, 3200}, Center: mgl32.Vec2{1000, 0}, Offset: mgl32.Vec2{0, 500}}
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < .03 }
	if got := c.At(1000, 500); !near(got.Coverage, 1) || !near(got.Type, 2./3) || !near(got.Height, .8) || !near(got.Rain, 1) {
		t.Errorf("under the storm: %+v", got)
	}
	if got := c.At(1000+1500, 500); got != (CloudTexel{}) {
		t.Errorf("beside it: %+v", got)
	}
	if got := c.At(1000+6400, 500); got != (CloudTexel{}) {
		t.Errorf("off the map: %+v", got)
	}
	c.Repeat = true
	if got := c.At(1000+6400, 500); !near(got.Coverage, 1) {
		t.Errorf("on the next tile: %+v", got)
	}
	if m.Version != 2 {
		t.Errorf("version %d", m.Version)
	}
	// Over an edge.
	m.Paint(0, 0, .1, CloudTexel{Coverage: 1}, 1)
	if m.texel(63, 31)[0] < .5 {
		t.Error("a brush stops at the edge")
	}
	m.Texels = m.Texels[1:]
	if c.Validate() == nil {
		t.Error("a short map is accepted")
	}
	if (&CloudCover{Map: NewCloudMap(1, 1), Scale: -1}).Validate() == nil {
		t.Error("a negative scale is accepted")
	}
}

func TestCloudMapFromImage(t *testing.T) {
	img := image.NewNRGBA(image.Rect(3, 3, 5, 4))
	img.SetNRGBA(3, 3, color.NRGBA{200, 100, 50, 255})
	img.SetNRGBA(4, 3, color.NRGBA{200, 100, 50, 55})
	m, err := CloudMapFromImage(img)
	if err != nil {
		t.Fatal(err)
	}
	if want := [8]byte{200, 100, 50, 0, 200, 100, 50, 200}; [8]byte(m.Texels) != want {
		t.Errorf("%v, want %v", m.Texels, want)
	}
	if _, err := CloudMapFromImage(image.NewNRGBA(image.Rect(0, 0, 0, 0))); err == nil {
		t.Error("an empty picture is accepted")
	}
}
