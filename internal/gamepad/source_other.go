//go:build !linux

package gamepad

import (
	"context"
	"log/slog"
)

// noSource finds no pads: this system has no gamepad support yet (Windows
// with M7.9, macOS after v1.0).
type noSource struct{}

func (noSource) Run(context.Context, func(Event)) error { return nil }

func newSystemSource(*slog.Logger, func(*Device) bool) Source { return noSource{} }
