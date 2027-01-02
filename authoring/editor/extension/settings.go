package extension

import (
	"fmt"
	"maps"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project/module"
	"github.com/trogonengine/trogon/foundation/core"
)

// Settings returns the app's project page registry. Plugins register in
// Build so that Studio can take a stable snapshot in Init.
func Settings(a *core.App) *SettingsRegistry {
	r, ok := a.Resource[*SettingsRegistry]()
	if !ok {
		r = &SettingsRegistry{}
		a.SetResource(r)
	}
	return r
}

type SettingsRegistry struct {
	pages map[string]module.Page
}

func (r *SettingsRegistry) Register(p module.Page) error {
	if err := p.Check(); err != nil {
		return err
	}
	if _, ok := r.pages[p.ID]; ok {
		return fmt.Errorf("settings module %q already registered by %q", p.ID, r.pages[p.ID].Label)
	}
	if r.pages == nil {
		r.pages = map[string]module.Page{}
	}
	r.pages[p.ID] = p.Clone()
	return nil
}

// List returns independent pages in stable module ID order.
func (r *SettingsRegistry) List() []module.Page {
	pages := make([]module.Page, 0, len(r.pages))
	for _, id := range slices.Sorted(maps.Keys(r.pages)) {
		pages = append(pages, r.pages[id].Clone())
	}
	return pages
}
