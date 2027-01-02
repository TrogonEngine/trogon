package gamepreview

import (
	"context"

	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
)

func (d *dependencies) resolveMissing(ctx context.Context, cfg Config, imports []string) {
	inputs := gotool.ResolveMissing(ctx, cfg.Dir, imports)
	for file := range inputs.Files {
		d.metadata(cfg.WatchDir, file)
	}
	for dir := range inputs.Packages {
		if !within(cfg.WatchDir, dir) && (cfg.LiveFunctions == "" || !within(cfg.LiveFunctions, dir)) {
			d.dirs[dir], d.packages[dir] = true, true
		}
	}
}
