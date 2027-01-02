// Copyright 2026 The gogpu Authors
// SPDX-License-Identifier: MIT

//go:build !(((linux && !android) || (freebsd && gogpu_pulse)) && (amd64 || arm64))

package audio

func openRecordSession(string, int, int, int) (recordSession, error) { return nil, ErrNoRecorder }
