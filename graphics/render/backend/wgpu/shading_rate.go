package wgpu

import "github.com/trogonengine/trogon/foundation/core/contracts/gfx"

var _ gfx.ShadingRateDevice = (*Device)(nil)

// ShadingRateTile implements [gfx.ShadingRateDevice].
func (d *Device) ShadingRateTile() (w, h uint32) { return d.dev.ShadingRateTileSize() }
