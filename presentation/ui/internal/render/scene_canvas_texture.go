package render

import (
	"github.com/trogonengine/canvas/scene"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

// CanDrawTexture reports whether [SceneCanvas.DrawTexture] draws a texture
// rendered at scale exactly as replaying its scene here would: the scene
// renders at that scale, and in no layer or transform of its own, so that
// the texture lands on whole pixels and nothing is applied to it that the
// texture cannot carry.
func (c *SceneCanvas) CanDrawTexture(scale float32) bool {
	return scale == c.DeviceScale() && c.sc.LayerDepth() <= 1 && c.sc.TransformDepth() == 0 &&
		c.sc.Transform() == scene.IdentityAffine()
}

// DrawTexture draws img, a texture of the picture of a scene rendered at
// scale, where [SceneCanvas.ReplayScene] would replay that scene with its
// corner at at: on the same whole pixels of the display. Check
// [SceneCanvas.CanDrawTexture] first.
func (c *SceneCanvas) DrawTexture(img *scene.Image, at geometry.Point, scale float32) {
	at = at.Add(c.currentOffset)
	x, y := float32(snapTo(at.X, scale)), float32(snapTo(at.Y, scale))
	c.sc.DrawImage(img, scene.NewAffine(1/scale, 0, x, 0, 1/scale, y))
}
