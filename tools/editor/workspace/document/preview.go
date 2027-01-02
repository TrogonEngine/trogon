package document

import (
	"errors"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// ErrPreview indicates a write to an in-memory scene owned by a Go program.
var ErrPreview = errors.New("read-only preview. Edit the Go source")

// NewPreview creates an independent, read-only edit world without a backing
// file, recovery journal or prefab sources. Play can freely mutate a clone.
func NewPreview(app *core.App, src world.Store) (*Document, error) {
	sc := world.Capture(src, core.ScenePersist)
	// Stage the replacement alongside the current scene. The caller can
	// discard either world independently if a reload fails.
	name := "edit:Go preview"
	if _, exists := app.World(name); exists {
		name += " (next)"
	}
	w, err := app.CreateWorld(core.WorldConfig{Name: name, Mode: core.WorldEdit})
	if err != nil {
		return nil, err
	}
	dst, _ := world.StoreOf(w)
	skipped, err := world.Instantiate(dst, sc, core.ScenePersist)
	if err == nil && skipped != 0 {
		err = fmt.Errorf("preview host is missing %d components", skipped)
	}
	if err != nil {
		return nil, errors.Join(err, app.DestroyWorld(w))
	}
	w.SetReadOnly(true)
	d := &Document{w: w, original: sc, preview: true}
	w.SetDerivedResource[*Document](d)
	return d, nil
}
