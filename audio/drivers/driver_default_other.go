// Copyright 2026 The gogpu Authors
// SPDX-License-Identifier: MIT

//go:build !windows && !(js && wasm) && !(android && arm64) && !((darwin || (linux && !android) || (freebsd && gogpu_pulse)) && (amd64 || arm64))

package audio

func defaultDriver() Driver {
	return &NullDriver{}
}
