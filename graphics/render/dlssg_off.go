//go:build !trogon_framegen || nullbackend

package render

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

func PrepareDLSSG(string) (func(), error)             { return nil, gfx.ErrUnsupported }
func (*Renderer) SetDLSSFrameGeneration(string) error { return gfx.ErrUnsupported }
