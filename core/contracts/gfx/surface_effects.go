package gfx

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Glints breaks the highlight of a surface into the sparkles of single
// flakes: metallic paint, snow, glitter, granite. Lengths are in units of
// the surface's coordinates: UV times UVScale, or metres when Triplanar.
//
// The flakes follow the surface's own roughness, so the sparkles add up to
// the highlight it had. Each is as sharp as the pixels are, near and far.
// They come from the sun, the moon, and point and spot lights. Area lights
// and the sky are too wide to pick single flakes, and stay smooth.
type Glints struct {
	// Density is the number of flakes per square unit.
	Density float32 `json:"density"`
	// Size is the width of a flake seen from close by; 0 is half of the
	// distance between two flakes.
	Size float32 `json:"size,omitempty"`
	// Spread is the angle in radians over which a flake reflects a light:
	// its own roughness and the light's width. Small ones make few, strong
	// sparkles that go out quickly as the eye moves. 0 is 0.05.
	Spread float32 `json:"spread,omitempty"`
	// Colour gives each flake a hue of its own, from 0 to 1.
	Colour float32 `json:"colour,omitempty"`
}

// Interior shows rooms behind the windows of a flat facade, without any
// geometry: each room is a box that the shader looks into, with its own
// walls, furniture, curtains and lamp. One unit of the surface's
// coordinates, UV times UVScale, is one room; V grows downwards. The mesh
// needs tangents. The material's own maps cover the wall around the panes.
type Interior struct {
	// Size is the width, height and depth of a room in metres. Width and
	// height must be those that one unit of the coordinates covers.
	Size mgl32.Vec3 `json:"size"`
	// Window is the glazed part of a room's front: left, bottom, right and
	// top, from 0 to 1. Zero is {0.14, 0.24, 0.86, 0.88}.
	Window mgl32.Vec4 `json:"window,omitzero"`
	// Panes is how many panes a window has across and up; 0 is 1.
	Panes [2]uint8 `json:"panes,omitzero"`
	// Lit and LitByDay are the shares of the rooms whose lamp is on in the
	// dark and in full daylight. They go on one by one as the sky darkens.
	Lit      float32 `json:"lit"`
	LitByDay float32 `json:"lit_by_day,omitempty"`
	// Glow is how bright a white wall is under the lamp.
	Glow float32 `json:"glow"`
	// Curtains is the share of the windows that have some.
	Curtains float32 `json:"curtains,omitempty"`
	// Frame is the colour of the window frames; zero is white paint.
	Frame mgl32.Vec3 `json:"frame,omitzero"`
	// Seed chooses other rooms. So does an instance colour that differs by
	// 1/64 or more, to tell apart buildings that share a material.
	Seed uint32 `json:"seed,omitempty"`
}

func inRange(lo, hi float32, values ...float32) bool {
	for _, v := range values {
		if !(v >= lo && v <= hi) {
			return false
		}
	}
	return true
}

// Weave describes a repeating fabric draft. A '1' puts the warp (along V)
// above the weft (along U). '0' reverses the crossing. AnisotropyRotation
// turns the draft and the highlight together. Threads is the number of
// crossings per scaled UV unit. Warp and Weft multiply the base colour.
type Weave struct {
	Pattern []string   `json:"pattern"`
	Threads mgl32.Vec2 `json:"threads"`
	Warp    mgl32.Vec3 `json:"warp"`
	Weft    mgl32.Vec3 `json:"weft"`
	Crimp   float32    `json:"crimp,omitempty"` // normal slope in [0,1]
}

func (w *Weave) validate() error {
	if w == nil {
		return nil
	}
	if len(w.Pattern) == 0 || len(w.Pattern) > 8 || len(w.Pattern[0]) == 0 || len(w.Pattern[0]) > 8 ||
		!inRange(.001, 1e6, w.Threads[:]...) || !inRange(0, 1, w.Crimp) || !inRange(0, 1, w.Warp[:]...) || !inRange(0, 1, w.Weft[:]...) {
		return errors.New("invalid weave parameters")
	}
	for _, row := range w.Pattern {
		if len(row) != len(w.Pattern[0]) {
			return errors.New("weave rows must have equal width")
		}
		for _, cell := range row {
			if cell != '0' && cell != '1' {
				return errors.New("weave crossings must be 0 or 1")
			}
		}
	}
	return nil
}

func (g *Glints) validate() error {
	if g == nil {
		return nil
	}
	if !(g.Density > 0 && g.Density <= 1e12) || !inRange(0, 1, g.Size, g.Spread, g.Colour) || g.Spread != 0 && g.Spread < .001 {
		return errors.New("invalid glints")
	}
	return nil
}

func (s *Interior) validate() error {
	if s == nil {
		return nil
	}
	w := s.Window
	if !inRange(.1, 1000, s.Size[:]...) || !inRange(0, 1, w[0], w[1], w[2], w[3], s.Lit, s.LitByDay, s.Curtains) ||
		w != (mgl32.Vec4{}) && (w[2] <= w[0] || w[3] <= w[1]) || !inRange(0, 65504, s.Glow) || !inRange(0, 1, s.Frame[:]...) || s.Panes[0] > 16 || s.Panes[1] > 16 {
		return errors.New("invalid interior")
	}
	return nil
}

// FlakeSize is Size, or its default.
func (g *Glints) FlakeSize() float32 {
	if g.Size > 0 {
		return g.Size
	}
	return .5 / float32(math.Sqrt(float64(g.Density)))
}
