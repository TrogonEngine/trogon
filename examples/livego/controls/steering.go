// Package controls converts held inputs to per-tick movement.
package controls

import "github.com/trogonengine/trogon/examples/livego/tuning"

func HorizontalSpeed(left, right bool) float64 {
	if left == right {
		return 0
	}
	if left {
		return -tuning.Speed
	}
	return tuning.Speed
}
