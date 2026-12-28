//go:build !windows

package window

func winPower() PowerStatus { return PowerStatus{Percent: -1} }
