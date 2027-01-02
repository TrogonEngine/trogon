package gfx

import "fmt"

// ShadingRate is how many pixels one run of the fragment shader colours. A
// draw has one ([CommandList.SetShadingRate]) and so does each tile of a pass
// with a rate texture ([RenderPassDesc].ShadingRate). The coarser of the two
// counts on each axis. Coverage and depth keep the full resolution.
//
// The device uses a finer rate where it has to: for shaders that write depth
// or run once per sample, and for blocks that it does not support.
type ShadingRate uint8

// Shading rates by the width and height of the block. The numbers are also
// what a rate texture holds.
const (
	ShadingRate1x1 ShadingRate = 0
	ShadingRate1x2 ShadingRate = 1
	ShadingRate2x1 ShadingRate = 4
	ShadingRate2x2 ShadingRate = 5
	ShadingRate2x4 ShadingRate = 6
	ShadingRate4x2 ShadingRate = 9
	ShadingRate4x4 ShadingRate = 10
)

// ShadingRateFixed added to a rate makes the draw keep it, whatever the
// texture of the pass says. A shader that discards needs it, or it cuts out
// whole blocks.
const ShadingRateFixed ShadingRate = 0x80

// Valid reports whether r is one of the rates, with or without
// ShadingRateFixed.
func (r ShadingRate) Valid() bool {
	switch r &^ ShadingRateFixed {
	case ShadingRate1x1, ShadingRate1x2, ShadingRate2x1, ShadingRate2x2, ShadingRate2x4, ShadingRate4x2, ShadingRate4x4:
		return true
	}
	return false
}

// Block returns the width and height of the rate in pixels.
func (r ShadingRate) Block() (w, h uint32) { return 1 << (r >> 2 & 3), 1 << (r & 3) }

// ShadingRateDevice is a [Device] with [FeatureVariableRateShading].
type ShadingRateDevice interface {
	Device
	// ShadingRateTile returns the pixels that a texel of a rate texture covers.
	ShadingRateTile() (w, h uint32)
}

// SetShadingRate sets the rate of the draws that follow in the pass, which
// begins with ShadingRate1x1. It needs [FeatureVariableRateShading].
func (l *CommandList) SetShadingRate(rate ShadingRate) {
	l.Cmds = append(l.Cmds, Command{Op: OpSetShadingRate, Index: uint32(rate)})
}

// CheckShadingRateTexture reports what is wrong with a texture whose usage has
// TextureShadingRate, for a device with the features f.
func CheckShadingRateTexture(f Features, d *TextureDesc) error {
	switch {
	case !f.Has(FeatureVariableRateShading):
		return fmt.Errorf("%w: texture %q: shading rates", ErrUnsupported, d.Label)
	case d.Format != FormatR8Uint || d.Dimension != TextureDim2D || d.LayerCount() != 1 || d.MipCount() != 1 || d.SampleCount > 1 || d.Usage&TextureRenderTarget == 0:
		return fmt.Errorf("texture %q: shading rates need a plain r8uint render target", d.Label)
	}
	return nil
}
