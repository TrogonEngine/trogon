// Package renderflags binds shared renderer options for the SDK commands.
package renderflags

import (
	"flag"
	"fmt"

	"github.com/trogonengine/trogon/graphics/render"
)

// AntiAliasing binds the scene filter applied before HUD composition.
func AntiAliasing(fs *flag.FlagSet, mode *render.AntiAliasing) {
	initial := *mode
	if initial == "" {
		initial = render.AAOff
	}
	fs.Func("aa", fmt.Sprintf("scene anti-aliasing (auto, off, fxaa, msaa4x, spatial, quality), default %s", initial), func(value string) error {
		switch v := render.AntiAliasing(value); v {
		case render.AAAuto, render.AAOff, render.AAFXAA, render.AAMSAA4x, render.AASpatial, render.AAQuality:
			*mode = v
			return nil
		default:
			return fmt.Errorf("unknown anti-aliasing %q, choose auto, off, fxaa, msaa4x, spatial or quality", value)
		}
	})
}
