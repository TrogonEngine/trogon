//go:build windows || ((linux || darwin) && !android && (amd64 || arm64))

package studio

import (
	"github.com/trogonengine/core/contracts/audio"
	"github.com/trogonengine/mixer/gogpu"
)

func speechDevice() audio.Device { return gogpu.New() }
