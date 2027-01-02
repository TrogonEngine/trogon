//go:build !trogon_framegen && !nullbackend

package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

func openDLSSG(string, uintptr) (midpointBridge, error) { return nil, gfx.ErrUnsupported }
