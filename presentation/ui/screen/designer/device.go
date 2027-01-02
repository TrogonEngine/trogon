package designer

import (
	"math"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

// Device is a screen preview in physical pixels. Scale is pixels per layout
// point. Zero follows the display that hosts the editor.
type Device struct {
	Pixels geometry.Size
	Scale  float32
}

// Device returns the current preview settings, independent of canvas zoom.
func (e *Editor) Device() Device { return e.device }

// PixelRatio returns the effective pixels per layout point.
func (e *Editor) PixelRatio() float32 {
	if e.device.Scale > 0 {
		return e.device.Scale
	}
	return e.displayScale
}

// SetDisplayScale follows a change in the host monitor without touching a
// fixed device preset or creating a document edit.
func (e *Editor) SetDisplayScale(scale float32) {
	if !(scale >= .25 && scale <= 8) {
		scale = 1
	}
	if scale != e.displayScale {
		e.displayScale = scale
		if e.device.Scale == 0 {
			e.resize(e.deviceSize())
		}
	}
}

// SetDevice changes the preview resolution and DPI together.
func (e *Editor) SetDevice(d Device) {
	if d == e.device || d.Pixels.Width < 1 || d.Pixels.Height < 1 ||
		d.Scale != 0 && !(d.Scale >= .25 && d.Scale <= 8) {
		return
	}
	e.device = d
	e.resize(e.deviceSize())
}

func (e *Editor) deviceSize() geometry.Size {
	points := func(px float32) float32 {
		return float32(math.Ceil(float64(px) / float64(e.PixelRatio())))
	}
	return geometry.Sz(points(e.device.Pixels.Width), points(e.device.Pixels.Height))
}
