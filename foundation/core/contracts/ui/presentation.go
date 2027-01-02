package ui

import "image"

// PanelHost retains the last presented panel. Hit takes panel-local logical
// pixels and returns an interactive row, or -1. A nil image has no hits.
// The image is read-only and stays valid until the next presentation.
type PanelHost interface {
	Host
	Image() *image.RGBA
	Hit(x, y float32) int
}

// HUD preloads localized rows and icons for the device variants in order.
// ID is shorthand for variant zero. Unknown keys return zero. Composite
// combines the packet's HUD layers without the fade, which the canvas
// applies separately. The previous image survives one composition change.
type HUD interface {
	Load(keys []string, format func(string, int, map[string]string) string, icons []*image.RGBA, variants ...map[string]string)
	ID(key string) StringID
	Variant(key string, index int) StringID
	Composite(*Packet) *image.RGBA
}

// PanelCanvas draws a centered panel after the scene. Pointer mapping must
// invert the same transform at the same physical scale used for drawing.
type PanelCanvas interface {
	DrawPanelAtScale(img *image.RGBA, scale float32) error
	PanelPointAtScale(img *image.RGBA, x, y, scale float32) (float32, float32)
}

// HUDCanvas receives the bottom-anchored HUD before the scene draw.
// A nil image hides it. Fade ranges from visible (0) to hidden (255).
type HUDCanvas interface {
	SetSurfaceHUDFade(img *image.RGBA, scale float32, fade uint8) error
}
