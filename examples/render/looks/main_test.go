package main

import (
	"testing"

	"github.com/trogonengine/trogon/graphics/render/window"
)

func TestHDRPresentation(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		frames, presents, minimum uint64
		pass                      bool
	}{
		{"no scene", 0, 5, 0, false},
		{"draw only", 4, 0, 0, false},
		{"single presentation", 1, 1, 0, true},
		{"occluded", 1, 1, 30, false},
		{"present pending", 30, 29, 30, false},
		{"sustained", 31, 30, 30, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkPresentation(tc.frames, window.Stats{Presents: tc.presents}, tc.minimum)
			if (err == nil) != tc.pass {
				t.Fatalf("frames=%d presents=%d minimum=%d, result %v", tc.frames, tc.presents, tc.minimum, err)
			}
		})
	}
}
