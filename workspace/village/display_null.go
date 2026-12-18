//go:build nullbackend

package main

import (
	"errors"
	"time"
)

const agentOnly = true

func display(*game, string, string, time.Duration) error {
	return errors.New("this build only supports -agent-lite")
}
