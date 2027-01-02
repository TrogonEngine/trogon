package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// TestLoggerMasksToken: the bridge's logger masks its token even where
// detection by shape could not tell it from text (blueprint §15.9).
func TestLoggerMasksToken(t *testing.T) {
	const token = "open-sesame-builder-0001"
	var buf bytes.Buffer
	log := newLogger(&buf, token)
	log.Warn("mcp-bridge: engine connection failed", "err", errors.New("dial with "+token+" refused"))
	log.Info("echo " + token)
	if got := buf.String(); strings.Contains(got, token) || strings.Count(got, "[REDACTED]") != 2 {
		t.Errorf("log:\n%s", got)
	}
}
