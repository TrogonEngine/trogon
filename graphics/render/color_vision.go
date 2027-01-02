package render

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// ColorBlindness is a kind of colour vision deficiency.
type ColorBlindness uint8

// The kinds: the eye lacks the cones for long, medium or short waves.
const (
	NoColorBlindness ColorBlindness = iota
	Protanopia                      // red looks dark, and red and green alike
	Deuteranopia                    // red and green look alike
	Tritanopia                      // blue and green, and yellow and pink look alike
)

// ColorVision is a filter over the finished picture. The zero value is off
// and costs nothing. Greys never change.
type ColorVision struct {
	// Correct is the player's setting: it moves the differences that this
	// kind of eye misses into colours that it sees. Strength, from 0 to 1,
	// is how far.
	Correct  ColorBlindness
	Strength float32
	// Simulate shows the picture as this kind of eye sees it, after the
	// correction, so that a developer can check a game. Severity, from 0 to
	// 1, goes from normal vision to cones that are missing.
	Simulate ColorBlindness
	Severity float32
}

func (v ColorVision) filters() bool {
	return v.Correct != NoColorBlindness && v.Strength > 0 || v.Simulate != NoColorBlindness && v.Severity > 0
}

// seen is what each kind of eye makes of linear Rec. 709 light, from Machado,
// Oliveira and Fernandes, "A physiologically-based model for simulation of
// color vision deficiency" (2009), severity 1. Row by row.
var seen = [...][3]mgl32.Vec3{
	Protanopia:   {{.152286, 1.052583, -.204868}, {.114503, .786281, .099216}, {-.003882, -.048116, 1.051998}},
	Deuteranopia: {{.367322, .860646, -.227968}, {.280085, .672501, .047413}, {-.011820, .042940, .968881}},
	Tritanopia:   {{1.255528, -.076749, -.178779}, {-.078411, .930809, .147602}, {.004733, .691367, .303900}},
}

func (k ColorBlindness) matrix() mgl32.Mat3 {
	if k == NoColorBlindness {
		return mgl32.Ident3()
	}
	m := seen[k]
	return mgl32.Mat3FromRows(m[0], m[1], m[2])
}

// shift adds what the eye misses to the other two colours.
func (k ColorBlindness) shift() mgl32.Mat3 {
	if k == Tritanopia {
		return mgl32.Mat3FromRows(mgl32.Vec3{1, 0, .7}, mgl32.Vec3{0, 1, .7}, mgl32.Vec3{})
	}
	return mgl32.Mat3FromRows(mgl32.Vec3{}, mgl32.Vec3{.7, 1, 0}, mgl32.Vec3{.7, 0, 1})
}

// matrix is the whole filter, on linear light.
func (v ColorVision) matrix() mgl32.Mat3 {
	missed := mgl32.Ident3().Sub(v.Correct.matrix())
	correct := mgl32.Ident3().Add(v.Correct.shift().Mul3(missed).Mul(v.Strength))
	simulate := mgl32.Ident3().Mul(1 - v.Severity).Add(v.Simulate.matrix().Mul(v.Severity))
	return simulate.Mul3(correct)
}

// ColorVision returns the filter set by SetColorVision.
func (r *Renderer) ColorVision() ColorVision { return r.vision }

// SetColorVision changes the colour vision filter, between frames. It covers
// every view with a picture of its own, the game's screens (package screenui)
// and the HUD included. Mirrors and screens in the scene are filtered once,
// with the view that shows them. What an application draws over the window
// after the renderer is not covered.
//
// The first use builds a pipeline in the background, and the picture stays
// unfiltered until it is there.
func (r *Renderer) SetColorVision(v ColorVision) error {
	if err := r.optionAllowed("the colour vision filter"); err != nil {
		return err
	}
	if v.Correct > Tritanopia || v.Simulate > Tritanopia || !(v.Strength >= 0 && v.Strength <= 1) || !(v.Severity >= 0 && v.Severity <= 1) {
		return fmt.Errorf("render: invalid colour vision filter %+v", v)
	}
	if v != r.vision {
		r.vision = v
		r.invalidate()
	}
	return nil
}

// filtering reports whether a view with an output of the given format goes
// through the filter this frame.
func (r *Renderer) filtering(out gfx.TextureFormat) (bool, error) {
	if !r.vision.filters() {
		return false, nil
	}
	key := visionKey(out)
	r.cache.Request(key)
	_, ok, failed := r.ready(key)
	if failed {
		return false, errBuiltinFailed
	}
	return ok, nil
}
