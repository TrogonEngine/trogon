// Copyright 2026 The gogpu Authors
// SPDX-License-Identifier: MIT

//go:build ((linux && !android) || (freebsd && gogpu_pulse)) && (amd64 || arm64)

package audio

import "github.com/trogonengine/trogon/mixer/drivers/internal/pulse"

func openRecordSession(device string, rate, channels, fragment int) (recordSession, error) {
	s, err := pulse.OpenRecord(device, rate, channels, fragment)
	if err != nil {
		return nil, err
	}
	return s, nil
}
