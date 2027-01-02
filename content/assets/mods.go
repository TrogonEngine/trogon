package assets

import (
	"context"
	"io"

	"github.com/trogonengine/trogon/content/assets/pak"
	"github.com/trogonengine/trogon/content/mods/manager"
	"github.com/trogonengine/trogon/content/mods/runtime"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// OpenModPack adapts the release pack reader to the independent mod manager.
func OpenModPack(r io.ReaderAt, size int64, maxEntries int, maxEntryBytes int64) (manager.Pack, error) {
	limits := pak.DefaultLimits()
	limits.MaxEntries = min(limits.MaxEntries, maxEntries)
	if maxEntryBytes > 0 {
		limits.MaxEntryBytes = maxEntryBytes
	}
	return pak.Open(r, size, limits)
}

// Keep the original source available for the development watcher. Only the
// registry's read path is overlaid, before any loader tasks have started.
type modSource struct {
	base    Source
	manager *manager.Manager
}

func (m modSource) Open(ctx context.Context, g assets.GUID) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if data, found, err := m.manager.Read(g); found {
		return data, err
	}
	return m.base.Open(ctx, g)
}

// Use the same manager for automatic pack discovery and explicit gameplay
// mods. Only the owner closes it.
func (p *Plugin) mountMods(app *core.App) error {
	if p.Config.DisableMods {
		return nil
	}
	active, ok := app.Resource[*manager.Manager]()
	if !ok {
		p.autoMods = runtime.NewPlugin(manager.Options{Dir: p.Config.ModsDir})
		p.autoMods.Log = p.log
		if err := p.autoMods.Init(app); err != nil {
			return err
		}
		active = app.MustResource[*manager.Manager]()
	}
	for _, a := range active.List() {
		if a.Entries > 0 {
			p.reg.cfg.Source = modSource{base: p.reg.cfg.Source, manager: active}
			break
		}
	}
	return nil
}

func (p *Plugin) closeMods(app *core.App) error {
	if p.autoMods != nil {
		return p.autoMods.Shutdown(app)
	}
	return nil
}
