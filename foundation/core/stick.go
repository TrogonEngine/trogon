package core

import (
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/exact"
)

// StickResponse shapes the length of the movement stick without changing
// direction. DeadZone is the neutral radius in [0,1). Curve blends linear
// (0) and cubic (1) response after rescaling the remaining travel.
type StickResponse struct {
	DeadZone float32 `json:"dead_zone"`
	Curve    float32 `json:"curve"`
}

// StickAxes returns the gamepad axes that move and look, across and down, or
// -1 where the map has none.
func (m *ActionMap) StickAxes() (move, look [2]int) { return m.moveAxes, m.lookAxes }

// MoveResponse returns the movement stick settings in use.
func (m *ActionMap) MoveResponse() StickResponse { return m.response }

// SetMoveResponse changes the movement stick between ticks. The zero
// value passes through raw axes. Digital buttons are always full strength.
func (m *ActionMap) SetMoveResponse(r StickResponse) error {
	if m.moveAxes[0] < 0 {
		return fmt.Errorf("action map: move_response requires move_axes")
	}
	if !(r.DeadZone >= 0 && r.DeadZone < 1 && r.Curve >= 0 && r.Curve <= 1) {
		return fmt.Errorf("action map: invalid stick response %+v", r)
	}
	m.response = r
	return nil
}

func (r StickResponse) neutral(x, y float32) bool {
	return exact.Hypot(float64(x), float64(y)) <= float64(r.DeadZone)
}

func (r StickResponse) apply(x, y float32) (float32, float32) {
	if r == (StickResponse{}) || x == 0 && y == 0 {
		return x, y
	}
	length := exact.Hypot(float64(x), float64(y))
	zone := float64(r.DeadZone)
	if length <= zone {
		return 0, 0
	}
	// The combined stick and keyboard vector is normalized in Step.
	if length >= 1 {
		return x, y
	}
	t := (length - zone) / (1 - zone)
	curve := float64(r.Curve)
	magnitude := float64((1-curve)*t) + float64(curve*t*t*t)
	scale := magnitude / length
	return float32(float64(x) * scale), float32(float64(y) * scale)
}
