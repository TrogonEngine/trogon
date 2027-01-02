package bake

import (
	"context"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Adapt returns an [Importer] that runs imp, an importer another plugin
// declares against contracts/assets (the world plugin's scene importer).
// The composition root adds it to [Config.Importers]:
//
//	bake.Config{Importers: append(bake.DefaultImporters(), bake.Adapt(wp.SceneImporter()))}
func Adapt(imp assets.Importer) Importer { return adapted{imp} }

type adapted struct{ imp assets.Importer }

func (a adapted) Name() string         { return a.imp.Name() }
func (a adapted) Version() int         { return a.imp.Version() }
func (a adapted) Extensions() []string { return a.imp.Extensions() }

func (a adapted) Import(ctx context.Context, in *ImportContext) error {
	return a.imp.Import(ctx, input{in})
}

// input is an [ImportContext] seen as an [assets.ImportInput].
type input struct{ c *ImportContext }

func (i input) Path() string      { return i.c.Path }
func (i input) GUID() assets.GUID { return i.c.GUID }
func (i input) Source() []byte    { return i.c.Source }
func (i input) Settings() []byte  { return i.c.Settings }
func (i input) ReadSource(g assets.GUID) (string, []byte, error) {
	return i.c.ReadSource(g)
}
func (i input) Emit(name string, a assets.Asset) assets.GUID { return i.c.Emit(name, a) }
func (i input) Warn(format string, args ...any)              { i.c.Warn(format, args...) }
