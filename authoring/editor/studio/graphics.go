package studio

import (
	"runtime"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/graphics/render"
)

type graphicsControl interface {
	SetPreset(name string) error
	SetDynamicGI(render.GIConfig) error
	SetSceneOptions(render.SceneOptions) error
	SetGraphicsFeatures(hardwareRayQueries, geometryStreaming, virtualTextures bool) error
}

// bindGraphics restores the saved viewport settings on each new renderer.
// A failed rebuild may leave the resource absent for a frame.
func (e *studio) bindGraphics(r *render.Renderer) error {
	if e.frameReport.open && e.frameReport.owner != r {
		e.closeFrameReport()
	}
	if r == nil {
		e.graphics = nil
		return nil
	}
	if e.graphics == r {
		return nil
	}
	e.graphics = r
	if err := e.applyGraphics(); err != nil {
		return err
	}
	return smooth(r, e.options().AntiAliasing)
}

// The viewport always uses the running platform, even when the settings
// panel is editing an override for a different build target.
func (e *studio) applyGraphics() error {
	if e.graphics == nil || e.shared == nil {
		return nil
	}
	if e.sceneRenderer != nil {
		if err := e.sceneRenderer.SetGeometryRules(e.shared.Values.Geometry); err != nil {
			return err
		}
	}
	_, cfg, err := launch.ConfigFor(e.shared.Values, runtime.GOOS, nil)
	if err != nil {
		return err
	}
	if cfg.Preset != "" {
		if err := e.graphics.SetPreset(cfg.Preset); err != nil {
			return err
		}
	}
	if err := e.graphics.SetGraphicsFeatures(cfg.HardwareRayQueries, cfg.GeometryStreaming, cfg.VirtualTextures); err != nil {
		return err
	}
	if err := e.graphics.SetSceneOptions(cfg.SceneOptions()); err != nil {
		return err
	}
	return e.graphics.SetDynamicGI(cfg.DynamicGI)
}
