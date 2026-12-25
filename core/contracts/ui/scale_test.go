package ui

import "testing"

func TestCanvasScale(t *testing.T) {
	for _, tc := range []struct {
		w, h         int
		os, ui, want float32
	}{
		{1280, 800, 1.5, 1.5, 1}, {2560, 1080, 1.5, 1.5, 1.5}, {1024, 768, 1.5, 1.5, .8}, {3840, 2160, 1.5, 1.5, 2.25},
		{1920, 1080, 1, 1.25, 1.25}, {0, 0, 1, 1, 0},
	} {
		if got := CanvasScale(tc.w, tc.h, tc.os, tc.ui); got != tc.want {
			t.Error(tc, got)
		}
	}
}
