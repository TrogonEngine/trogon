//go:build windows || ((linux || darwin) && !android && (amd64 || arm64))

package studio

import (
	"github.com/trogonengine/trogon/audio/mixer/gogpu"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

func speechDevice() audio.Device { return gogpu.New() }
