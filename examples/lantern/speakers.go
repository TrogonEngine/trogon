//go:build windows || (android && arm64) || (((linux && !android) || darwin) && (amd64 || arm64))

package main

import (
	"github.com/trogonengine/trogon/core/contracts/audio"
	"github.com/trogonengine/trogon/mixer/gogpu"
)

// speakers is the sound device of the system.
func speakers() audio.Device { return gogpu.New() }
