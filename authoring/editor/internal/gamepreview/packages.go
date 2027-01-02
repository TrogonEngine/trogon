package gamepreview

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
)

// The host owns everything reachable from main without passing through a
// live rule. A package also used directly by the game belongs to the host.
// Workers get the same boundary via the private preview directory.
func (g *game) packageManifest(ctx context.Context, cfg Config) (string, error) {
	if cfg.LiveFunctions == "" && cfg.watchPackages == nil {
		return "", nil
	}
	var missing []string
	if cfg.watchPackages != nil {
		g.dependencies = newDependencies(cfg.WatchDir, cfg.Dir)
	}
	packages, err := gotool.List(ctx, cfg.Dir, ".")
	var main string
	for path, pkg := range packages {
		if pkg.Dir == cfg.Dir {
			main = path
			break
		}
	}
	if main == "" {
		if g.dependencies != nil && ctx.Err() == nil {
			// A missing workspace member can prevent go list from
			// producing any packages, even on the first build.
			g.dependencies.resolveMissing(ctx, cfg, nil)
			cfg.watchPackages(ctx, nil, g.dependencies)
		}
		if err != nil {
			return "", err
		}
		return "", errors.New("preview: cannot locate main in Go import graph")
	}
	embeds := gotool.EmbedIndex{}
	g.hostPackages = map[string]bool{cfg.Dir: true}
	packages.Walk([]string{main}, func(pkg *gotool.Package) bool {
		if cfg.LiveFunctions != "" {
			if rel, err := filepath.Rel(cfg.LiveFunctions, pkg.Dir); err == nil && filepath.IsLocal(rel) {
				return false
			}
		}
		if pkg.Dir == "" {
			missing = append(missing, pkg.ImportPath)
			return false
		}
		if pkg.Local() {
			g.hostPackages[pkg.Dir] = true
			if g.dependencies != nil {
				g.dependencies.add(ctx, cfg.WatchDir, pkg)
				if len(pkg.EmbedPatterns) != 0 && (within(cfg.WatchDir, pkg.Dir) || within(pkg.Dir, cfg.WatchDir)) {
					embeds[pkg.Dir] = pkg.Embeds()
				}
			}
		}
		return true
	})
	if cfg.watchPackages != nil {
		if len(missing) != 0 {
			g.dependencies.resolveMissing(ctx, cfg, missing)
		}
		g.dependencies.rootEmbeds = embeds
		if cfg.watched.sameWatches(g.dependencies) {
			// Keep the existing baseline, including pending changes in
			// directories that use the polling fallback.
			g.dependencies = cfg.watched
		} else {
			cfg.watchPackages(ctx, embeds, g.dependencies)
		}
	}
	if cfg.LiveFunctions == "" {
		return "", nil
	}
	data, err := json.Marshal(g.hostPackages)
	if err != nil {
		return "", err
	}
	path := filepath.Join(g.dir, "host-packages.json")
	return path, os.WriteFile(path, data, 0600)
}

// New worker imports can be introduced without rebuilding the preview. Only
// watch known host package directories while a healthy live preview runs.
// Failed whole-game builds must still be retried on edits to new packages.
func (h *Host) hostSource(path string) bool {
	if h.cfg.LiveFunctions == "" || filepath.Ext(path) == ".mod" || filepath.Ext(path) == ".sum" {
		return true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.active == nil || h.status.Building || h.status.Problem != "" || h.active.hostPackages[filepath.Dir(path)]
}
