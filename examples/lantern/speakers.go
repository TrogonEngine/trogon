//go:build windows || (android && arm64) || (((linux && !android) || darwin) && (amd64 || arm64))

package main

import (
	"github.com/trogonengine/trogon/audio/mixer/gogpu"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// speakers is the sound device of the system.
func speakers() audio.Device { return gogpu.New() }
