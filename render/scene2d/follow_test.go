package scene2d

import "testing"

func TestFollow(t *testing.T) {
	centre := func(c Camera) (x, y float32) { return (400 - c.OffsetX) / c.Scale, (300 - c.OffsetY) / c.Scale }
	check := func(what string, c Camera, wx, wy float32) {
		t.Helper()
		if x, y := centre(c); max(x-wx, wx-x, y-wy, wy-y) > 1e-3 {
			t.Errorf("%s: the centre is (%g, %g), want (%g, %g)", what, x, y, wx, wy)
		}
	}
	var f Follow
	check("no settings", f.Update(7, -3, .02, 800, 600, 10), 7, -3)

	f = Follow{FreeW: 10, FreeH: 4}
	check("start", f.Update(0, 0, .02, 800, 600, 10), 0, 0)
	check("inside the free area", f.Update(4, -1.5, .02, 800, 600, 10), 0, 0)
	check("past its edges", f.Update(8, -5, .02, 800, 600, 10), 3, -3)

	f = Follow{Bounds: Rect{X: 0, Y: 0, W: 200, H: 50}}
	check("at the world's corner", f.Update(1, 1, .02, 800, 600, 10), 40, 25) // the view is higher than the world
	check("at the other end", f.Update(199, 1, .02, 800, 600, 10), 160, 25)

	f = Follow{Lag: .1}
	f.Update(0, 0, .02, 800, 600, 10)
	if x, _ := centre(f.Update(10, 0, .02, 800, 600, 10)); x <= 0 || x >= 5 {
		t.Errorf("a trailing camera went to %g of 10 in one frame", x)
	}
	f.Cut()
	check("after a cut", f.Update(10, 0, .02, 800, 600, 10), 10, 0)
}
