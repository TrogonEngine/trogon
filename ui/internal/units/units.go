// Package units converts between the pixels of a window and the units of its
// layout.
package units

import "math"

// Cover returns how many whole units of scale pixels it takes to cover pixels.
// They may miss a sixteenth of the last pixel, which nobody sees, rather than
// begin another unit for it.
func Cover(pixels, scale float64) int {
	if pixels <= 0 {
		return 0
	}
	if scale <= 0 {
		scale = 1
	}
	const noise = 1e-6 // of the division
	return max(1, int(math.Ceil((pixels-min(1./16, scale/2))/scale-noise)))
}

// Pixels returns the whole pixels of a length in units, a half rounded up.
func Pixels(length, scale float64) int {
	if scale <= 0 {
		scale = 1
	}
	return int(math.Floor(length*scale + .5))
}

// Whole returns the whole units that hold a length, for what records or
// allocates in whole units. Rounding down instead would lose the last pixels
// of a widget that the layout gave a fraction. Noise of the layout's
// arithmetic, such as 20.0001, does not count as a fraction.
func Whole(length float32) int {
	const noise = .01
	return int(math.Ceil(float64(length) - noise))
}
