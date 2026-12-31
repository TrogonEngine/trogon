// Package state defines the values that stay in the game across rule edits.
package state

type Motion struct {
	X, Y, VY           float64
	Left, Right, Climb bool
}
