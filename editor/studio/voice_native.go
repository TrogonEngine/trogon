//go:build windows || ((linux || darwin) && !android && (amd64 || arm64))

package studio

import (
	"github.com/trogonengine/trogon/core/contracts/audio"
	"github.com/trogonengine/trogon/mixer/gogpu"
)

func speechDevice() audio.Device { return gogpu.New() }
