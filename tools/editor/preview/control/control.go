// Package control describes the workers a game explicitly exposes to Studio.
// The preview owns the workers. No paths, executable names or game state
// cross the control interface.
package control

import "time"

// Worker is an opt-in live plugin managed between frames. Implementations
// queue changes and let the game supply the authoritative state on adoption.
type Worker interface {
	ID() string
	PreviewStatus() Status
	Rebuild()
	SetLimits(resident, virtual uint64) error
}

// Status reports the currently accepted process and the pending build.
// PID zero means the worker is stopped. Memory values are in bytes.
type Status struct {
	ID                          string
	PID                         uint32
	Generation                  uint64
	Resident, Peak              uint64
	ResidentLimit, VirtualLimit uint64
	Sampled, CanLimit           bool
	Building, Ready             bool
	Build                       time.Duration
	Problem                     string
}
