// Package launch translates shared project defaults into game host options.
// Nothing here opens a window, starts a game or changes a user's preferences.
package launch

import (
	"runtime"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/window"
)

// Config constructs the initial player window and renderer. Hosts may apply
// device and player preferences afterward, before constructing plugins.
func Config(s project.Settings) (window.Config, render.Config, error) {
	return ConfigFor(s, runtime.GOOS, nil)
}

func baseConfig(s project.Settings) (window.Config, render.Config, error) {
	if err := s.Validate(); err != nil {
		return window.Config{}, render.Config{}, err
	}
	w, r := s.Window, s.Rendering
	return window.Config{Title: s.Name, AppID: s.AppID, Width: w.Width, Height: w.Height, Fixed: !w.Resizable, NoVSync: !w.VSync, MaxFPS: w.MaxFPS},
		render.Config{AntiAliasing: render.AntiAliasing(r.AntiAliasing), ResolutionScale: float32(r.Scale) / 100,
			ShadowSize: uint32(r.ShadowSize), Cascades: r.Cascades, VRAMBudget: uint64(r.BudgetMB) << 20}, nil
}
