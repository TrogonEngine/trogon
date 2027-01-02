package gfx

import "testing"

func TestScissorRectFits(t *testing.T) {
	for _, tc := range []struct {
		rect ScissorRect
		fits bool
	}{
		{ScissorRect{}, true},
		{ScissorRect{0, 0, 10, 8}, true},
		{ScissorRect{8, 7, 2, 1}, true},
		{ScissorRect{8, 7, 3, 1}, false},
		{ScissorRect{8, 7, 2, 2}, false},
		{ScissorRect{1, 0, 0, 1}, false},
		{ScissorRect{0, 1, 1, 0}, false},
		{ScissorRect{10, 0, 1, 1}, false},
		{ScissorRect{1, 0, ^uint32(0), 1}, false},
		{ScissorRect{0, ^uint32(0), 1, 1}, false},
	} {
		if got := tc.rect.Fits(10, 8); got != tc.fits {
			t.Errorf("%+v.Fits(10,8) = %t, want %t", tc.rect, got, tc.fits)
		}
	}
}
